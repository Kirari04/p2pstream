package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/hashicorp/yamux"
	"github.com/rs/zerolog/log"

	p2pstreamv1 "p2pstream/gen/proto/p2pstream/v1"
	"p2pstream/gen/proto/p2pstream/v1/p2pstreamv1connect"
	"p2pstream/internal/buildinfo"
	"p2pstream/internal/sysmetrics"
	"p2pstream/internal/tcpsocket"
	"p2pstream/internal/tunnel"
)

var (
	activeRequests   atomic.Int32
	reqSuccess       atomic.Int32
	reqClientError   atomic.Int32
	reqServerError   atomic.Int32
	reqInternalError atomic.Int32
	bytesReceived    atomic.Uint64
	bytesSent        atomic.Uint64
)

var (
	agentStableConnectionInterval = 20 * time.Second
	agentReconnectBackoffMin      = time.Second
	agentReconnectBackoffMax      = 30 * time.Second
	agentTunnelOpenRequestTimeout = 10 * time.Second
	agentTunnelDialTimeout        = 10 * time.Second
	agentTunnelDialNetwork        = dialTunnelNetwork
	agentStatsReportInterval      = 5 * time.Second
	agentStatsReportTimeout       = 10 * time.Second
)

const (
	agentTunnelResponseHeaderTimeout = 15 * time.Second
	agentCapacityResponseTimeout     = time.Second
)

type agentStatsReportClient interface {
	ReportStats(context.Context, *connect.Request[p2pstreamv1.AgentStatsRequest]) (*connect.Response[p2pstreamv1.AgentStatsResponse], error)
}

type Options struct {
	ManagementURL                   string
	PublicID                        string
	Name                            string
	Token                           string
	ManagementCAFile                string
	PinManagementCA                 bool
	ManagementCAPEMBase64           string
	ManagementTrustFile             string
	TLSCertFile                     string
	TLSKeyFile                      string
	AllowInsecureManagement         bool
	AllowTargets                    []string
	AllowAnyTarget                  bool
	TunnelMaxStreamWindowBytes      int64
	TunnelMaxConcurrentRequests     int64
	TunnelCapacityAdaptive          bool
	TunnelUpstreamSocketBufferBytes int64
	TunnelConnections               int
	capacityObserver                func(*agentTunnelCapacityRuntime)
	tunnelSessionObserver           func(tunnelSessionObservation)
}

// tunnelSessionObservation is an internal, fixed-cardinality hook used by
// same-package qualification to sample the actual per-lane Yamux receive pool.
// Disconnect is published only after Session.Close and every session-owned
// receive reservation release have completed.
type tunnelSessionObservation struct {
	Lane int
	// Aggregate reports the negotiated group mode. Lane zero remains a legacy
	// Yamux control session even when the group uses aggregate bulk lanes.
	Aggregate bool
	Connected bool
	Session   *yamux.Session
}

// Run is the main entry point to start the agent loop
func Run(opts Options) error {
	return RunContext(context.Background(), opts)
}

// RunContext starts the agent loop until the provided context is cancelled.
func RunContext(ctx context.Context, opts Options) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := validateOptions(opts); err != nil {
		return err
	}
	destinationPolicy, err := newAgentDestinationPolicy(opts.AllowTargets, opts.AllowAnyTarget)
	if err != nil {
		return err
	}
	trustStore, err := newManagementTrustStore(opts)
	if err != nil {
		return err
	}
	managementClient, err := managementHTTPClientWithTrust(opts, trustStore)
	if err != nil {
		return err
	}
	tunnelURL, err := managementTunnelURL(opts.ManagementURL)
	if err != nil {
		return err
	}
	tunnelClient, err := managementTunnelHTTPClient(managementClient)
	if err != nil {
		return err
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	resourceModel, err := tunnel.AgentStreamBaseResourceModel(opts.TunnelUpstreamSocketBufferBytes)
	if err != nil {
		return err
	}
	capacityConfig := sysmetrics.DefaultAdaptiveMemoryConfig()
	capacityConfig.AdmissionRole = sysmetrics.AdaptiveAdmissionRoleAgentStream
	capacityConfig.EstimatedBytesPerAdmission = resourceModel.MemoryBytes
	capacityConfig.FileDescriptorsPerAdmission = resourceModel.FileDescriptors
	controller, err := sysmetrics.NewAdaptiveMemoryController(capacityConfig, nil)
	if err != nil {
		return err
	}
	runCtx = context.WithValue(runCtx, upstreamSocketBufferContextKey{}, opts.TunnelUpstreamSocketBufferBytes)
	capacityRuntime := newAgentTunnelCapacityRuntime(
		opts.TunnelMaxConcurrentRequests,
		opts.TunnelCapacityAdaptive,
		controller,
	)
	if opts.capacityObserver != nil {
		opts.capacityObserver(capacityRuntime)
	}
	// Establish a real local resource snapshot before advertising or accepting
	// adaptive work. If the host signal is unavailable, the runtime preserves
	// existing work but fails closed for new streams instead of momentarily
	// opening the protocol guard.
	if opts.TunnelCapacityAdaptive {
		capacityRuntime.forceRefresh()
	}

	statsDone := make(chan struct{})
	go func() {
		defer close(statsDone)
		startStatsReporterWithCapacity(runCtx, managementClient, opts.ManagementURL, opts.PublicID, opts.Token, trustStore, capacityRuntime)
	}()
	defer func() {
		cancel()
		<-statsDone
	}()

	connectLane := func(groupCtx context.Context, lane tunnelLaneRegistration) error {
		return connectAndServe(
			groupCtx,
			tunnelClient,
			tunnelURL,
			opts.PublicID,
			opts.Name,
			opts.Token,
			destinationPolicy,
			opts.TunnelMaxStreamWindowBytes,
			opts.TunnelMaxConcurrentRequests,
			opts.TunnelCapacityAdaptive,
			capacityRuntime,
			lane,
		)
	}
	count := opts.TunnelConnections
	if count == 0 {
		count = tunnel.DefaultParallelTunnels
	}
	return runTunnelGroupGenerations(runCtx, tunnelURL, count, connectLane, waitAgentReconnect, opts.tunnelSessionObserver)
}

type tunnelLaneConnector func(context.Context, tunnelLaneRegistration) error

var errTunnelGroupDowngrade = errors.New("management server explicitly downgraded the negotiated tunnel group")
var errLegacyTunnelGenerationEnded = errors.New("legacy tunnel generation ended")

func runTunnelGroupGenerations(ctx context.Context, tunnelURL string, count int, connect tunnelLaneConnector, wait func(context.Context, time.Duration) error, observer func(tunnelSessionObservation)) error {
	backoff := agentReconnectBackoffMin
	for {
		started := time.Now()
		err := runTunnelGroupGeneration(ctx, tunnelURL, count, connect, wait, observer)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !errors.Is(err, errTunnelGroupDowngrade) && !errors.Is(err, errLegacyTunnelGenerationEnded) {
			return err
		}
		if time.Since(started) >= agentStableConnectionInterval {
			backoff = agentReconnectBackoffMin
		}
		delay := jitterAgentReconnectBackoff(backoff)
		log.Info().Err(err).Dur("retry_in", delay).Msg("Replacing complete tunnel group generation")
		if err := wait(ctx, delay); err != nil {
			return err
		}
		backoff = nextAgentReconnectBackoff(backoff)
	}
}

func runTunnelGroupGeneration(ctx context.Context, tunnelURL string, count int, connect tunnelLaneConnector, wait func(context.Context, time.Duration) error, observer func(tunnelSessionObservation)) error {
	groupCtx, cancel := context.WithCancel(ctx)
	group := uuid.NewString()
	negotiation := &tunnelGroupNegotiation{}
	ready := make(chan struct{})
	var acknowledged sync.Once
	var workers sync.WaitGroup
	runLane := func(lane tunnelLaneRegistration) error {
		lane.sessionObserver = observer
		return runTunnelLaneLoop(groupCtx, tunnelURL, lane, func() error {
			if lane.lane > 0 {
				return serveRetiringTunnelLane(groupCtx, lane, connect)
			}
			return connect(groupCtx, lane)
		}, wait)
	}
	// A negotiated group uses lane zero for control and lanes 1..N for N bulk
	// connections. Starting one extra dormant worker preserves legacy's 0..N-1
	// bounds without making the pre-negotiation state ambiguous.
	for lane := 1; lane <= count; lane++ {
		workers.Add(1)
		go func(lane int) {
			defer workers.Done()
			select {
			case <-groupCtx.Done():
				return
			case <-ready:
			}
			if !negotiation.aggregate.Load() && lane == count {
				return
			}
			_ = runLane(tunnelLaneRegistration{group: group, lane: lane, negotiation: negotiation})
		}(lane)
	}
	err := runLane(tunnelLaneRegistration{group: group, lane: 0, negotiation: negotiation, accepted: func(aggregate, parallel bool) {
		negotiation.aggregate.Store(aggregate)
		negotiation.known.Store(true)
		if aggregate || parallel {
			acknowledged.Do(func() { close(ready) })
		}
	}})
	// Joining every lane is part of the downgrade boundary: a new group ID is
	// never offered while an old session or receive-pool lease remains live.
	cancel()
	workers.Wait()
	negotiation.owners.Close()
	return err
}

func runTunnelLaneLoop(ctx context.Context, tunnelURL string, lane tunnelLaneRegistration, connect func() error, wait func(context.Context, time.Duration) error) error {
	backoff := agentReconnectBackoffMin
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		log.Info().Str("tunnel_url", tunnelURL).Msg("Attempting to connect to management server...")

		connectedAt := time.Now()
		err := connect()
		if errors.Is(err, errTunnelGroupDowngrade) {
			return err
		}
		if errors.Is(err, errTunnelLaneUnsupported) {
			log.Info().Int("tunnel_lane", lane.lane).Msg("Server no longer acknowledges parallel tunnels; stopping extra lane")
			return nil
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			log.Warn().Err(err).Msg("Disconnected")
		}
		if lane.lane == 0 && lane.negotiation != nil && lane.negotiation.known.Load() && !lane.negotiation.aggregate.Load() {
			// A completed legacy primary cannot discover a later aggregate-capable
			// server in place. Replace the whole generation after its physical
			// session ends, preserving lane/accounting agreement within a group.
			return errLegacyTunnelGenerationEnded
		}
		if time.Since(connectedAt) >= agentStableConnectionInterval {
			backoff = agentReconnectBackoffMin
		}

		sleep := jitterAgentReconnectBackoff(backoff)
		log.Info().Dur("retry_in", sleep).Msg("Waiting before reconnect")
		if err := wait(ctx, sleep); err != nil {
			return err
		}
		backoff = nextAgentReconnectBackoff(backoff)
	}
}

func waitAgentReconnect(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func nextAgentReconnectBackoff(current time.Duration) time.Duration {
	if current <= 0 {
		return agentReconnectBackoffMin
	}
	next := current * 2
	if next > agentReconnectBackoffMax {
		return agentReconnectBackoffMax
	}
	return next
}

func jitterAgentReconnectBackoff(base time.Duration) time.Duration {
	if base <= 0 {
		return 0
	}
	jitter := int64(float64(base) * 0.2)
	if jitter <= 0 {
		return base
	}
	delta := rand.Int63n(jitter*2+1) - jitter
	return base + time.Duration(delta)
}

func validateOptions(opts Options) error {
	if opts.TunnelConnections < 0 || opts.TunnelConnections > tunnel.MaxParallelTunnels {
		return fmt.Errorf("TUNNEL_CONNECTIONS must be between 1 and %d", tunnel.MaxParallelTunnels)
	}
	if strings.TrimSpace(opts.ManagementURL) == "" {
		return fmt.Errorf("management URL is required")
	}
	parsed, err := url.Parse(strings.TrimSpace(opts.ManagementURL))
	if err != nil {
		return fmt.Errorf("invalid management URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("unsupported management URL scheme %q", parsed.Scheme)
	}
	if parsed.Scheme == "http" && !opts.AllowInsecureManagement {
		return fmt.Errorf("insecure HTTP management URL rejected; use https or set AGENT_ALLOW_INSECURE_MANAGEMENT=true")
	}
	hasClientCert := strings.TrimSpace(opts.TLSCertFile) != ""
	hasClientKey := strings.TrimSpace(opts.TLSKeyFile) != ""
	if hasClientCert != hasClientKey {
		return fmt.Errorf("AGENT_TLS_CERT_FILE and AGENT_TLS_KEY_FILE must be set together")
	}
	if parsed.Scheme != "https" && (hasClientCert || strings.TrimSpace(opts.ManagementCAFile) != "" || strings.TrimSpace(opts.ManagementCAPEMBase64) != "") {
		return fmt.Errorf("agent TLS files require an https management URL")
	}
	if _, err := tunnel.NormalizeMaxStreamWindowSizeBytes(opts.TunnelMaxStreamWindowBytes); err != nil {
		return err
	}
	if _, err := tunnel.NormalizeUpstreamSocketBufferBytes(opts.TunnelUpstreamSocketBufferBytes); err != nil {
		return err
	}
	if _, err := tunnel.NormalizeMaxConcurrentAgentRequests(opts.TunnelMaxConcurrentRequests); err != nil {
		return err
	}
	if _, err := newAgentDestinationPolicy(opts.AllowTargets, opts.AllowAnyTarget); err != nil {
		return err
	}
	return nil
}

func managementTunnelURL(mgmtURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(mgmtURL))
	if err != nil {
		return "", fmt.Errorf("invalid management URL: %w", err)
	}
	switch parsed.Scheme {
	case "http", "https":
	default:
		return "", fmt.Errorf("unsupported management URL scheme %q", parsed.Scheme)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + tunnel.BootstrapPath
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func managementHTTPClient(opts Options) (*http.Client, error) {
	trustStore, err := newManagementTrustStore(opts)
	if err != nil {
		return nil, err
	}
	return managementHTTPClientWithTrust(opts, trustStore)
}

type managementTrustDiskState struct {
	Generation uint64 `json:"generation"`
	SHA256     string `json:"sha256"`
}

type managementTrustStore struct {
	mu             sync.RWMutex
	managementHost string
	allowUpdates   bool
	pinCA          bool
	persistFile    string
	bundlePEM      string
	status         p2pstreamv1.ManagementTrustStatus
	roots          atomic.Pointer[x509.CertPool]
	transportsMu   sync.Mutex
	transports     []*http.Transport
}

func newManagementTrustStore(opts Options) (*managementTrustStore, error) {
	parsed, err := url.Parse(strings.TrimSpace(opts.ManagementURL))
	if err != nil {
		return nil, fmt.Errorf("parse management URL for trust store: %w", err)
	}
	store := &managementTrustStore{
		managementHost: parsed.Hostname(),
		allowUpdates:   parsed.Scheme == "https",
		pinCA:          opts.PinManagementCA,
		persistFile:    strings.TrimSpace(opts.ManagementTrustFile),
		status: p2pstreamv1.ManagementTrustStatus{
			State:        p2pstreamv1.ManagementTrustInstallState_MANAGEMENT_TRUST_INSTALL_STATE_READY,
			AgentVersion: buildinfo.Version,
			Capabilities: []string{"management-trust-v1"},
		},
	}
	if !store.allowUpdates {
		store.status.State = p2pstreamv1.ManagementTrustInstallState_MANAGEMENT_TRUST_INSTALL_STATE_UNSUPPORTED
		store.status.Capabilities = nil
	}
	var bundles []string
	if caFile := strings.TrimSpace(opts.ManagementCAFile); caFile != "" {
		raw, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("read management CA file: %w", err)
		}
		bundles = append(bundles, string(raw))
	}
	if caBase64 := strings.TrimSpace(opts.ManagementCAPEMBase64); caBase64 != "" {
		raw, err := base64.StdEncoding.DecodeString(caBase64)
		if err != nil {
			raw, err = base64.RawStdEncoding.DecodeString(caBase64)
		}
		if err != nil {
			return nil, fmt.Errorf("decode MANAGEMENT_CA_PEM_BASE64: %w", err)
		}
		bundles = append(bundles, string(raw))
	}
	if store.persistFile != "" {
		if raw, err := os.ReadFile(store.persistFile); err == nil {
			bundles = []string{string(raw)}
			var disk managementTrustDiskState
			if stateRaw, stateErr := os.ReadFile(store.persistFile + ".state.json"); stateErr == nil && json.Unmarshal(stateRaw, &disk) == nil {
				store.status.InstalledGeneration = disk.Generation
				store.status.InstalledBundleSha256 = disk.SHA256
			}
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("read durable management trust bundle: %w", err)
		}
	}
	validatedBundles := make([]string, 0, len(bundles))
	for _, bundle := range bundles {
		if strings.TrimSpace(bundle) == "" {
			continue
		}
		normalized, err := validateAgentCABundle(bundle)
		if err != nil {
			return nil, err
		}
		validatedBundles = append(validatedBundles, normalized)
	}
	store.bundlePEM = normalizeAgentCertificateBundle(validatedBundles...)
	roots, err := managementRootPool(store.bundlePEM, store.pinCA)
	if err != nil {
		return nil, err
	}
	store.roots.Store(roots)
	if store.bundlePEM != "" {
		digest := sha256.Sum256([]byte(store.bundlePEM))
		actual := hex.EncodeToString(digest[:])
		if store.status.InstalledBundleSha256 == "" || store.status.InstalledBundleSha256 != actual {
			store.status.InstalledGeneration = 0
			store.status.InstalledBundleSha256 = actual
		}
	} else {
		store.status.InstalledGeneration = 0
		store.status.InstalledBundleSha256 = ""
	}
	return store, nil
}

func normalizeAgentCertificateBundle(bundles ...string) string {
	seen := make(map[string]struct{})
	var result strings.Builder
	for _, bundle := range bundles {
		rest := []byte(bundle)
		for {
			block, remaining := pem.Decode(rest)
			if block == nil {
				break
			}
			rest = remaining
			if block.Type != "CERTIFICATE" {
				continue
			}
			digest := sha256.Sum256(block.Bytes)
			key := hex.EncodeToString(digest[:])
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			result.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: block.Bytes}))
		}
	}
	return result.String()
}

func validateAgentCABundle(bundle string) (string, error) {
	rest := []byte(bundle)
	var normalized strings.Builder
	found := false
	for len(bytes.TrimSpace(rest)) > 0 {
		rest = bytes.TrimSpace(rest)
		if !bytes.HasPrefix(rest, []byte("-----BEGIN CERTIFICATE-----")) {
			return "", errors.New("management trust bundle contains data other than PEM certificates")
		}
		block, remaining := pem.Decode(rest)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return "", errors.New("management trust bundle contains an invalid PEM certificate block")
		}
		rest = remaining
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return "", fmt.Errorf("parse management CA certificate: %w", err)
		}
		if !cert.IsCA {
			return "", fmt.Errorf("management trust certificate %q is not a CA", cert.Subject.String())
		}
		found = true
		normalized.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: block.Bytes}))
	}
	if !found {
		return "", errors.New("management trust bundle contains no PEM certificates")
	}
	return normalizeAgentCertificateBundle(normalized.String()), nil
}

func managementRootPool(customPEM string, pinCA bool) (*x509.CertPool, error) {
	if customPEM == "" {
		return x509.SystemCertPool()
	}
	// Environments installed before pinning supported both system roots
	// and a private CA, including while rolling between issuers.
	roots := x509.NewCertPool()
	if !pinCA {
		if system, err := x509.SystemCertPool(); err == nil {
			roots = system
		}
	}
	if !roots.AppendCertsFromPEM([]byte(customPEM)) {
		return nil, errors.New("management trust bundle contains no PEM certificates")
	}
	return roots, nil
}

func (s *managementTrustStore) verifyConnection(state tls.ConnectionState) error {
	if len(state.PeerCertificates) == 0 {
		return errors.New("management server presented no certificate")
	}
	roots := s.roots.Load()
	if roots == nil {
		return errors.New("management trust roots are unavailable")
	}
	intermediates := x509.NewCertPool()
	for _, cert := range state.PeerCertificates[1:] {
		intermediates.AddCert(cert)
	}
	_, err := state.PeerCertificates[0].Verify(x509.VerifyOptions{
		Roots: roots, Intermediates: intermediates, DNSName: s.managementHost,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	return err
}

func (s *managementTrustStore) registerTransport(transport *http.Transport) {
	if s == nil || transport == nil {
		return
	}
	s.transportsMu.Lock()
	s.transports = append(s.transports, transport)
	s.transportsMu.Unlock()
}

func (s *managementTrustStore) closeIdleConnections() {
	s.transportsMu.Lock()
	transports := append([]*http.Transport(nil), s.transports...)
	s.transportsMu.Unlock()
	for _, transport := range transports {
		transport.CloseIdleConnections()
	}
}

func (s *managementTrustStore) snapshot() *p2pstreamv1.ManagementTrustStatus {
	if s == nil {
		return &p2pstreamv1.ManagementTrustStatus{State: p2pstreamv1.ManagementTrustInstallState_MANAGEMENT_TRUST_INSTALL_STATE_UNSUPPORTED}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return &p2pstreamv1.ManagementTrustStatus{
		InstalledGeneration:   s.status.InstalledGeneration,
		InstalledBundleSha256: s.status.InstalledBundleSha256,
		State:                 s.status.State,
		ErrorCode:             s.status.ErrorCode,
		ErrorDetail:           s.status.ErrorDetail,
		AgentVersion:          s.status.AgentVersion,
		Capabilities:          append([]string(nil), s.status.Capabilities...),
	}
}

func (s *managementTrustStore) fail(code p2pstreamv1.ManagementTrustErrorCode, err error) error {
	s.mu.Lock()
	s.status.State = p2pstreamv1.ManagementTrustInstallState_MANAGEMENT_TRUST_INSTALL_STATE_FAILED
	s.status.ErrorCode = code
	s.status.ErrorDetail = err.Error()
	s.mu.Unlock()
	return err
}

func (s *managementTrustStore) apply(update *p2pstreamv1.ManagementTrustUpdate) error {
	if s == nil || update == nil {
		return nil
	}
	if !s.allowUpdates {
		return errors.New("management trust updates require an authenticated HTTPS management connection")
	}
	s.mu.RLock()
	alreadyInstalled := s.status.State == p2pstreamv1.ManagementTrustInstallState_MANAGEMENT_TRUST_INSTALL_STATE_READY && s.status.InstalledGeneration == update.Generation && s.status.InstalledBundleSha256 == update.BundleSha256
	installedGeneration := s.status.InstalledGeneration
	installedDigest := s.status.InstalledBundleSha256
	s.mu.RUnlock()
	if alreadyInstalled {
		return nil
	}
	if update.Generation < installedGeneration {
		if strings.TrimSpace(update.BundleSha256) == installedDigest {
			return nil
		}
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_INVALID_BUNDLE, fmt.Errorf("management trust update generation %d is older than installed generation %d", update.Generation, installedGeneration))
	}
	if update.Generation == 0 || strings.TrimSpace(update.CaBundlePem) == "" || strings.TrimSpace(update.ServerCertificatePem) == "" {
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_INVALID_BUNDLE, errors.New("management trust update is incomplete"))
	}
	normalized, err := validateAgentCABundle(update.CaBundlePem)
	if err != nil {
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_INVALID_BUNDLE, err)
	}
	digest := sha256.Sum256([]byte(normalized))
	digestHex := hex.EncodeToString(digest[:])
	if digestHex != strings.TrimSpace(update.BundleSha256) {
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_INVALID_BUNDLE, errors.New("management trust bundle digest does not match the authenticated server response"))
	}
	rootOnly := x509.NewCertPool()
	if !rootOnly.AppendCertsFromPEM([]byte(normalized)) {
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_INVALID_BUNDLE, errors.New("management trust update contains no parseable CA certificates"))
	}
	certBlock, rest := pem.Decode([]byte(update.ServerCertificatePem))
	if certBlock == nil || certBlock.Type != "CERTIFICATE" {
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_INVALID_BUNDLE, errors.New("management trust update contains no server certificate"))
	}
	leaf, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_INVALID_BUNDLE, fmt.Errorf("parse management server certificate: %w", err))
	}
	intermediates := x509.NewCertPool()
	for {
		block, remaining := pem.Decode(rest)
		if block == nil {
			break
		}
		rest = remaining
		if block.Type == "CERTIFICATE" {
			if cert, parseErr := x509.ParseCertificate(block.Bytes); parseErr == nil {
				intermediates.AddCert(cert)
			}
		}
	}
	if err := leaf.VerifyHostname(s.managementHost); err != nil {
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_HOSTNAME_MISMATCH, fmt.Errorf("new management certificate cannot be verified for %q: %w", s.managementHost, err))
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: rootOnly, Intermediates: intermediates, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_INVALID_BUNDLE, fmt.Errorf("new management certificate does not verify with the supplied CA bundle: %w", err))
	}
	if strings.TrimSpace(s.persistFile) == "" {
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_PERSIST_FAILED, errors.New("agent has no writable MANAGEMENT_TRUST_FILE; reinstall or repair this agent before activation"))
	}
	if err := atomicWriteAgentTrustFile(s.persistFile, []byte(normalized), 0644); err != nil {
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_PERSIST_FAILED, fmt.Errorf("persist management trust bundle: %w", err))
	}
	diskRaw, _ := json.Marshal(managementTrustDiskState{Generation: update.Generation, SHA256: digestHex})
	if err := atomicWriteAgentTrustFile(s.persistFile+".state.json", diskRaw, 0600); err != nil {
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_PERSIST_FAILED, fmt.Errorf("persist management trust generation: %w", err))
	}
	readback, err := os.ReadFile(s.persistFile)
	readbackNormalized := ""
	if err == nil {
		readbackNormalized, err = validateAgentCABundle(string(readback))
	}
	if err != nil || readbackNormalized != normalized {
		if err == nil {
			err = errors.New("durable trust readback differs from requested bundle")
		}
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_RELOAD_FAILED, err)
	}
	stateReadback, err := os.ReadFile(s.persistFile + ".state.json")
	var persistedState managementTrustDiskState
	if err != nil || json.Unmarshal(stateReadback, &persistedState) != nil || persistedState.Generation != update.Generation || persistedState.SHA256 != digestHex {
		if err == nil {
			err = errors.New("durable trust generation readback differs from requested update")
		}
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_RELOAD_FAILED, err)
	}
	roots, err := managementRootPool(normalized, s.pinCA)
	if err != nil {
		return s.fail(p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_RELOAD_FAILED, err)
	}
	s.roots.Store(roots)
	s.mu.Lock()
	s.bundlePEM = normalized
	s.status.InstalledGeneration = update.Generation
	s.status.InstalledBundleSha256 = digestHex
	s.status.State = p2pstreamv1.ManagementTrustInstallState_MANAGEMENT_TRUST_INSTALL_STATE_READY
	s.status.ErrorCode = p2pstreamv1.ManagementTrustErrorCode_MANAGEMENT_TRUST_ERROR_CODE_UNSPECIFIED
	s.status.ErrorDetail = ""
	s.mu.Unlock()
	s.closeIdleConnections()
	return nil
}

func atomicWriteAgentTrustFile(path string, contents []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".management-trust-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(contents); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	directory, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func managementHTTPClientWithTrust(opts Options, trustStore *managementTrustStore) (*http.Client, error) {
	if err := validateOptions(opts); err != nil {
		return nil, err
	}
	parsedManagementURL, _ := url.Parse(strings.TrimSpace(opts.ManagementURL))
	if parsedManagementURL.Scheme != "https" && strings.TrimSpace(opts.ManagementCAFile) == "" &&
		strings.TrimSpace(opts.ManagementCAPEMBase64) == "" && strings.TrimSpace(opts.ManagementTrustFile) == "" &&
		strings.TrimSpace(opts.TLSCertFile) == "" &&
		strings.TrimSpace(opts.TLSKeyFile) == "" {
		return http.DefaultClient, nil
	}

	baseTransport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, fmt.Errorf("default transport is %T, want *http.Transport", http.DefaultTransport)
	}
	transport := baseTransport.Clone()
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if parsedManagementURL.Scheme == "https" && trustStore != nil {
		// Verification is performed in VerifyConnection against an atomically
		// replaceable root pool. This is equivalent to the standard verifier but
		// permits a running agent to durably reload a staged CA bundle.
		tlsConfig.InsecureSkipVerify = true //nolint:gosec -- full verification below
		tlsConfig.VerifyConnection = trustStore.verifyConnection
	}

	if certFile := strings.TrimSpace(opts.TLSCertFile); certFile != "" {
		cert, err := tls.LoadX509KeyPair(certFile, strings.TrimSpace(opts.TLSKeyFile))
		if err != nil {
			return nil, fmt.Errorf("load agent TLS certificate: %w", err)
		}
		tlsConfig.Certificates = []tls.Certificate{cert}
	}

	transport.TLSClientConfig = tlsConfig
	trustStore.registerTransport(transport)
	return &http.Client{Transport: transport}, nil
}

func managementTunnelHTTPClient(base *http.Client) (*http.Client, error) {
	if base == nil {
		base = http.DefaultClient
	}
	var transport *http.Transport
	if base.Transport == nil {
		defaultTransport, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			return nil, fmt.Errorf("default transport is %T, want *http.Transport", http.DefaultTransport)
		}
		transport = defaultTransport.Clone()
	} else {
		baseTransport, ok := base.Transport.(*http.Transport)
		if !ok {
			return nil, fmt.Errorf("management tunnel transport is %T, want *http.Transport", base.Transport)
		}
		transport = baseTransport.Clone()
	}
	transport.ForceAttemptHTTP2 = false
	transport.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	if transport.ResponseHeaderTimeout == 0 {
		transport.ResponseHeaderTimeout = agentTunnelResponseHeaderTimeout
	}
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	transport.Protocols = protocols
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	} else {
		transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	}
	transport.TLSClientConfig.NextProtos = []string{"http/1.1"}
	return &http.Client{
		Transport:     transport,
		CheckRedirect: base.CheckRedirect,
		Jar:           base.Jar,
	}, nil
}

type tunnelLaneRegistration struct {
	replaces        string
	retireGrown     bool
	ready           func(laneReady)
	group           string
	lane            int
	negotiation     *tunnelGroupNegotiation
	accepted        func(aggregate, parallel bool)
	sessionObserver func(tunnelSessionObservation)
}

type tunnelGroupNegotiation struct {
	owners    tunnel.LaneOwners
	known     atomic.Bool
	aggregate atomic.Bool
}

func (r tunnelLaneRegistration) offerAggregate() bool {
	if r.negotiation == nil {
		return false
	}
	if r.negotiation.known.Load() {
		return r.negotiation.aggregate.Load()
	}
	return r.lane == 0
}

var errTunnelLaneUnsupported = errors.New("management server does not acknowledge parallel tunnel lanes")
var errTunnelGroupProtocol = errors.New("management server rejected the negotiated tunnel group contract")
var errTunnelSessionResourceUnavailable = errors.New("insufficient resource headroom for aggregate tunnel session")

func validateLegacyPrimaryAcknowledgment(headers http.Header, expectedGroup string) (parallel bool, err error) {
	groups := headers.Values(tunnel.TunnelGroupHeader)
	lanes := headers.Values(tunnel.TunnelLaneHeader)
	// A pre-extension single-lane server returns neither header. Modern peers
	// must echo both exactly; partial, duplicate, or mismatched state is
	// attacker-controlled protocol input and cannot trigger a safe downgrade.
	if len(groups) == 0 && len(lanes) == 0 {
		return false, nil
	}
	if len(groups) != 1 || len(lanes) != 1 {
		return false, errTunnelGroupProtocol
	}
	group, lane, err := tunnel.ParseTunnelLaneHeaders(headers, false)
	if err != nil || group != expectedGroup || lane != 0 {
		return false, errTunnelGroupProtocol
	}
	return true, nil
}

func connectAndServe(ctx context.Context, client *http.Client, tunnelURL string, agentPublicID string, agentName string, agentToken string, destinationPolicy *agentDestinationPolicy, maxStreamWindowSizeBytes int64, maxConcurrentRequests int64, adaptiveCapacity bool, capacityRuntime *agentTunnelCapacityRuntime, registrations ...tunnelLaneRegistration) error {
	if ctx == nil {
		ctx = context.Background()
	}
	normalizedMaxConcurrentRequests, err := tunnel.NormalizeMaxConcurrentAgentRequests(maxConcurrentRequests)
	if err != nil {
		return fmt.Errorf("invalid tunnel request limit: %w", err)
	}
	maxConcurrentRequests = normalizedMaxConcurrentRequests
	if capacityRuntime == nil {
		capacityRuntime = newAgentTunnelCapacityRuntime(maxConcurrentRequests, adaptiveCapacity, nil)
	}
	initialWindow, err := tunnel.InitialReceiveWindow(maxStreamWindowSizeBytes)
	if err != nil {
		return err
	}
	serveCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	req, err := http.NewRequestWithContext(serveCtx, http.MethodGet, tunnelURL, nil)
	if err != nil {
		return err
	}
	var registration tunnelLaneRegistration
	if len(registrations) > 0 {
		registration = registrations[0]
		req.Header.Set(tunnel.TunnelGroupHeader, registration.group)
		req.Header.Set(tunnel.TunnelLaneHeader, strconv.Itoa(registration.lane))
	}
	aggregateOffered := registration.offerAggregate()
	aggregateRole := tunnel.TunnelLaneRoleControl
	if registration.lane > 0 {
		aggregateRole = tunnel.TunnelLaneRoleBulk
	}
	var laneOwner *tunnel.LaneOwner
	var releaseSessionResource func()
	var controlReservation *agentControlSessionReservation
	controlStreamLimit := 0
	reserveLegacySession := func() error {
		resourceBytes, reserveErr := tunnel.AgentLegacySessionResourceBytes(initialWindow)
		if reserveErr != nil {
			return reserveErr
		}
		release, ok := capacityRuntime.tryReserveLegacySessionEnvelope(resourceBytes)
		if !ok {
			return errTunnelSessionResourceUnavailable
		}
		releaseSessionResource = release
		return nil
	}
	if aggregateOffered {
		var resourceBytes int64
		var poolBytes int64
		var metadataBytes int64
		if aggregateRole == tunnel.TunnelLaneRoleControl {
			controlStreamLimit = min(tunnel.NegotiatedControlStreamLimit, agentTunnelCapacityMaximumInt(maxConcurrentRequests))
			resourceBytes, err = tunnel.NegotiatedControlSessionResourceBytesForStreams(initialWindow, controlStreamLimit)
		} else {
			resourceBytes, err = tunnel.AggregateSessionResourceBytes(
				tunnel.DefaultAggregateFlowControlConfig().InitialSessionWindow,
				tunnel.AggregateAcceptBacklogStreams+tunnel.AggregateRejectedStreamLimit,
			)
			poolBytes = int64(yamux.AggregateReceiveWindowMemory(tunnel.DefaultAggregateFlowControlConfig().InitialSessionWindow))
			metadataBytes = resourceBytes - poolBytes
		}
		if err != nil {
			return err
		}
		var ok bool
		if aggregateRole == tunnel.TunnelLaneRoleControl {
			controlReservation, ok = capacityRuntime.tryReserveControlSession(resourceBytes, controlStreamLimit)
			if ok {
				releaseSessionResource = controlReservation.release
			}
		} else {
			if registration.negotiation != nil && registration.ready != nil {
				var ownerErr error
				laneOwner, ownerErr = registration.negotiation.owners.Acquire(registration.lane, uuid.NewString(), registration.replaces, 2*(poolBytes+metadataBytes), func() (func(), bool) {
					return capacityRuntime.tryReserveAggregateSessionResource(2*poolBytes, 2*metadataBytes)
				})
				ok = ownerErr == nil
				if ok {
					releaseSessionResource = laneOwner.Close
				}
			} else {
				releaseSessionResource, ok = capacityRuntime.tryReserveAggregateSessionResource(poolBytes, metadataBytes)
			}
		}
		if !ok {
			// Local pressure says nothing about peer capability. Retry the same
			// offer; a legacy envelope would require substantially more memory.
			return errTunnelSessionResourceUnavailable
		}
	}
	if !aggregateOffered {
		if err := reserveLegacySession(); err != nil {
			return err
		}
	}
	if aggregateOffered && aggregateRole == tunnel.TunnelLaneRoleControl && registration.negotiation != nil {
		releaseControl := releaseSessionResource
		var ownerErr error
		laneOwner, ownerErr = registration.negotiation.owners.Acquire(0, uuid.NewString(), "", controlReservation.bytes, func() (func(), bool) { return releaseControl, true })
		if ownerErr != nil {
			releaseControl()
			return ownerErr
		}
		releaseSessionResource = laneOwner.Close
	}
	if releaseSessionResource == nil {
		releaseSessionResource = func() {}
	}
	defer func() { releaseSessionResource() }()
	req.Header.Set("Authorization", "Bearer "+agentToken)
	req.Header.Set("X-P2PStream-Agent-ID", agentPublicID)
	req.Header.Set("X-P2PStream-Agent-Name", agentName)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", tunnel.UpgradeToken)
	req.Header.Set(tunnel.TunnelVersionHeader, strconv.Itoa(tunnel.ProtocolVersion))
	req.Header.Set(tunnel.TunnelMaxConcurrentStreamsHeader, strconv.FormatInt(maxConcurrentRequests, 10))
	req.Header.Set(tunnel.TunnelAgentVersionHeader, buildinfo.Version)
	req.Header.Set(tunnel.TunnelAgentCommitHeader, buildinfo.Commit)
	if adaptiveCapacity {
		req.Header.Set(tunnel.TunnelCapacityModeHeader, tunnel.TunnelCapacityModeAdaptive)
	} else {
		req.Header.Set(tunnel.TunnelCapacityModeHeader, tunnel.TunnelCapacityModeFixed)
	}
	if aggregateOffered {
		tunnel.SetAggregateFlowControlHeaders(req.Header, aggregateRole, tunnel.DefaultAggregateFlowControlConfig())
	}

	if laneOwner != nil && registration.lane > 0 {
		req.Header.Set(tunnel.LaneRetirementHeader, "1")
		req.Header.Set(tunnel.LaneOwnerHeader, laneOwner.ID)
		if registration.replaces != "" {
			req.Header.Set(tunnel.LaneReplacesHeader, registration.replaces)
			if registration.retireGrown {
				req.Header.Set(tunnel.LaneGrowthHeader, "1")
			}
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to dial tunnel: %w", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		body := ""
		if resp.Body != nil {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
			body = strings.TrimSpace(string(data))
			_ = resp.Body.Close()
		}
		if body != "" {
			return fmt.Errorf("agent tunnel upgrade failed: status %d: %s", resp.StatusCode, body)
		}
		return fmt.Errorf("agent tunnel upgrade failed: status %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Upgrade"); !strings.EqualFold(got, tunnel.UpgradeToken) {
		_ = resp.Body.Close()
		return fmt.Errorf("agent tunnel upgrade response header = %q", got)
	}
	flowConfig, responseRole, aggregateNegotiated, err := tunnel.ParseAggregateFlowControlHeaders(resp.Header)
	if err != nil {
		_ = resp.Body.Close()
		return fmt.Errorf("invalid aggregate tunnel response: %w", err)
	}
	if aggregateNegotiated && !aggregateOffered {
		_ = resp.Body.Close()
		return errors.New("server enabled unoffered aggregate tunnel flow control")
	}
	retirement, retirementID, retirementPrevious, retirementErr := tunnel.ParseLaneRetirement(resp.Header)
	retirementInterval := time.Duration(0)
	if retirementErr != nil || retirement && (laneOwner == nil || !aggregateNegotiated || retirementID != laneOwner.ID || retirementPrevious != registration.replaces) || registration.replaces != "" && !retirement {
		_ = resp.Body.Close()
		return errors.New("invalid lane retirement acknowledgment")
	}
	if retirement {
		millis, parseErr := strconv.ParseInt(resp.Header.Get(tunnel.LaneRetirementIntervalHeader), 10, 64)
		if len(resp.Header.Values(tunnel.LaneRetirementIntervalHeader)) != 1 || parseErr != nil || millis < 100 || millis > 60000 {
			_ = resp.Body.Close()
			return errors.New("invalid lane retirement interval")
		}
		retirementInterval = time.Duration(millis) * time.Millisecond
	}
	legacyParallelAcknowledged := false
	if !aggregateNegotiated && registration.lane == 0 && registration.group != "" {
		legacyParallelAcknowledged, err = validateLegacyPrimaryAcknowledgment(resp.Header, registration.group)
		if err != nil {
			_ = resp.Body.Close()
			return err
		}
	}
	if aggregateOffered && !aggregateNegotiated {
		if registration.lane > 0 {
			_ = resp.Body.Close()
			return errTunnelLaneUnsupported
		}
		if registration.negotiation != nil && registration.negotiation.known.Load() && registration.negotiation.aggregate.Load() {
			_ = resp.Body.Close()
			return errTunnelGroupDowngrade
		}
	}
	if aggregateNegotiated && (responseRole != aggregateRole || !flowConfig.Equal(tunnel.DefaultAggregateFlowControlConfig())) {
		_ = resp.Body.Close()
		return errors.New("server acknowledged mismatched aggregate tunnel contract")
	}
	responseGroup, responseLane, laneErr := tunnel.ParseTunnelLaneHeaders(resp.Header, aggregateNegotiated)
	if registration.group != "" && (aggregateNegotiated || registration.lane > 0) &&
		(laneErr != nil || responseGroup != registration.group || responseLane != registration.lane) {
		_ = resp.Body.Close()
		if registration.lane == 0 {
			return errTunnelGroupProtocol
		}
		// A server downgrade can occur after the primary initially enabled
		// extra lanes. Do not repeatedly replace its legacy single connection.
		return errTunnelLaneUnsupported
	}
	if aggregateOffered && !aggregateNegotiated {
		releaseSessionResource()
		releaseSessionResource = func() {}
		laneOwner = nil
		if err := reserveLegacySession(); err != nil {
			_ = resp.Body.Close()
			return err
		}
	}
	negotiatedMaxConcurrentRequests, err := negotiatedAgentTunnelCapacity(resp.Header, maxConcurrentRequests, adaptiveCapacity)
	if err != nil {
		_ = resp.Body.Close()
		return err
	}
	if aggregateNegotiated && aggregateRole == tunnel.TunnelLaneRoleControl {
		controlStreamLimit = min(tunnel.NegotiatedControlStreamLimit, agentTunnelCapacityMaximumInt(negotiatedMaxConcurrentRequests))
		controlBytes, controlErr := tunnel.NegotiatedControlSessionResourceBytesForStreams(initialWindow, controlStreamLimit)
		if controlErr != nil || controlReservation == nil || !controlReservation.activate(negotiatedMaxConcurrentRequests, controlBytes, controlStreamLimit) {
			_ = resp.Body.Close()
			return errors.New("failed to activate negotiated control resource reservation")
		}
	} else {
		capacityRuntime.setMaximum(negotiatedMaxConcurrentRequests)
	}
	rwc, ok := resp.Body.(io.ReadWriteCloser)
	if !ok {
		_ = resp.Body.Close()
		return fmt.Errorf("agent tunnel response body is %T, want io.ReadWriteCloser", resp.Body)
	}
	serveCtx = context.WithValue(serveCtx, receiveWindowContextKey{}, maxStreamWindowSizeBytes)
	var yamuxConfig *yamux.Config
	if aggregateNegotiated {
		if aggregateRole == tunnel.TunnelLaneRoleControl {
			yamuxConfig, err = tunnel.NewNegotiatedControlYamuxConfig(nil, initialWindow, controlStreamLimit)
		} else {
			yamuxConfig, err = tunnel.NewAggregateYamuxConfig(nil, maxStreamWindowSizeBytes, agentTunnelCapacityMaximumInt(negotiatedMaxConcurrentRequests))
		}
	} else {
		yamuxConfig, err = tunnel.NewAgentLegacyYamuxConfig(nil, initialWindow, agentTunnelCapacityMaximumInt(negotiatedMaxConcurrentRequests))
	}
	if err != nil {
		_ = rwc.Close()
		return fmt.Errorf("invalid tunnel yamux configuration: %w", err)
	}
	session, err := yamux.Client(rwc, yamuxConfig)
	if err != nil {
		_ = rwc.Close()
		return fmt.Errorf("failed to initialize tunnel session: %w", err)
	}
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		<-serveCtx.Done()
		_ = session.Close()
	}()
	defer func() { cancel(); <-watcherDone }()
	var aggregateGrowth *tunnel.AggregateReceiveWindowGrowth
	if laneOwner != nil && registration.lane == 0 {
		if !laneOwner.Attach(session, nil) {
			_ = session.Close()
			return tunnel.ErrLaneOwnerUnavailable
		}
		if _, ok := laneOwner.Publish(); !ok {
			_ = session.Close()
			return tunnel.ErrLaneOwnerUnavailable
		}
	}
	if aggregateNegotiated && aggregateRole == tunnel.TunnelLaneRoleBulk {
		if laneOwner != nil {
			if !laneOwner.Attach(session, capacityRuntime.tryReserveAggregateSessionGrowth) {
				_ = session.Close()
				return tunnel.ErrLaneOwnerUnavailable
			}
			aggregateGrowth = laneOwner.Growth()
			if !retirement {
				aggregateGrowth.SetPoolLimit(tunnel.AggregateInitialSessionWindowBytes)
			}
			if retirement {
				if err := tunnel.AcceptLaneRetirement(serveCtx, session, laneOwner.ID); err != nil {
					_ = session.Close()
					return err
				}
			}
			if _, ok := laneOwner.Publish(); !ok {
				_ = session.Close()
				return tunnel.ErrLaneOwnerUnavailable
			}
		} else {
			aggregateGrowth = tunnel.NewAggregateReceiveWindowGrowth(session, capacityRuntime.tryReserveAggregateSessionGrowth)
			aggregateGrowth.SetPoolLimit(tunnel.AggregateInitialSessionWindowBytes)
		}
	}
	if registration.ready != nil {
		registration.ready(laneReady{session: session, id: retirementID, interval: retirementInterval})
	}
	observerConnected := registration.sessionObserver != nil
	defer func() {
		// Growth leases own attached session slabs and outlive every stream.
		// Return them and the initial session promise only after Close has joined
		// Yamux cleanup. Clear the earlier failure-path defer before publishing
		// the observer disconnect boundary.
		_ = session.Close()
		aggregateGrowth.Release()
		releaseSessionResource()
		releaseSessionResource = func() {}
		if observerConnected {
			registration.sessionObserver(tunnelSessionObservation{
				Lane: registration.lane, Aggregate: aggregateNegotiated, Connected: false, Session: session,
			})
		}
	}()
	if observerConnected {
		registration.sessionObserver(tunnelSessionObservation{
			Lane: registration.lane, Aggregate: aggregateNegotiated, Connected: true, Session: session,
		})
	}
	acknowledgedLane := responseGroup == registration.group && responseLane == registration.lane
	if !aggregateNegotiated && registration.lane == 0 {
		// validateLegacyPrimaryAcknowledgment already accepted either an exact
		// modern echo or the fully absent old single-lane response.
		acknowledgedLane = true
	}
	if registration.group != "" && acknowledgedLane && registration.accepted != nil {
		registration.accepted(aggregateNegotiated, aggregateNegotiated || legacyParallelAcknowledged)
	}

	log.Info().
		Int64("advertised_max_streams", maxConcurrentRequests).
		Int64("negotiated_max_streams", negotiatedMaxConcurrentRequests).
		Bool("adaptive_capacity", adaptiveCapacity).
		Bool("aggregate_flow_control", aggregateNegotiated).
		Msg("Connected tunnel successfully")

	var activeControlReservation *agentControlSessionReservation
	if aggregateNegotiated && aggregateRole == tunnel.TunnelLaneRoleControl {
		activeControlReservation = controlReservation
	}
	if err := serveTunnelSessionWithPolicyCapacityAndResources(serveCtx, session, destinationPolicy, capacityRuntime, aggregateGrowth, !aggregateNegotiated, initialWindow, activeControlReservation); err != nil {
		log.Debug().Err(err).Msg("Tunnel session ended")
		return err
	}
	log.Debug().Msg("Tunnel session ended")
	return nil
}

func negotiatedAgentTunnelCapacity(headers http.Header, advertised int64, adaptiveRequested bool) (int64, error) {
	responseMode, err := tunnel.ParseCapacityMode(headers.Get(tunnel.TunnelCapacityModeHeader))
	if err != nil {
		return 0, fmt.Errorf("invalid agent tunnel negotiated capacity mode: %w", err)
	}
	adaptiveAcknowledged := adaptiveRequested && responseMode == tunnel.TunnelCapacityModeAdaptive
	parseMaximum := tunnel.MaxConcurrentAgentRequestsLimit
	if adaptiveAcknowledged {
		parseMaximum = tunnel.MaxAdaptiveConcurrentStreamsLimit
	}
	negotiated, err := tunnel.ParseMaxConcurrentStreams(
		headers.Get(tunnel.TunnelMaxConcurrentStreamsHeader),
		parseMaximum,
	)
	if err != nil {
		return 0, fmt.Errorf("invalid agent tunnel negotiated capacity: %w", err)
	}
	if adaptiveAcknowledged || negotiated < advertised {
		return negotiated, nil
	}
	// The server cannot raise a fixed client limit.
	return advertised, nil
}

func serveTunnelSession(ctx context.Context, session *yamux.Session, destinationPolicy *agentDestinationPolicy) error {
	return serveTunnelSessionWithPolicyAndLimit(ctx, session, destinationPolicy, 0)
}

func serveTunnelSessionWithLimit(ctx context.Context, session *yamux.Session, maxConcurrentRequests int64) error {
	return serveTunnelSessionWithPolicyAndLimit(ctx, session, nil, maxConcurrentRequests)
}

func serveTunnelSessionWithPolicyAndLimit(ctx context.Context, session *yamux.Session, destinationPolicy *agentDestinationPolicy, maxConcurrentRequests int64) error {
	maxConcurrentRequests, err := tunnel.NormalizeMaxConcurrentAgentRequests(maxConcurrentRequests)
	if err != nil {
		return fmt.Errorf("invalid tunnel request limit: %w", err)
	}
	return serveTunnelSessionWithPolicyAndCapacity(
		ctx,
		session,
		destinationPolicy,
		newAgentTunnelCapacityRuntime(maxConcurrentRequests, false, nil),
	)
}

func serveTunnelSessionWithPolicyAndCapacity(ctx context.Context, session *yamux.Session, destinationPolicy *agentDestinationPolicy, capacity *agentTunnelCapacityRuntime, aggregateGrowth ...*tunnel.AggregateReceiveWindowGrowth) error {
	var sessionGrowth *tunnel.AggregateReceiveWindowGrowth
	if len(aggregateGrowth) > 0 {
		sessionGrowth = aggregateGrowth[0]
	}
	return serveTunnelSessionWithPolicyCapacityAndResources(ctx, session, destinationPolicy, capacity, sessionGrowth, false, 0, nil)
}

func serveTunnelSessionWithPolicyCapacityAndResources(ctx context.Context, session *yamux.Session, destinationPolicy *agentDestinationPolicy, capacity *agentTunnelCapacityRuntime, sessionGrowth *tunnel.AggregateReceiveWindowGrowth, legacySupplements bool, initialWindow int64, controlReservation *agentControlSessionReservation) error {
	if capacity == nil {
		capacity = newAgentTunnelCapacityRuntime(tunnel.DefaultMaxConcurrentAgentRequests, false, nil)
	}
	ctx = context.WithValue(ctx, upstreamCapacityContextKey{}, capacity)
	var handlers sync.WaitGroup
	var boundedRejected chan struct{}
	var legacySupplementBytes int64
	if session.AggregateFlowControlEnabled() {
		boundedRejected = make(chan struct{}, tunnel.AggregateRejectedStreamLimit)
	} else if legacySupplements {
		var err error
		legacySupplementBytes, err = tunnel.LegacyReceiveWindowSupplementBytes(initialWindow)
		if err != nil {
			return err
		}
		boundedRejected = make(chan struct{}, tunnel.AgentLegacyRejectedStreamLimit)
	}
	defer func() {
		_ = session.Close()
		handlers.Wait()
	}()
	for {
		stream, err := session.Accept()
		if err != nil {
			if ctx.Err() != nil {
				log.Debug().Err(ctx.Err()).Msg("Tunnel stream accept loop stopped by context")
				return ctx.Err()
			}
			log.Debug().Err(err).Msg("Tunnel stream accept loop stopped")
			return fmt.Errorf("accept tunnel stream: %w", err)
		}
		releaseSupplement := func() {}
		if legacySupplements {
			var ok bool
			releaseSupplement, ok = capacity.tryReserveLegacyStreamSupplement(legacySupplementBytes)
			if !ok {
				reqServerError.Add(1)
				capacity.recordPressureRejection()
				select {
				case boundedRejected <- struct{}{}:
					if rejectAggregateTunnelStreamAtCapacity(stream, "agent_resource_pressure", "agent is temporarily limiting new tunnel requests to its live resource allowance") {
						handlers.Add(1)
						go func(rejected net.Conn) {
							defer handlers.Done()
							releaseAgentTunnelCapacityAfterPeerClose(rejected, func() { <-boundedRejected })
						}(stream)
					} else {
						<-boundedRejected
					}
				default:
					resetRejectedTunnelStream(stream)
				}
				continue
			}
		}
		var (
			release          func()
			capacitySnapshot agentTunnelCapacitySnapshot
			ok               bool
		)
		if controlReservation != nil {
			release, ok = controlReservation.tryAcquire()
			capacitySnapshot = capacity.snapshot()
		} else {
			release, capacitySnapshot, ok = capacity.tryAcquire()
		}
		if !ok {
			reqServerError.Add(1)
			kind := "agent_capacity"
			message := "agent tunnel request capacity reached"
			// A prepaid control denial is exclusively a fixed session/global or
			// actual-total bound. Its resource promise already exists, even when the
			// rest of the process is under pressure.
			if controlReservation == nil && (capacitySnapshot.Adaptive || capacitySnapshot.ResourceLimited) {
				kind = "agent_resource_pressure"
				message = "agent is temporarily limiting new tunnel requests to its live resource allowance"
			}
			if boundedRejected == nil {
				rejectTunnelStreamAtCapacityKind(stream, kind, message)
				releaseSupplement()
				continue
			}
			select {
			case boundedRejected <- struct{}{}:
				// A legacy session envelope prepays a full receive promise for
				// each bounded rejection; aggregate mode retains the equivalent
				// chunks and metadata inside its session pool. Transfer from the
				// per-stream supplement before retaining the response through
				// peer cleanup.
				releaseSupplement()
				releaseSupplement = func() {}
				if rejectAggregateTunnelStreamAtCapacity(stream, kind, message) {
					handlers.Add(1)
					go func(rejected net.Conn) {
						defer handlers.Done()
						releaseAgentTunnelCapacityAfterPeerClose(rejected, func() {
							<-boundedRejected
						})
					}(stream)
				} else {
					<-boundedRejected
				}
			default:
				resetRejectedTunnelStream(stream)
				releaseSupplement()
			}
			continue
		}
		handlers.Add(1)
		go func(stream net.Conn, releaseSupplement func()) {
			defer handlers.Done()
			handlerCtx := ctx
			if controlReservation != nil {
				handlerCtx = context.WithValue(handlerCtx, prepaidControlStreamContextKey{}, true)
			}
			maximum, _ := ctx.Value(receiveWindowContextKey{}).(int64)
			var growing *tunnel.GrowingConn
			if sessionGrowth != nil || session.AggregateFlowControlEnabled() {
				growing = tunnel.NewAggregateGrowingConn(stream, maximum, sessionGrowth)
			} else {
				growing = tunnel.NewGrowingConn(stream, maximum, capacity.tryReserveWindowGrowth)
			}
			stream = growing
			handleTunnelStream(handlerCtx, stream, destinationPolicy)
			releaseAgentTunnelCapacityAfterPeerClose(stream, func() { growing.Release(); release(); releaseSupplement() })
		}(stream, releaseSupplement)
	}
}

func releaseAgentTunnelCapacityAfterPeerClose(stream net.Conn, release func()) {
	if release == nil {
		return
	}
	defer release()
	defer tunnel.DisposeConn(stream)
	if stream == nil {
		return
	}
	// yamux Close sends the local FIN, but its receive window and stream state
	// remain resident until the peer FIN arrives (or StreamCloseTimeout forces
	// cleanup). Keep the lifetime reservation through that drain so rapid
	// upstream closes cannot accumulate uncharged closing streams.
	_ = stream.SetReadDeadline(time.Time{})
	var buffer [4 * 1024]byte
	for {
		if _, err := stream.Read(buffer[:]); err != nil {
			return
		}
	}
}

func rejectTunnelStreamAtCapacity(stream net.Conn) {
	rejectTunnelStreamAtCapacityKind(stream, "agent_capacity", "agent tunnel request capacity reached")
}

func rejectTunnelStreamAtCapacityKind(stream net.Conn, kind, message string) {
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(agentCapacityResponseTimeout))
	if _, err := tunnel.ReadOpenRequest(stream); err != nil {
		return
	}
	_ = tunnel.WriteOpenResponse(stream, tunnel.OpenResponse{
		OK:        false,
		ErrorKind: kind,
		Error:     message,
	})
}

// rejectAggregateTunnelStreamAtCapacity preserves the bounded structured
// error, then holds one pre-reserved rejection slot until peer FIN or forced
// Yamux cleanup. Callers reset immediately when no such slot is available.
func rejectAggregateTunnelStreamAtCapacity(stream net.Conn, kind, message string) bool {
	_ = stream.SetDeadline(time.Now().Add(agentCapacityResponseTimeout))
	if _, err := tunnel.ReadOpenRequest(stream); err != nil {
		resetRejectedTunnelStream(stream)
		return false
	}
	if err := tunnel.WriteOpenResponse(stream, tunnel.OpenResponse{
		OK:        false,
		ErrorKind: kind,
		Error:     message,
	}); err != nil {
		resetRejectedTunnelStream(stream)
		return false
	}
	_ = stream.Close()
	return true
}

func resetRejectedTunnelStream(stream net.Conn) {
	if resetter, ok := stream.(interface{ Reset() error }); ok {
		_ = resetter.Reset()
		return
	}
	_ = stream.Close()
}

func handleTunnelStream(ctx context.Context, stream net.Conn, destinationPolicy *agentDestinationPolicy) {
	defer stream.Close()

	setTunnelOpenRequestReadDeadline(stream)
	openReq, err := tunnel.ReadOpenRequest(stream)
	clearTunnelOpenRequestReadDeadline(stream)
	if err != nil {
		kind := tunnelOpenRequestErrorKind(err)
		reqInternalError.Add(1)
		_ = tunnel.WriteOpenResponse(stream, tunnel.OpenResponse{
			OK:        false,
			ErrorKind: kind,
			Error:     err.Error(),
		})
		return
	}
	startedAt := time.Now()
	log.Debug().
		Str("request_id", openReq.RequestID).
		Str("network", openReq.Network).
		Str("address", redactTunnelAddress(openReq.Address)).
		Msg("Tunnel stream accepted")

	activeRequests.Add(1)
	defer activeRequests.Add(-1)

	var dnsStarted, dnsNanos atomic.Int64
	if openReq.TraceTimings {
		ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
			DNSStart: func(httptrace.DNSStartInfo) { dnsStarted.Store(time.Since(startedAt).Nanoseconds()) },
			DNSDone: func(httptrace.DNSDoneInfo) {
				dnsNanos.Add(time.Since(startedAt).Nanoseconds() - dnsStarted.Load())
			},
		})
	}
	dialStarted := time.Now()
	upstream, err := dialTunnelDestination(ctx, openReq.Network, openReq.Address, destinationPolicy)
	response := tunnel.OpenResponse{OK: err == nil}
	if openReq.TraceTimings {
		response.DialDurationNanos = time.Since(dialStarted).Nanoseconds()
		response.DNSDurationNanos = dnsNanos.Load()
	}
	if err != nil {
		kind := tunnelDialErrorKind(err)
		reqInternalError.Add(1)
		log.Debug().
			Err(err).
			Str("request_id", openReq.RequestID).
			Str("error_kind", kind).
			Str("address", redactTunnelAddress(openReq.Address)).
			Msg("Tunnel stream dial failed")
		response.ErrorKind = kind
		response.Error = err.Error()
		_ = tunnel.WriteOpenResponse(stream, response)
		return
	}
	defer upstream.Close()

	if err := tunnel.WriteOpenResponse(stream, response); err != nil {
		reqInternalError.Add(1)
		return
	}

	received, sent, err := relayTunnelStream(ctx, stream, upstream)
	log.Debug().
		Str("request_id", openReq.RequestID).
		Uint64("bytes_received", received).
		Uint64("bytes_sent", sent).
		Dur("duration", time.Since(startedAt)).
		Err(err).
		Msg("Tunnel stream relay finished")
	if err != nil && ctx.Err() == nil {
		reqInternalError.Add(1)
		log.Debug().Err(err).Str("request_id", openReq.RequestID).Msg("Tunnel stream relay failed")
		return
	}
	reqSuccess.Add(1)
}

func setTunnelOpenRequestReadDeadline(conn net.Conn) {
	if agentTunnelOpenRequestTimeout <= 0 {
		return
	}
	_ = conn.SetReadDeadline(time.Now().Add(agentTunnelOpenRequestTimeout))
}

func clearTunnelOpenRequestReadDeadline(conn net.Conn) {
	_ = conn.SetReadDeadline(time.Time{})
}

func dialTunnelDestination(ctx context.Context, network string, address string, destinationPolicy *agentDestinationPolicy) (net.Conn, error) {
	dialAddress := address
	if agentTunnelDialTimeout <= 0 {
		if destinationPolicy != nil {
			var err error
			dialAddress, err = destinationPolicy.dialAddress(ctx, network, address)
			if err != nil {
				return nil, err
			}
		}
		return agentTunnelDialNetwork(ctx, network, dialAddress)
	}
	dialCtx, cancel := context.WithTimeout(ctx, agentTunnelDialTimeout)
	defer cancel()
	if destinationPolicy != nil {
		var err error
		dialAddress, err = destinationPolicy.dialAddress(dialCtx, network, address)
		if err != nil {
			return nil, err
		}
	}
	return agentTunnelDialNetwork(dialCtx, network, dialAddress)
}

type upstreamSocketBufferContextKey struct{}
type upstreamCapacityContextKey struct{}
type receiveWindowContextKey struct{}
type prepaidControlStreamContextKey struct{}

var errUpstreamSocketResourcePressure = errors.New("upstream TCP buffer resource pressure")

func reserveUpstreamSocketExcess(ctx context.Context, socketBytes, included int64) (func(), bool) {
	excess := max(0, socketBytes-included)
	prepaidControl, _ := ctx.Value(prepaidControlStreamContextKey{}).(bool)
	if prepaidControl && excess == 0 {
		return func() {}, true
	}
	capacity, _ := ctx.Value(upstreamCapacityContextKey{}).(*agentTunnelCapacityRuntime)
	return capacity.tryReserveWindowGrowth(excess)
}

func dialTunnelNetwork(ctx context.Context, network string, address string) (net.Conn, error) {
	configuredBuffer, _ := ctx.Value(upstreamSocketBufferContextKey{}).(int64)
	socketBufferBytes, err := tunnel.NormalizeUpstreamSocketBufferBytes(configuredBuffer)
	if err != nil {
		return nil, err
	}
	dialer := agentTunnelDialer()
	conn, err := dialer.DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	if tcp, ok := conn.(*net.TCPConn); ok {
		socketBytes, err := tcpsocket.Configure(tcp, socketBufferBytes)
		if err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("account upstream TCP buffers: %w", err)
		}
		// Explicit buffers are included in the initial stream charge. Auto mode
		// uses the same baseline while measured pressure observes queue growth.
		included := max(tcpsocket.BaseMemoryBytes, 4*socketBufferBytes)
		// Reserve even a zero-byte excess. The stream was admitted before the
		// origin dial, and a fresh controller check must still fail closed if
		// measured pressure became critical while that dial was in flight. A
		// negotiated control stream is the sole exception: its base socket promise
		// was prepaid before the tunnel upgrade. Unexpected positive excess still
		// needs fresh credit and fails closed under pressure.
		release, ok := reserveUpstreamSocketExcess(ctx, socketBytes, included)
		if !ok {
			_ = conn.Close()
			return nil, errUpstreamSocketResourcePressure
		}
		return &tcpsocket.AccountedConn{TCPConn: tcp, Release: release}, nil
	}
	return conn, nil
}

func agentTunnelDialer() net.Dialer {
	return net.Dialer{Timeout: agentTunnelDialTimeout}
}

func tunnelDialErrorKind(err error) string {
	if errors.Is(err, errUpstreamSocketResourcePressure) {
		return "agent_resource_pressure"
	}
	if errors.Is(err, errAgentDestinationForbidden) {
		return "dial_forbidden"
	}
	if isTimeoutError(err) {
		return "dial_timeout"
	}
	return "dial_failed"
}

func tunnelOpenRequestErrorKind(err error) string {
	if errors.Is(err, tunnel.ErrUnsupportedVersion) {
		return "unsupported_version"
	}
	if isTimeoutError(err) {
		return "open_request_timeout"
	}
	return "invalid_open_request"
}

func relayTunnelStream(ctx context.Context, stream net.Conn, upstream net.Conn) (uint64, uint64, error) {
	type relayResult struct {
		direction string
		bytes     int64
		err       error
	}
	errCh := make(chan relayResult, 2)
	go func() {
		n, err := io.Copy(upstream, stream)
		bytesReceived.Add(uint64(n))
		errCh <- relayResult{direction: "received", bytes: n, err: err}
	}()
	go func() {
		n, err := io.Copy(stream, upstream)
		bytesSent.Add(uint64(n))
		errCh <- relayResult{direction: "sent", bytes: n, err: err}
	}()

	var first, second relayResult
	var cancelErr error
	select {
	case first = <-errCh:
		_ = stream.Close()
		_ = upstream.Close()
	case <-ctx.Done():
		cancelErr = ctx.Err()
		cancelTunnelRelay(stream, upstream)
		first = <-errCh
		second = <-errCh
	}

	if cancelErr == nil {
		select {
		case second = <-errCh:
		case <-ctx.Done():
			cancelErr = ctx.Err()
			cancelTunnelRelay(stream, upstream)
			second = <-errCh
		}
	}

	var received uint64
	var sent uint64
	for _, result := range []relayResult{first, second} {
		if result.direction == "received" {
			received = uint64(result.bytes)
		} else {
			sent = uint64(result.bytes)
		}
	}
	if cancelErr != nil {
		return received, sent, cancelErr
	}
	err := first.err
	if err == nil || errors.Is(err, net.ErrClosed) {
		err = second.err
	}
	if errors.Is(err, net.ErrClosed) {
		return received, sent, nil
	}
	return received, sent, err
}

func cancelTunnelRelay(stream net.Conn, upstream net.Conn) {
	_ = stream.SetDeadline(time.Now())
	_ = stream.Close()
	_ = upstream.Close()
}

func redactTunnelAddress(address string) string {
	_, port, err := net.SplitHostPort(strings.TrimSpace(address))
	if err != nil {
		return "<invalid>"
	}
	if port == "" {
		return "<host>"
	}
	return net.JoinHostPort("<host>", port)
}

func isTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func startStatsReporter(ctx context.Context, httpClient *http.Client, mgmtURL string, agentPublicID string, agentToken string, trustStores ...*managementTrustStore) {
	var trustStore *managementTrustStore
	if len(trustStores) > 0 {
		trustStore = trustStores[0]
	}
	startStatsReporterWithCapacity(ctx, httpClient, mgmtURL, agentPublicID, agentToken, trustStore, nil)
}

func startStatsReporterWithCapacity(ctx context.Context, httpClient *http.Client, mgmtURL string, agentPublicID string, agentToken string, trustStore *managementTrustStore, capacity *agentTunnelCapacityRuntime) {
	if ctx == nil {
		ctx = context.Background()
	}
	client := p2pstreamv1connect.NewAgentManagementServiceClient(
		httpClient,
		mgmtURL,
		connect.WithGRPC(), // We can use gRPC or Connect protocol, let's use default Connect or GRPC
	)
	runStatsReporterWithCapacity(ctx, client, agentPublicID, agentToken, sysmetrics.NewProcessCPUSampler(), trustStore, capacity)
}

func runStatsReporter(ctx context.Context, client agentStatsReportClient, agentPublicID string, agentToken string, cpuSampler *sysmetrics.ProcessCPUSampler, trustStores ...*managementTrustStore) {
	var trustStore *managementTrustStore
	if len(trustStores) > 0 {
		trustStore = trustStores[0]
	}
	runStatsReporterWithCapacity(ctx, client, agentPublicID, agentToken, cpuSampler, trustStore, nil)
}

func runStatsReporterWithCapacity(ctx context.Context, client agentStatsReportClient, agentPublicID string, agentToken string, cpuSampler *sysmetrics.ProcessCPUSampler, trustStore *managementTrustStore, capacity *agentTunnelCapacityRuntime) {
	if ctx == nil {
		ctx = context.Background()
	}
	interval := agentStatsReportInterval
	if interval <= 0 {
		interval = 5 * time.Second
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var pressureTicker *time.Ticker
	var pressureTick <-chan time.Time
	lastPressure := sysmetrics.MemoryPressureUnknown
	if capacity != nil && capacity.adaptive {
		pressureTicker = time.NewTicker(250 * time.Millisecond)
		pressureTick = pressureTicker.C
		lastPressure = capacity.snapshot().Pressure
		defer pressureTicker.Stop()
	}
	lastTransitionReport := time.Time{}
	report := func() {
		if err := reportAgentStatsWithCapacity(ctx, client, agentPublicID, agentToken, cpuSampler, trustStore, capacity); err != nil && ctx.Err() == nil {
			log.Debug().Err(err).Msg("Failed to report stats")
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			report()
		case now := <-pressureTick:
			pressure := capacity.snapshot().Pressure
			if pressure != lastPressure && (lastTransitionReport.IsZero() || now.Sub(lastTransitionReport) >= time.Second) {
				lastPressure = pressure
				lastTransitionReport = now
				report()
			}
		}
	}
}

func reportAgentStats(ctx context.Context, client agentStatsReportClient, agentPublicID string, agentToken string, cpuSampler *sysmetrics.ProcessCPUSampler, trustStores ...*managementTrustStore) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var trustStore *managementTrustStore
	if len(trustStores) > 0 {
		trustStore = trustStores[0]
	}
	return reportAgentStatsWithCapacity(ctx, client, agentPublicID, agentToken, cpuSampler, trustStore, nil)
}

func reportAgentStatsWithCapacity(ctx context.Context, client agentStatsReportClient, agentPublicID string, agentToken string, cpuSampler *sysmetrics.ProcessCPUSampler, trustStore *managementTrustStore, capacity *agentTunnelCapacityRuntime) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	req := buildAgentStatsRequestWithCapacity(agentPublicID, cpuSampler, trustStore, capacity)

	connectReq := connect.NewRequest(req)
	connectReq.Header().Set("Authorization", "Bearer "+agentToken)

	reportCtx := ctx
	cancel := func() {}
	if agentStatsReportTimeout > 0 {
		reportCtx, cancel = context.WithTimeout(ctx, agentStatsReportTimeout)
	}
	defer cancel()

	response, err := client.ReportStats(reportCtx, connectReq)
	if err != nil {
		return err
	}
	if trustStore != nil && response != nil && response.Msg != nil && response.Msg.ManagementTrustUpdate != nil {
		if err := trustStore.apply(response.Msg.ManagementTrustUpdate); err != nil {
			log.Warn().Err(err).Uint64("generation", response.Msg.ManagementTrustUpdate.Generation).Msg("Rejected management trust update")
		}
	}
	return nil
}

func buildAgentStatsRequest(agentPublicID string, cpuSampler *sysmetrics.ProcessCPUSampler, trustStores ...*managementTrustStore) *p2pstreamv1.AgentStatsRequest {
	var trustStore *managementTrustStore
	if len(trustStores) > 0 {
		trustStore = trustStores[0]
	}
	return buildAgentStatsRequestWithCapacity(agentPublicID, cpuSampler, trustStore, nil)
}

func buildAgentStatsRequestWithCapacity(agentPublicID string, cpuSampler *sysmetrics.ProcessCPUSampler, trustStore *managementTrustStore, capacity *agentTunnelCapacityRuntime) *p2pstreamv1.AgentStatsRequest {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	cpuPercent := 0.0
	if cpuSampler != nil {
		if sampled, ok, err := cpuSampler.Sample(); err == nil && ok {
			cpuPercent = sampled
		}
	}

	request := &p2pstreamv1.AgentStatsRequest{
		MemorySysMb:      agentStatsMemorySysMB(mem),
		NumGoroutine:     int64(runtime.NumGoroutine()),
		CpuPercent:       cpuPercent,
		ActiveRequests:   activeRequests.Load(),
		ReqSuccess:       int64(reqSuccess.Swap(0)),
		ReqClientError:   int64(reqClientError.Swap(0)),
		ReqServerError:   int64(reqServerError.Swap(0)),
		ReqInternalError: int64(reqInternalError.Swap(0)),
		BytesReceived:    bytesReceived.Swap(0),
		BytesSent:        bytesSent.Swap(0),
		AgentPublicId:    agentPublicID,
		AgentVersion:     buildinfo.Version,
		AgentCommit:      buildinfo.Commit,
	}
	if capacity != nil {
		snapshot := capacity.snapshot()
		request.TunnelCapacityAdaptive = snapshot.Adaptive
		request.TunnelAdmissionLimit = int64(snapshot.AdmissionLimit)
		request.TunnelStreamsInUse = int64(snapshot.InUse)
		request.MemoryPressure = snapshot.Pressure.String()
		request.MemoryUsageBytes = snapshot.MemoryUsedBytes
		request.MemoryLimitBytes = snapshot.MemoryLimitBytes
		request.MemorySource = snapshot.MemorySource
		request.TunnelPressureRejections = snapshot.RejectedPressure
		request.TunnelLimitRejections = snapshot.RejectedFixedLimit
		request.FileDescriptorsUsed = snapshot.FileDescriptorsUsed
		request.FileDescriptorsLimit = snapshot.FileDescriptorsLimit
		request.ResourcePressureReason = snapshot.PressureReason
		request.ResourceSampleError = snapshot.SampleError
		if !snapshot.LastGoodSampleAt.IsZero() {
			request.ResourceLastGoodUnixMillis = snapshot.LastGoodSampleAt.UnixMilli()
		}
	}
	if trustStore != nil {
		request.ManagementTrustStatus = trustStore.snapshot()
	}
	return request
}

func agentStatsMemorySysMB(mem runtime.MemStats) int64 {
	return int64(mem.Sys / 1024 / 1024)
}
