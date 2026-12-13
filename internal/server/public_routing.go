package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/yamux"
	"github.com/rs/zerolog/log"

	p2pstreamv1 "p2pstream/gen/proto/p2pstream/v1"
	"p2pstream/internal/tunnel"
)

var errNoRouteBackendAvailable = errors.New("no route backend available")
var errNoRouteTargetAvailable = errors.New("no route target available")
var errNoPublicRouteAvailable = errors.New("no public route available")
var errMalformedPublicAuthority = errors.New("malformed request authority")
var errPublicSiteSNIMismatch = errors.New("TLS server name does not match request host")
var errPublicTrafficShaperPolicyMatch = errors.New("public traffic shaper policy match failed")

var agentOpenHandshakeTimeout = 10 * time.Second

const defaultAgentStreamCapacityWaitTimeout = 10 * time.Second

type publicRouteTargetHealthConfig struct {
	ID                            int64
	Name                          string
	TargetOrigin                  string
	TargetType                    string
	Transport                     string
	LoadBalancing                 string
	DestinationPolicy             directDestinationPolicy
	TLSSkipVerify                 bool
	StaticStatusCode              int
	StaticResponseHeaders         []publicResponseHeader
	StaticResponseBody            string
	StaticResponseBodyMode        string
	StaticResponseTemplateID      int64
	UpstreamRequestHeaders        []publicRequestHeader
	UpstreamBasicAuth             publicRouteTargetBasicAuthConfig
	UpstreamResponseHeaderTimeout time.Duration
	Enabled                       bool
	ParsedOrigin                  *url.URL
	AgentAssignments              []publicRouteTargetAgentAssignment
	HealthCheck                   publicRouteTargetHealthCheckConfig
}

type publicAgentConfig struct {
	ID       int64
	PublicID string
	Name     string
	Enabled  bool
	Labels   map[string]string
}

type publicRouteTargetAgentAssignment struct {
	TargetID int64
	AgentID  int64
	Position int64
	Weight   int64
	Enabled  bool
}

type publicResponseHeader struct {
	Name  string
	Value string
}

type publicRequestHeader struct {
	Name      string
	Value     string
	Sensitive bool
}

type publicRouteTargetBasicAuthConfig struct {
	Enabled  bool
	Username string
	Password string
}

type publicRouteTargetHealthCheckConfig struct {
	Enabled            bool
	Method             string
	Path               string
	Interval           time.Duration
	Timeout            time.Duration
	HealthyThreshold   int64
	UnhealthyThreshold int64
	ExpectedStatusMin  int64
	ExpectedStatusMax  int64
}

type publicAgentSelectorConfig struct {
	MatchLabels map[string]string
}

type publicRouteTargetConfig struct {
	ID                            int64
	RouteID                       int64
	Name                          string
	Position                      int64
	PriorityGroup                 int64
	Weight                        int64
	Enabled                       bool
	TargetType                    string
	URL                           string
	Transport                     string
	AgentSelector                 publicAgentSelectorConfig
	AgentLoadBalancing            string
	DestinationPolicy             directDestinationPolicy
	TLSSkipVerify                 bool
	UpstreamResponseHeaderTimeout time.Duration
	UpstreamRequestHeaders        []publicRequestHeader
	UpstreamBasicAuth             publicRouteTargetBasicAuthConfig
	HealthCheck                   publicRouteTargetHealthCheckConfig
	StaticStatusCode              int
	StaticResponseHeaders         []publicResponseHeader
	StaticResponseBody            string
	StaticResponseBodyMode        string
	StaticResponseTemplateID      int64
	ParsedURL                     *url.URL
	// transportOrigin is derived before snapshot publication. Published target
	// configurations and their ParsedURL are immutable; health/manual configs
	// leave this empty and retain the legacy origin calculation.
	transportOrigin string
}

type publicListenerConfig struct {
	ID          int64
	Name        string
	BindAddress string
	Port        int64
	Protocol    string
	Enabled     bool
}

type publicRouteConfig struct {
	ID                         int64
	ListenerID                 int64
	SiteID                     int64
	Priority                   int64
	HostPattern                string
	PathPrefix                 string
	TargetLoadBalancing        string
	IsDefault                  bool
	Targets                    []publicRouteTargetConfig
	Action                     string
	RedirectTargetMode         string
	RedirectTarget             string
	RedirectStatusCode         int64
	RedirectPreservePathSuffix bool
	RedirectPreserveQuery      bool
	PathSecurityMode           string
	AccessPolicyID             int64
	Enabled                    bool
}

type publicSiteConfig struct {
	ID                int64
	ListenerID        int64
	Name              string
	Enabled           bool
	Published         bool
	DefaultSite       bool
	CanonicalHostname string
	PrimaryHostname   string
}

type publicSiteHostConfig struct {
	ID              int64
	SiteID          int64
	HostnamePattern string
	Primary         bool
	Behavior        string
}

type publicSiteListenerBindingConfig struct {
	SiteID             int64
	ListenerID         int64
	Behavior           string
	RedirectListenerID int64
	RedirectHostname   string
}

type publicTLSCertificateConfig struct {
	ID                int64
	ListenerID        int64
	HostnamePattern   string
	CertPath          string
	KeyPath           string
	Enabled           bool
	Source            string
	ACMEChallengeType string
	Status            string
}

type publicProxySnapshot struct {
	gatewayCookies         map[string]bool
	AccessProviders        map[int64]publicAccessProviderConfig
	AccessPolicies         map[int64]publicAccessPolicyConfig
	AccessHeaderNames      []string
	RouteTargets           map[int64]publicRouteTargetConfig
	Agents                 map[int64]publicAgentConfig
	Listeners              map[int64]publicListenerConfig
	Sites                  map[int64]publicSiteConfig
	SiteHostsByListener    map[int64][]publicSiteHostConfig
	SiteBindingsByListener map[int64][]publicSiteListenerBindingConfig
	DefaultSiteByListener  map[int64]publicSiteListenerBindingConfig
	RoutesByListener       map[int64][]publicRouteConfig
	RoutesBySite           map[int64][]publicRouteConfig
	CertsByListener        map[int64][]publicTLSCertificateConfig
	RateLimitRules         []publicRateLimitRuleConfig
	TrafficShaperRules     []publicTrafficShaperRuleConfig
	WafCaptchaProviders    map[int64]publicWafCaptchaProviderConfig
	WafRules               []publicWafRuleConfig
	WafCookieSecret        []byte
	CacheSettings          publicCacheSettingsConfig
	CacheRules             []publicCacheRuleConfig
	RetryRules             []publicRetryRuleConfig
	CacheFingerprint       string
	ResponseTemplates      map[int64]publicResponseTemplateConfig
	ClientIdentity         *ClientIdentityResolver
}

type publicRouteResolution struct {
	Snapshot                            *publicProxySnapshot
	Target                              publicRouteTargetConfig
	Agent                               *AgentConn
	Listener                            publicListenerConfig
	Route                               publicRouteConfig
	Action                              string
	DefaultRoute                        bool
	ListenerID                          sql.NullInt64
	RouteTargetID                       sql.NullInt64
	RouteID                             sql.NullInt64
	AgentID                             sql.NullInt64
	RateLimitRuleID                     int64
	RateLimitRuleName                   string
	RateLimitAlgorithm                  string
	TrafficShaperRuleID                 int64
	TrafficShaperRuleName               string
	TrafficShaperBudgetScope            string
	TrafficShaperUploadBytesPerSecond   int64
	TrafficShaperDownloadBytesPerSecond int64
	TrafficShaperRequestExemptBytes     int64
	TrafficShaperResponseExemptBytes    int64
	WafRuleID                           int64
	WafRuleName                         string
	WafAction                           string
	WafActivationMode                   string
	WafAutomaticActive                  bool
	WafChallengeKind                    string
	CacheRuleID                         int64
	CacheRuleName                       string
	CacheStatus                         string
	CacheKeyDigest                      string
	RouteLoadBalancing                  string
	RouteFallbackSelected               bool
	RetryRuleID                         int64
	RetryRuleName                       string
	RetryCount                          int64
	RetryOutcome                        string
}

type publicRouteMatch struct {
	Snapshot     *publicProxySnapshot
	Listener     publicListenerConfig
	Route        publicRouteConfig
	DefaultRoute bool
	Err          error
}

type proxyRequestObservability struct {
	requestBytes     *atomic.Uint64
	responseRecorder *proxyResponseRecorder
}

func (o proxyRequestObservability) requestBytesValue() uint64 {
	if o.requestBytes == nil {
		return 0
	}
	return o.requestBytes.Load()
}

func (o proxyRequestObservability) responseBytesValue() uint64 {
	if o.responseRecorder == nil {
		return 0
	}
	return o.responseRecorder.responseBytes()
}

func (a *App) publicProxyHandler(listenerID int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.updateHeld.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		servePublicProxyRequest(reusablePublicProxyContexts, a, listenerID, w, r)
	}
}

func servePublicProxyRequest(pool *boundedPublicProxyContextPool, app *App, listenerID int64, w http.ResponseWriter, r *http.Request) {
	ctx := pool.acquire()
	defer pool.release(ctx)
	initializePublicProxyContext(ctx, app, listenerID, w, r)
	ctx.run()
}

func trafficShaperDecisionIfSelected(decision publicTrafficShaperDecision, selected bool) *publicTrafficShaperDecision {
	if !selected {
		return nil
	}
	owned := decision
	return &owned
}

func writeNoRouteTargetAvailable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = io.WriteString(w, `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Service unavailable</title></head>
<body style="margin:0;min-height:100vh;display:grid;place-items:center;background:#080a0d;color:#f4f7fa;font-family:Trebuchet MS,Verdana,sans-serif;padding:32px">
<main style="max-width:680px;border:1px solid #29313a;background:#11161c;padding:40px">
<p style="margin:0 0 12px;color:#34d399;text-transform:uppercase;font-size:12px;letter-spacing:0">p2pstream route unavailable</p>
<h1 style="margin:0 0 16px;font-size:42px;line-height:1">No target is available</h1>
<p style="margin:0;color:#9aa8b5;line-height:1.6">The matched route has no enabled, healthy, or connected target available.</p>
</main>
</body>
</html>`)
}

func applyTrafficShaperResolutionFields(resolution *publicRouteResolution, decision publicTrafficShaperDecision) {
	if resolution == nil {
		return
	}
	resolution.TrafficShaperRuleID = decision.Rule.ID
	resolution.TrafficShaperRuleName = decision.Rule.Name
	resolution.TrafficShaperBudgetScope = decision.Rule.BudgetScope
	resolution.TrafficShaperUploadBytesPerSecond = decision.Rule.UploadBytesPerSecond
	resolution.TrafficShaperDownloadBytesPerSecond = decision.Rule.DownloadBytesPerSecond
	resolution.TrafficShaperRequestExemptBytes = decision.Rule.RequestExemptBytes
	resolution.TrafficShaperResponseExemptBytes = decision.Rule.ResponseExemptBytes
}

func (a *App) redirectRouteResponse(w http.ResponseWriter, r *http.Request, resolution publicRouteResolution, trace *trafficRequestTrace, observability proxyRequestObservability) {
	startedAt := time.Now()
	statusCode := int(resolution.Route.RedirectStatusCode)
	if statusCode == 0 {
		statusCode = int(defaultRedirectStatusCode)
	}
	errorKind := ""
	location, err := redirectLocationForRequest(r, resolution.Route)
	if err != nil {
		statusCode = http.StatusInternalServerError
		errorKind = "redirect_failed"
		http.Error(w, "Redirect configuration is invalid", http.StatusInternalServerError)
	} else {
		w.Header().Set("Location", location)
		w.WriteHeader(statusCode)
	}
	defer func() {
		attributes := map[string]string{
			"handler":              "redirect",
			"route_action":         publicRouteActionRedirect,
			"redirect_target_mode": resolution.Route.RedirectTargetMode,
		}
		if location != "" {
			attributes["redirect_location"] = trafficTraceRedactedValue
		}
		if trace != nil {
			stage := p2pstreamv1.TrafficTraceStage_TRAFFIC_TRACE_STAGE_RESPONSE_SENT
			if errorKind != "" {
				stage = p2pstreamv1.TrafficTraceStage_TRAFFIC_TRACE_STAGE_FAILED
			}
			trace.emit(stage, &resolution, nil, statusCode, errorKind, w.Header(), attributes)
		}
		a.recordProxyRequestEventWithIDsAndContext(
			context.Background(),
			statusCode,
			time.Since(startedAt),
			errorKind,
			resolution.ListenerID,
			resolution.RouteID,
			sql.NullInt64{},
			observability.requestBytesValue(),
			observability.responseBytesValue(),
			proxyRequestContextFromResolution(r, resolution),
		)
	}()
}

func (a *App) staticTargetResponse(w http.ResponseWriter, r *http.Request, resolution publicRouteResolution, trace *trafficRequestTrace, shaper *publicTrafficShaperDecision, observability proxyRequestObservability) {
	startedAt := time.Now()
	errorKind := ""
	statusCode := resolution.Target.StaticStatusCode
	if statusCode == 0 {
		statusCode = int(defaultStaticStatusCode)
	}
	shaper = a.publicTrafficShaperForResponse(resolution.Snapshot, resolution.Listener.ID, r, statusCode, shaper)
	if shaper != nil && shaper.MatchError == nil {
		applyTrafficShaperResolutionFields(&resolution, *shaper)
	}
	defer func() {
		if trace != nil {
			stage := p2pstreamv1.TrafficTraceStage_TRAFFIC_TRACE_STAGE_RESPONSE_SENT
			if errorKind != "" {
				stage = p2pstreamv1.TrafficTraceStage_TRAFFIC_TRACE_STAGE_FAILED
			}
			trace.emit(stage, &resolution, nil, statusCode, errorKind, w.Header(), map[string]string{"handler": "static"})
		}
		a.recordProxyRequestEventWithRouteTargetCacheAndContext(
			context.Background(),
			statusCode,
			time.Since(startedAt),
			errorKind,
			resolution.ListenerID,
			resolution.RouteID,
			resolution.RouteTargetID,
			sql.NullInt64{},
			"",
			sql.NullInt64{},
			sql.NullInt64{},
			"",
			0,
			observability.requestBytesValue(),
			observability.responseBytesValue(),
			proxyRequestContextFromResolution(r, resolution),
		)
	}()
	if shaper != nil && shaper.MatchError != nil {
		statusCode = http.StatusServiceUnavailable
		errorKind = publicPolicyMatchFailureErrorKind
		http.Error(w, strings.TrimSuffix(publicPolicyMatchFailureBody, "\n"), statusCode)
		return
	}

	for _, header := range resolution.Target.StaticResponseHeaders {
		w.Header().Add(header.Name, header.Value)
	}
	w.WriteHeader(statusCode)
	if trace != nil {
		trace.emit(
			p2pstreamv1.TrafficTraceStage_TRAFFIC_TRACE_STAGE_UPSTREAM_RESPONDED,
			&resolution,
			nil,
			statusCode,
			"",
			w.Header(),
			map[string]string{"handler": "static"},
		)
	}
	if !shouldWriteStaticResponseBody(r.Method, statusCode) {
		return
	}
	body := io.NopCloser(strings.NewReader(resolution.Target.StaticResponseBody))
	if shaper != nil {
		body = shaper.wrapDownloadBody(r.Context(), body)
	}
	defer body.Close()
	_, _ = io.Copy(w, body)
}

func (a *App) proxyDirectTargetRequest(w http.ResponseWriter, r *http.Request, resolution publicRouteResolution, trace *trafficRequestTrace, shaper *publicTrafficShaperDecision, cacheDecision *publicCacheDecision, observability proxyRequestObservability) {
	a.proxyDirectTargetRequestWithResolution(w, r, &resolution, trace, shaper, cacheDecision, observability)
}

func (a *App) proxyAgentTargetRequest(w http.ResponseWriter, r *http.Request, resolution publicRouteResolution, trace *trafficRequestTrace, shaper *publicTrafficShaperDecision, cacheDecision *publicCacheDecision, observability proxyRequestObservability) {
	a.proxyAgentTargetRequestWithResolution(w, r, &resolution, trace, shaper, cacheDecision, observability)
}

func (a *App) proxyDirectTargetRequestWithResolution(w http.ResponseWriter, r *http.Request, resolution *publicRouteResolution, trace *trafficRequestTrace, shaper *publicTrafficShaperDecision, cacheDecision *publicCacheDecision, observability proxyRequestObservability) {
	a.proxyRouteTargetRequest(w, r, resolution, nil, trace, shaper, cacheDecision, observability)
}

func (a *App) proxyAgentTargetRequestWithResolution(w http.ResponseWriter, r *http.Request, resolution *publicRouteResolution, trace *trafficRequestTrace, shaper *publicTrafficShaperDecision, cacheDecision *publicCacheDecision, observability proxyRequestObservability) {
	a.proxyRouteTargetRequest(w, r, resolution, resolution.Agent, trace, shaper, cacheDecision, observability)
}

func (a *App) proxyRouteTargetRequest(w http.ResponseWriter, r *http.Request, resolution *publicRouteResolution, agent *AgentConn, trace *trafficRequestTrace, shaper *publicTrafficShaperDecision, cacheDecision *publicCacheDecision, observability proxyRequestObservability) {
	startedAt := time.Now()
	statusCode := http.StatusOK
	errorKind := ""
	handler := "direct"
	var selectedAgentID sql.NullInt64
	var retryResult *publicRetryAttemptResult
	if resolution.Target.Transport == publicRouteTargetTransportAgent {
		handler = "agent_target"
	}
	defer func() {
		finalAgent := agent
		if retryResult != nil {
			retryResult.applyToResolution(resolution)
			if errorKind == "" && retryResult.TerminalErrorKind != "" {
				errorKind = retryResult.TerminalErrorKind
			}
			if retryResult.FinalAgent != nil {
				finalAgent = retryResult.FinalAgent
				selectedAgentID = sql.NullInt64{Int64: finalAgent.AgentID, Valid: true}
			}
		}
		if trace != nil {
			stage := p2pstreamv1.TrafficTraceStage_TRAFFIC_TRACE_STAGE_RESPONSE_SENT
			if errorKind != "" {
				stage = p2pstreamv1.TrafficTraceStage_TRAFFIC_TRACE_STAGE_FAILED
			}
			attributes := map[string]string{"handler": handler}
			if retryResult != nil && retryResult.ReplaySkippedReason != "" {
				attributes["retry_skip_reason"] = retryResult.ReplaySkippedReason
			}
			trace.emit(stage, resolution, finalAgent, statusCode, errorKind, w.Header(), attributes)
		}
		event := proxyRequestEvent{
			StatusCode: statusCode, Duration: time.Since(startedAt), ErrorKind: errorKind,
			ListenerID: resolution.ListenerID, RouteID: resolution.RouteID, RouteTargetID: resolution.RouteTargetID,
			AgentID: selectedAgentID, CacheRuleID: cacheRuleID(cacheDecision), CacheStatus: cacheStatus(cacheDecision),
			CacheBytes: cacheBytes(cacheDecision), RequestBytes: observability.requestBytesValue(),
			ResponseBytes: observability.responseBytesValue(), Context: proxyRequestContextFromResolution(r, *resolution),
		}
		if cacheDecision == nil {
			// Bypasses keep their decision on the pipeline's stack. The owned
			// resolution still carries attribution; only retained miss decisions
			// can acquire final storage status and byte counts while forwarding.
			event.CacheRuleID = sql.NullInt64{Int64: resolution.CacheRuleID, Valid: resolution.CacheRuleID != 0}
			event.CacheStatus = resolution.CacheStatus
		}
		if retryResult != nil {
			event.RetryRuleID = publicRetryRuleID(retryResult)
			event.RetryCount = retryResult.RetryCount
			event.RetryOutcome = retryResult.Outcome
			event.RetryErrorKind = retryResult.FirstErrorKind
			if retryResult.FirstFailedAgent != nil {
				event.RetryFailedAgentID = sql.NullInt64{Int64: retryResult.FirstFailedAgent.AgentID, Valid: true}
			}
		}
		a.recordProxyRequestEvent(context.Background(), event)
	}()

	targetOrigin := resolution.Target.ParsedURL
	if targetOrigin == nil {
		statusCode = http.StatusBadGateway
		errorKind = "target_unavailable"
		http.Error(w, "Selected target is unavailable", http.StatusBadGateway)
		return
	}
	if resolution.Target.Transport == publicRouteTargetTransportAgent {
		if agent == nil {
			statusCode = http.StatusServiceUnavailable
			errorKind = "no_target_agent"
			http.Error(w, "No matching route target agent connected", http.StatusServiceUnavailable)
			return
		}
		selectedAgentID = sql.NullInt64{Int64: agent.AgentID, Valid: true}
		resolution.AgentID = selectedAgentID
	}

	id := uuid.Nil
	if trace != nil {
		id = trace.uuid()
	}
	if id == uuid.Nil && (agent != nil || trace != nil) {
		var err error
		id, err = uuid.NewV7()
		if err != nil {
			statusCode = http.StatusInternalServerError
			errorKind = "request_id_failed"
			http.Error(w, "Failed to generate ID", http.StatusInternalServerError)
			return
		}
	}

	if trace != nil && agent == nil {
		attributes := map[string]string{"handler": handler, "upstream": redactSensitiveTraceURL(targetOrigin.String())}
		trace.emit(
			p2pstreamv1.TrafficTraceStage_TRAFFIC_TRACE_STAGE_UPSTREAM_STARTED,
			resolution,
			agent,
			0,
			"",
			nil,
			attributes,
		)
	}

	var transport http.RoundTripper
	if agent != nil {
		retryResult = &publicRetryAttemptResult{}
		// Retry attempts and streaming response observation can outlive an
		// individual ReverseProxy callback, so the round tripper owns its
		// resolution snapshot instead of retaining the pooled context pointer.
		transport = &publicAgentAttemptRoundTripper{
			app: a, snapshot: resolution.Snapshot, resolution: *resolution, initial: agent,
			rule: selectPublicRetryRule(resolution.Snapshot, r, *resolution), trace: trace,
			shaper: shaper, requestID: id.String(), result: retryResult,
		}
	} else {
		transport = a.directTargetTransport(resolution.Target)
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(proxyReq *httputil.ProxyRequest) {
			removeGatewayCookies(proxyReq.Out.Header, resolution.Snapshot)
			applyUpstreamTargetRequestConfig(proxyReq.Out, resolution.Target)
			applyTrustedForwardedHeaders(proxyReq.Out, proxyReq.In, resolution.Listener)
			applyTrustedPublicAccessHeaders(proxyReq.Out, proxyReq.In)
			if resolution.Target.UpstreamBasicAuth.Enabled {
				proxyReq.Out.SetBasicAuth(resolution.Target.UpstreamBasicAuth.Username, resolution.Target.UpstreamBasicAuth.Password)
			}
			if shaper != nil && agent == nil {
				proxyReq.Out.Body = shaper.wrapUploadBody(r.Context(), proxyReq.Out.Body)
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			finalAgent := agent
			if retryResult != nil {
				retryResult.applyToResolution(resolution)
				if retryResult.FinalAgent != nil {
					finalAgent = retryResult.FinalAgent
					selectedAgentID = sql.NullInt64{Int64: finalAgent.AgentID, Valid: true}
				}
			}
			statusCode = resp.StatusCode
			// A completed upstream HTTP response is not a tunnel transport error,
			// but a 5xx response is still an upstream failure that operators must be
			// able to distinguish from a locally generated gateway/capacity response.
			// Keep the existing bounded status-specific vocabulary used by retry
			// telemetry so the failure map and request samples expose the origin.
			errorKind = upstreamServerStatusErrorKind(resp.StatusCode)
			responseShaper := a.publicTrafficShaperForResponse(resolution.Snapshot, resolution.Listener.ID, r, resp.StatusCode, shaper)
			if responseShaper != nil && responseShaper.MatchError != nil {
				statusCode = http.StatusServiceUnavailable
				errorKind = publicPolicyMatchFailureErrorKind
				return fmt.Errorf("%w: %v", errPublicTrafficShaperPolicyMatch, responseShaper.MatchError)
			}
			if responseShaper != nil {
				applyTrafficShaperResolutionFields(resolution, *responseShaper)
			}
			if agent == nil && resp.Body != nil && resp.Body != http.NoBody && resp.StatusCode != http.StatusSwitchingProtocols {
				// Observe only origin reads, before cache capture and shaping. Body
				// copying completes synchronously before the deferred request event;
				// retain no pooled resolution in the callback. Upgrades keep their
				// original writable body and existing 5xx attribution takes priority.
				requestCtx := r.Context()
				resp.Body = &publicRetryObservedResponseBody{ReadCloser: resp.Body, onError: func(err error) {
					if errorKind == "" && !requestContextCanceled(requestCtx, err) {
						errorKind = publicRetryResponseBodyErrorKind(err)
					}
				}}
			}
			if cacheDecision != nil && cacheDecision.Rule.AddCacheStatusHeader {
				resp.Header.Set("X-p2pstream-Cache", "MISS")
			}
			if cacheDecision != nil && cacheDecision.Cacheable {
				// The cache body can finish after ReverseProxy returns from this
				// callback, so it retains an owned resolution snapshot rather than
				// the pooled request context's forwarding pointer.
				resp.Body = a.capturePublicCacheResponseBody(r.Context(), r, *resolution, cacheDecision, resp, trace)
			}
			if responseShaper != nil {
				if resp.StatusCode == http.StatusSwitchingProtocols {
					resp.Body = responseShaper.wrapUpgradeBody(r.Context(), resp.Body)
				} else {
					resp.Body = responseShaper.wrapDownloadBody(r.Context(), resp.Body)
				}
			}
			if trace != nil {
				attributes := map[string]string{"handler": handler}
				if finalAgent != nil {
					attributes["agent"] = finalAgent.PublicID
				}
				trace.emit(
					p2pstreamv1.TrafficTraceStage_TRAFFIC_TRACE_STAGE_UPSTREAM_RESPONDED,
					resolution,
					finalAgent,
					resp.StatusCode,
					errorKind,
					resp.Header,
					attributes,
				)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, errPublicTrafficShaperPolicyMatch) {
				statusCode = http.StatusServiceUnavailable
				errorKind = publicPolicyMatchFailureErrorKind
				http.Error(w, strings.TrimSuffix(publicPolicyMatchFailureBody, "\n"), statusCode)
				return
			}
			if bodyStatus, bodyKind, bodyMessage, bodyErr := publicRequestBodyErrorForRequest(r, err); bodyErr {
				statusCode = bodyStatus
				errorKind = bodyKind
				http.Error(w, bodyMessage, bodyStatus)
				return
			}
			if agent != nil && requestContextCanceled(r.Context(), err) {
				log.Debug().Err(safeProxyError(err)).Str("req_id", id.String()).Msg("Agent target proxy cancelled by client")
				statusCode = http.StatusGatewayTimeout
				errorKind = "client_cancelled"
				return
			}
			if agent == nil {
				if errors.Is(err, errDirectUpstreamResourcePressure) {
					statusCode = http.StatusServiceUnavailable
					errorKind = "direct_resource_pressure"
					w.Header().Set("Retry-After", "1")
					http.Error(w, "Service Unavailable", statusCode)
					return
				}
				log.Error().Err(safeProxyError(err)).Str("target", resolution.Target.Name).Msg("Direct target proxy failed")
				if r.Context().Err() == nil && !errors.Is(err, context.Canceled) {
					a.markPublicRouteTargetPassiveFailure(resolution.Target.ID, err)
				}
				if isTimeoutError(err) {
					statusCode = http.StatusGatewayTimeout
					errorKind = "upstream_response_header_timeout"
					http.Error(w, "Gateway Timeout", http.StatusGatewayTimeout)
					return
				}
				statusCode = http.StatusBadGateway
				errorKind = "direct_proxy_failed"
				if errors.Is(err, errDestinationPolicyDenied) {
					errorKind = destinationPolicyErrorKind
				}
				http.Error(w, "Bad Gateway", http.StatusBadGateway)
				return
			}
			finalAgent := agent
			if retryResult != nil && retryResult.FinalAgent != nil {
				finalAgent = retryResult.FinalAgent
				selectedAgentID = sql.NullInt64{Int64: finalAgent.AgentID, Valid: true}
			}
			logger := log.Error().Err(safeProxyError(err)).Str("req_id", id.String())
			if finalAgent != nil {
				logger = logger.Str("agent", finalAgent.PublicID)
			}
			logger.Msg("Agent target proxy failed")
			var message string
			statusCode, errorKind, message = agentProxyHTTPFailure(err)
			if retryResult != nil && retryResult.TerminalErrorKind != "" {
				errorKind = retryResult.TerminalErrorKind
			}
			if statusCode == http.StatusServiceUnavailable && agentProxyCapacityErrorKind(errorKind) {
				w.Header().Set("Retry-After", "1")
			}
			http.Error(w, message, statusCode)
		},
		Transport:  transport,
		BufferPool: a.reverseProxyBufferPool(),
	}
	proxy.ServeHTTP(w, r)
}

func upstreamServerStatusErrorKind(statusCode int) string {
	if statusCode < http.StatusInternalServerError || statusCode > 599 {
		return ""
	}
	return fmt.Sprintf("upstream_status_%d", statusCode)
}

func agentProxyCapacityErrorKind(errorKind string) bool {
	switch errorKind {
	case "agent_capacity", "agent_resource_pressure", "agent_server_capacity", "agent_server_health_capacity", "agent_server_pooled_capacity", "agent_update_cordoned":
		return true
	default:
		return false
	}
}

type agentDialError struct {
	Kind  string
	Err   string
	cause error
}

type agentStreamOpenResult struct {
	conn net.Conn
	err  error
}

func (e agentDialError) Error() string {
	if e.Err == "" {
		return e.Kind
	}
	return e.Kind + ": " + e.Err
}

func (e agentDialError) Unwrap() error {
	return e.cause
}

func (a *App) agentTargetTransport(agent *AgentConn, target publicRouteTargetConfig) http.RoundTripper {
	if a.AgentTransports == nil {
		return newAgentTransportPool().publicRouteTargetTransport(a, agent, target)
	}
	return a.AgentTransports.publicRouteTargetTransport(a, agent, target)
}

func (a *App) agentTargetOneShotTransport(agent *AgentConn, target publicRouteTargetConfig) http.RoundTripper {
	if a.AgentTransports == nil {
		return newAgentTransportPool().publicRouteTargetOneShotTransport(a, agent, target)
	}
	return a.AgentTransports.publicRouteTargetOneShotTransport(a, agent, target)
}

func (a *App) agentTargetHealthTransport(agent *AgentConn, target publicRouteTargetConfig) http.RoundTripper {
	if a.AgentTransports == nil {
		return newAgentTransportPool().publicRouteTargetHealthTransport(a, agent, target)
	}
	return a.AgentTransports.publicRouteTargetHealthTransport(a, agent, target)
}

func (a *App) reclaimIdleAgentTransport() bool {
	if a == nil || a.AgentTransports == nil {
		return false
	}
	return a.AgentTransports.reclaimOldestIdle(nil, true)
}

func (a *App) reclaimIdleAgentTransportFor(agent *AgentConn, allowOtherAgents bool) bool {
	if a == nil || a.AgentTransports == nil {
		return false
	}
	return a.AgentTransports.reclaimOldestIdle(agent, allowOtherAgents)
}

func startAgentStreamOpen(
	ctx context.Context,
	agent *AgentConn,
	open func() (net.Conn, error),
) <-chan agentStreamOpenResult {
	if ctx == nil {
		ctx = context.Background()
	}
	release, admitted := agent.acquireStreamOpenAdmission(ctx)
	if !admitted {
		return nil
	}
	// Keep this channel unbuffered so ownership cannot be transferred after the
	// caller has stopped receiving. A buffered result channel can accept a
	// delayed successful Open even when ctx is already done, leaking that stream.
	results := make(chan agentStreamOpenResult)
	go func() {
		// Cancellation only abandons this caller. The permit remains held until
		// Yamux Open itself returns so blocked opens cannot accumulate unbounded
		// goroutines behind the session's finite AcceptBacklog.
		defer release()
		conn, err := open()
		release()
		result := agentStreamOpenResult{conn: conn, err: err}
		select {
		case results <- result:
		case <-ctx.Done():
			if conn != nil {
				_ = conn.Close()
			}
		case <-agent.Done:
			if conn != nil {
				_ = conn.Close()
			}
		}
	}()
	return results
}

func (a *App) directTargetTransport(target publicRouteTargetConfig) http.RoundTripper {
	if a.DirectTransports == nil {
		maxConns := defaultPublicMaxConnectionsPerTarget
		if a.Config != nil && a.Config.PublicMaxConnectionsPerTarget > 0 {
			maxConns = a.Config.PublicMaxConnectionsPerTarget
		}
		return newDirectTransportPool(maxConns).publicRouteTargetTransport(target)
	}
	return a.DirectTransports.publicRouteTargetTransport(target)
}

func (a *App) dialViaAgent(ctx context.Context, agent *AgentConn, network string, address string, requestID string) (net.Conn, error) {
	return a.dialViaAgentWithCapacity(ctx, agent, network, address, requestID, agentStreamCapacityPublicOneShot, "agent-raw")
}

func (a *App) dialViaAgentWithCapacity(
	ctx context.Context,
	agent *AgentConn,
	network string,
	address string,
	requestID string,
	class agentStreamCapacityClass,
	queueKey string,
	preferredLane ...int,
) (net.Conn, error) {
	if agent != nil && a.isAgentUpdateCordoned(agent.AgentID) {
		return nil, errAgentUpdateCordoned
	}
	lane := 0
	if agent != nil && agent.AggregateFlowControl {
		if class == agentStreamCapacityTrustedHealth {
			if len(preferredLane) > 0 && preferredLane[0] != 0 {
				return nil, errAgentDisconnected
			}
			lane = 0
		} else {
			if len(preferredLane) > 0 {
				lane = preferredLane[0]
				if lane == 0 {
					return nil, errAgentDisconnected
				}
			} else {
				lane = agent.transportLane()
			}
		}
	} else if len(preferredLane) > 0 {
		lane = preferredLane[0]
	} else if agent != nil {
		lane = agent.transportLane()
	}
	if agent == nil || lane < 0 {
		return nil, errAgentDisconnected
	}
	session := agent.tunnelSession(lane)
	if session == nil {
		return nil, errAgentDisconnected
	}
	var releaseControl func()
	controlOwned := false
	if agent.AggregateFlowControl && class == agentStreamCapacityTrustedHealth {
		controlCtx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		var ok bool
		releaseControl, ok = agent.acquireControlStream(controlCtx)
		controlErr := controlCtx.Err()
		cancel()
		if !ok {
			// Match trusted-health stream-capacity semantics: monitor cancellation
			// remains cancellation, while deadline expiry remains health capacity.
			if ctx != nil && errors.Is(ctx.Err(), context.Canceled) {
				return nil, ctx.Err()
			}
			select {
			case <-agent.Done:
				return nil, errAgentDisconnected
			default:
			}
			if controlErr == nil {
				controlErr = errors.New("agent control stream capacity reached")
			} else {
				controlErr = fmt.Errorf("agent control stream capacity reached: %w", controlErr)
			}
			return nil, agentStreamCapacityDialError(ctx, class, controlErr)
		}
		controlOwned = true
		defer func() {
			if controlOwned {
				releaseControl()
			}
		}()
	}
	if a.agentStreamCapacity == nil {
		return nil, agentDialError{Kind: "server_capacity", Err: "server stream capacity manager unavailable"}
	}
	if queueKey == "" {
		queueKey = "agent-stream"
	}
	queueKey = agentStreamCapacityQueueKey(class, queueKey)
	sessionKey := agentStreamCapacitySessionKey(agent, session)
	timing := agentTimingFromContext(ctx)
	phaseStart := time.Now()
	if timing != nil {
		timing.lane.Store(int64(lane))
	}
	var lease *agentStreamCapacityLease
	var err error
	if class == agentStreamCapacityPublicPooled {
		lease, err = a.agentStreamCapacity.tryAcquire(class, queueKey, sessionKey)
		// Opening concurrency bounds Yamux's SYN backlog, not the number of
		// requests this agent can serve. Join the fair queue for a transient
		// opening burst instead of returning an avoidable 503.
		if errors.Is(err, errAgentStreamCapacitySessionBudget) {
			// Stay inside net/http's reusable-connection wait: a busy origin
			// can satisfy this request as soon as an existing connection is
			// returned. Moving it to a one-shot transport would strand it
			// behind those same idle connections until their 30s expiry.
			a.reclaimIdleAgentTransportFor(agent, false)
		}
		if errors.Is(err, errAgentStreamCapacitySessionOpeningLimit) || errors.Is(err, errAgentStreamCapacityWaitTurn) || errors.Is(err, errAgentStreamCapacitySessionBudget) {
			waitCtx, cancel := context.WithTimeout(ctx, defaultAgentStreamCapacityWaitTimeout)
			lease, err = a.agentStreamCapacity.acquire(waitCtx, class, queueKey, sessionKey)
			cancel()
		}
	} else {
		waitTimeout := defaultAgentStreamCapacityWaitTimeout
		if class == agentStreamCapacityTrustedHealth {
			// Skip a saturated probe promptly; it must not falsely mark a
			// healthy origin down by consuming the probe's network timeout.
			waitTimeout = 250 * time.Millisecond
		}
		waitCtx, cancel := context.WithTimeout(ctx, waitTimeout)
		lease, err = a.agentStreamCapacity.acquire(waitCtx, class, queueKey, sessionKey)
		cancel()
	}
	if timing != nil {
		timing.admission.Add(time.Since(phaseStart).Nanoseconds())
	}
	if err != nil {
		return nil, agentStreamCapacityDialError(ctx, class, err)
	}
	phaseStart = time.Now()
	if a.isAgentUpdateCordoned(agent.AgentID) {
		lease.release()
		return nil, errAgentUpdateCordoned
	}
	maximumWindow := tunnel.DefaultMaxStreamWindowSizeBytes
	if a.Config != nil && a.Config.TunnelMaxStreamWindowBytes > 0 {
		maximumWindow = a.Config.TunnelMaxStreamWindowBytes
	}
	var releaseLegacySupplement func()
	if !agent.AggregateFlowControl {
		supplementBytes, supplementErr := tunnel.LegacyReceiveWindowSupplementBytes(maximumWindow)
		if supplementErr != nil {
			lease.release()
			return nil, agentDialError{Kind: "server_capacity", Err: "invalid legacy stream receive-window accounting"}
		}
		var ok bool
		releaseLegacySupplement, ok, _ = a.agentStreamCapacity.tryReserveLegacyStreamSupplement(supplementBytes)
		if !ok {
			lease.release()
			return nil, agentDialError{Kind: "server_capacity", Err: "server legacy stream receive-window capacity reached"}
		}
	}
	releaseStreamResources := func() {
		if releaseControl != nil {
			releaseControl()
		}
		if releaseLegacySupplement != nil {
			releaseLegacySupplement()
		}
	}

	// From this point the async opener or the capacity-managed connection owns
	// the control lease, including when the caller cancels before Open returns.
	controlOwned = false
	openCh := startCapacityManagedAgentStreamOpen(ctx, agent, func() (net.Conn, error) {
		openOwned := func(selected *yamux.Session) (net.Conn, *tunnel.LaneOwner, func(), error) {
			owner := agent.tunnelOwners.Find(selected)
			if owner != nil && !owner.BeginOpen() {
				return nil, owner, func() {}, yamux.ErrRemoteGoAway
			}
			conn, err := selected.OpenStream()
			unregister := func() {}
			if owner != nil {
				var registered bool
				unregister, registered = owner.FinishOpen(conn)
				if err == nil && !registered {
					err = yamux.ErrSessionShutdown
					conn = nil
				}
			}
			return conn, owner, unregister, err
		}
		conn, owner, unregister, err := openOwned(session)
		if errors.Is(err, yamux.ErrRemoteGoAway) || errors.Is(err, yamux.ErrSessionShutdown) {
			if next := agent.tunnelSession(lane); next != nil && next != session && ctx.Err() == nil {
				unregister()
				session = next
				conn, owner, unregister, err = openOwned(session)
			}
		}
		if err != nil {
			lease.release()
			releaseStreamResources()
			return nil, err
		}
		if !lease.markLive() {
			fenceFailedAgentStream(conn, agent, func() {
				unregister()
				lease.release()
				releaseStreamResources()
			})
			return nil, errors.New("agent tunnel stream capacity lease left opening state")
		}
		var aggregateGrowth *tunnel.AggregateReceiveWindowGrowth
		if owner != nil {
			aggregateGrowth = owner.Growth()
		} else {
			aggregateGrowth = agent.tunnelAggregateGrowth(lane, session)
		}
		releaseOwned := func() { unregister(); releaseStreamResources() }
		return newCapacityManagedAgentTunnelStreamConnWithRelease(conn, agent, lease, releaseOwned, aggregateGrowth, maximumWindow), nil
	})

	var conn net.Conn
	select {
	case result := <-openCh:
		if result.err != nil {
			if agent != nil {
				log.Debug().
					Err(result.err).
					Str("request_id", requestID).
					Str("agent", agent.PublicID).
					Str("address", redactAgentDialAddress(address)).
					Msg("Failed to open agent tunnel stream")
			}
			return nil, result.err
		}
		conn = result.conn
	case <-ctx.Done():
		if agent != nil {
			log.Debug().
				Err(ctx.Err()).
				Str("request_id", requestID).
				Str("agent", agent.PublicID).
				Str("address", redactAgentDialAddress(address)).
				Msg("Agent tunnel stream open cancelled")
		}
		return nil, ctx.Err()
	case <-agent.Done:
		_ = session.Close()
		log.Debug().
			Str("request_id", requestID).
			Str("agent", agent.PublicID).
			Str("address", redactAgentDialAddress(address)).
			Msg("Agent disconnected before tunnel stream opened")
		return nil, errAgentDisconnected
	}
	_ = conn.SetDeadline(agentOpenHandshakeDeadline(ctx, time.Now()))
	if timing != nil {
		timing.open.Add(time.Since(phaseStart).Nanoseconds())
	}
	phaseStart = time.Now()
	stopHandshakeWatch := watchAgentOpenHandshake(ctx, agent.Done, conn)
	defer stopHandshakeWatch()
	req := tunnel.NewOpenRequest(requestID, network, address)
	req.TraceTimings = timing != nil
	if err := tunnel.WriteOpenRequest(conn, req); err != nil {
		_ = conn.Close()
		return nil, agentOpenHandshakeError(ctx, err)
	}
	resp, err := tunnel.ReadOpenResponse(conn)
	if timing != nil {
		timing.handshake.Add(time.Since(phaseStart).Nanoseconds())
		if resp.DialDurationNanos > 0 {
			timing.agentDial.Add(resp.DialDurationNanos)
		}
		if resp.DNSDurationNanos > 0 {
			timing.agentDNS.Add(resp.DNSDurationNanos)
		}
	}
	if err != nil {
		_ = conn.Close()
		return nil, agentOpenHandshakeError(ctx, err)
	}
	if !resp.OK {
		_ = conn.Close()
		log.Debug().
			Str("request_id", requestID).
			Str("agent", agent.PublicID).
			Str("kind", resp.ErrorKind).
			Str("address", redactAgentDialAddress(address)).
			Msg("Agent dial failed")
		return nil, agentDialError{Kind: resp.ErrorKind, Err: resp.Error}
	}
	// The dial context belongs to setup, not to the returned connection. Join
	// its watcher before handing ownership to the caller: Transport may cancel
	// a completed dial while reclaiming idle connections. If cancellation won
	// during the handshake, never return the connection that watcher closed.
	stopHandshakeWatch()
	if err := ctx.Err(); err != nil {
		_ = conn.Close()
		return nil, agentOpenHandshakeError(ctx, err)
	}
	select {
	case <-agent.Done:
		_ = conn.Close()
		return nil, errAgentDisconnected
	default:
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

// watchAgentOpenHandshake owns conn only during setup. Its returned stop must
// be called by the dialing goroutine before transferring or releasing conn;
// it joins any cancellation close that has already started. Repeated sequential
// calls are safe, so the caller can also defer it for handshake error paths.
func watchAgentOpenHandshake(ctx context.Context, agentDone <-chan struct{}, conn net.Conn) func() {
	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-agentDone:
			_ = conn.Close()
		case <-done:
		}
	}()
	return func() {
		select {
		case <-done:
		default:
			close(done)
		}
		<-exited
	}
}

func agentStreamCapacitySessionKey(agent *AgentConn, session *yamux.Session) string {
	// All physical lanes share the authenticated generation's lifetime budget.
	return fmt.Sprintf("%p", agent)
}

func startCapacityManagedAgentStreamOpen(
	ctx context.Context,
	agent *AgentConn,
	open func() (net.Conn, error),
) <-chan agentStreamOpenResult {
	if ctx == nil {
		ctx = context.Background()
	}
	results := make(chan agentStreamOpenResult)
	go func() {
		conn, err := open()
		result := agentStreamOpenResult{conn: conn, err: err}
		select {
		case results <- result:
		case <-ctx.Done():
			if conn != nil {
				_ = conn.Close()
			}
		case <-agent.Done:
			if conn != nil {
				_ = conn.Close()
			}
		}
	}()
	return results
}

func agentStreamCapacityDialError(ctx context.Context, class agentStreamCapacityClass, err error) error {
	if err == nil {
		return nil
	}
	if class == agentStreamCapacityTrustedHealth {
		if ctx != nil && errors.Is(ctx.Err(), context.Canceled) && errors.Is(err, context.Canceled) {
			return ctx.Err()
		}
		return agentDialError{Kind: "server_health_capacity", Err: err.Error(), cause: err}
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if class == agentStreamCapacityPublicPooled {
		// Global/public/pooled constraints can leave the reusable lane. A
		// session lifetime constraint may do so only after reclaiming that same
		// session's idle connection. Opening and fairness constraints are queued
		// in dialViaAgentWithCapacity rather than treated as lack of capacity.
		if agentStreamCapacityAllowsPooledHandoff(err) {
			return agentDialError{Kind: "server_pooled_capacity", Err: err.Error(), cause: err}
		}
	}
	return agentDialError{Kind: "server_capacity", Err: err.Error(), cause: err}
}

func agentStreamCapacityAllowsPooledHandoff(err error) bool {
	return errors.Is(err, errAgentStreamCapacityClassDisabled) ||
		errors.Is(err, errAgentStreamCapacityTotalBudget) ||
		errors.Is(err, errAgentStreamCapacityPublicBudget) ||
		errors.Is(err, errAgentStreamCapacityPooledBudget) ||
		errors.Is(err, errAgentStreamCapacitySessionBudget) ||
		errors.Is(err, errAgentStreamCapacityResourcePressure)
}

func agentStreamCapacityRequiresIdleReclaim(err error) bool {
	return errors.Is(err, errAgentStreamCapacityTotalBudget) ||
		errors.Is(err, errAgentStreamCapacityPublicBudget) ||
		errors.Is(err, errAgentStreamCapacitySessionBudget) ||
		errors.Is(err, errAgentStreamCapacityResourcePressure)
}

func agentStreamCapacityAllowsCrossSessionReclaim(err error) bool {
	return !errors.Is(err, errAgentStreamCapacitySessionBudget)
}

func agentStreamCapacityQueueKey(class agentStreamCapacityClass, queueKey string) string {
	return class.String() + ":" + queueKey
}

func agentOpenHandshakeDeadline(ctx context.Context, now time.Time) time.Time {
	deadline := now.Add(agentOpenHandshakeTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		return ctxDeadline
	}
	return deadline
}

func agentOpenHandshakeError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx != nil && errors.Is(ctx.Err(), context.Canceled) {
		return err
	}
	if isTimeoutError(err) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return agentDialError{Kind: "dial_timeout", Err: err.Error()}
	}
	return err
}

func redactAgentDialAddress(address string) string {
	_, port, err := net.SplitHostPort(strings.TrimSpace(address))
	if err != nil {
		return "<invalid>"
	}
	if port == "" {
		return "<host>"
	}
	return net.JoinHostPort("<host>", port)
}

func (a *App) selectTargetAgent(target publicRouteTargetConfig) *AgentConn {
	snap := a.currentPublicSnapshot()
	if snap == nil {
		return nil
	}
	return a.selectTargetAgentFromSnapshot(snap, target)
}

func (a *App) selectTargetAgentFromSnapshot(snap *publicProxySnapshot, target publicRouteTargetConfig) *AgentConn {
	return a.selectTargetAgentExcludingFromSnapshot(snap, target, nil)
}

func (a *App) selectTargetAgentExcludingFromSnapshot(snap *publicProxySnapshot, target publicRouteTargetConfig, excluded map[int64]struct{}) *AgentConn {
	candidates := a.eligibleTargetAgentCandidatesFromSnapshot(snap, target)
	if len(excluded) > 0 {
		filtered := candidates[:0]
		for _, candidate := range candidates {
			if _, skip := excluded[candidate.AgentID]; !skip {
				filtered = append(filtered, candidate)
			}
		}
		candidates = filtered
	}
	if len(candidates) == 0 {
		return nil
	}
	if a.LoadBalancers == nil {
		return candidates[0].Conn
	}
	return a.LoadBalancers.selectTargetAgent(target, candidates)
}

func (a *App) eligibleTargetAgentCandidates(target publicRouteTargetConfig) []backendAgentCandidate {
	snap := a.currentPublicSnapshot()
	if snap == nil {
		return nil
	}
	return a.eligibleTargetAgentCandidatesFromSnapshot(snap, target)
}

func (a *App) eligibleTargetAgentCandidatesFromSnapshot(snap *publicProxySnapshot, target publicRouteTargetConfig) []backendAgentCandidate {
	if a == nil || a.AgentHub == nil || snap == nil {
		return nil
	}
	candidates := make([]backendAgentCandidate, 0, len(snap.Agents))
	pressuredCandidates := make([]backendAgentCandidate, 0, len(snap.Agents))
	now := time.Now()
	for agentID, agentConfig := range snap.Agents {
		if !agentConfig.Enabled || !agentSelectorMatchesLabels(target.AgentSelector, agentConfig.Labels) {
			continue
		}
		if a.isAgentUpdateCordoned(agentID) {
			continue
		}
		conn := a.AgentHub.connectedByID(agentID)
		if conn == nil {
			continue
		}
		if a.TargetHealth != nil && !a.TargetHealth.agentAvailable(target.ID, agentID) {
			continue
		}
		candidate := backendAgentCandidate{
			Conn:     conn,
			AgentID:  agentID,
			Position: agentID,
			Weight:   100,
		}
		if a.agentHasRoutingResourcePressure(agentID, now) {
			pressuredCandidates = append(pressuredCandidates, candidate)
			continue
		}
		candidates = append(candidates, candidate)
	}
	// Prefer every non-pressured candidate, but retain pressured agents as a
	// last-resort selection. Returning none here would erase the real capacity
	// condition into a generic no-route error. The actual Open response remains
	// authoritative and produces agent_resource_pressure plus Retry-After.
	if len(candidates) == 0 {
		return pressuredCandidates
	}
	return candidates
}

const agentResourcePressureRoutingCooldown = time.Second

func (a *App) markAgentRoutingResourcePressure(agentID int64, now time.Time) {
	if a == nil || agentID <= 0 {
		return
	}
	a.agentResourcePressureUntil.Store(agentID, now.Add(agentResourcePressureRoutingCooldown).UnixNano())
}

func (a *App) agentHasRoutingResourcePressure(agentID int64, now time.Time) bool {
	if a == nil || agentID <= 0 {
		return false
	}
	if a.agentHasFreshCriticalMemoryPressure(agentID, now) {
		return true
	}
	return routingResourcePressureActive(&a.agentResourcePressureUntil, agentID, now, nil)
}

func routingResourcePressureActive(pressure *sync.Map, agentID int64, now time.Time, beforeExpiryDelete func()) bool {
	if pressure == nil {
		return false
	}
	for {
		value, ok := pressure.Load(agentID)
		if !ok {
			return false
		}
		until, valid := value.(int64)
		if valid && now.UnixNano() < until {
			return true
		}
		if beforeExpiryDelete != nil {
			beforeExpiryDelete()
			beforeExpiryDelete = nil
		}
		if pressure.CompareAndDelete(agentID, value) {
			return false
		}
		// A concurrent pressure response replaced the observed expiry. Re-read
		// instead of deleting or ignoring that newer cooldown generation.
	}
}

func (a *App) selectUnpressuredTargetAgentExcludingFromSnapshot(snap *publicProxySnapshot, target publicRouteTargetConfig, excluded map[int64]struct{}) *AgentConn {
	candidates := a.eligibleTargetAgentCandidatesFromSnapshot(snap, target)
	now := time.Now()
	filtered := candidates[:0]
	for _, candidate := range candidates {
		if _, skip := excluded[candidate.AgentID]; skip || a.agentHasRoutingResourcePressure(candidate.AgentID, now) {
			continue
		}
		filtered = append(filtered, candidate)
	}
	if len(filtered) == 0 {
		return nil
	}
	if a.LoadBalancers == nil {
		return filtered[0].Conn
	}
	return a.LoadBalancers.selectTargetAgent(target, filtered)
}

func agentSelectorMatchesLabels(selector publicAgentSelectorConfig, labels map[string]string) bool {
	if len(selector.MatchLabels) == 0 {
		return false
	}
	for key, want := range selector.MatchLabels {
		if labels == nil {
			return false
		}
		if got, ok := labels[key]; !ok || got != want {
			return false
		}
	}
	return true
}

func requestContextCanceled(ctx context.Context, err error) bool {
	if ctx == nil {
		return false
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return true
	}
	return errors.Is(err, context.Canceled) && errors.Is(ctx.Err(), context.Canceled)
}

func shouldMarkAgentPassiveFailure(requestCtx context.Context, err error) bool {
	if err == nil {
		return false
	}
	var dialErr agentDialError
	if errors.As(err, &dialErr) && (dialErr.Kind == "agent_capacity" || dialErr.Kind == "agent_resource_pressure" || agentDialErrorIsLocalCapacity(dialErr) || dialErr.Kind == "dial_forbidden") {
		return false
	}
	return !requestContextCanceled(requestCtx, err)
}

func agentDialErrorIsLocalCapacity(err agentDialError) bool {
	switch err.Kind {
	case "server_capacity", "server_pooled_capacity", "server_health_capacity":
		return true
	default:
		return false
	}
}

func agentDialErrorIsAdmissionPressure(err agentDialError) bool {
	switch err.Kind {
	case "agent_capacity", "agent_resource_pressure":
		return true
	default:
		return agentDialErrorIsLocalCapacity(err)
	}
}

func (a *App) selectRouteTarget(snap *publicProxySnapshot, route publicRouteConfig) (publicRouteTargetConfig, *AgentConn, bool) {
	if snap == nil {
		return publicRouteTargetConfig{}, nil, false
	}
	var inlineCandidates [1]routeTargetCandidate
	candidates := inlineCandidates[:0]
	if len(route.Targets) > len(inlineCandidates) {
		candidates = make([]routeTargetCandidate, 0, len(route.Targets))
	}
	lowestPriorityGroupSet := false
	lowestPriorityGroup := int64(0)
	for _, target := range route.Targets {
		if !a.targetEligibleForRoute(snap, target) {
			continue
		}
		if !lowestPriorityGroupSet || target.PriorityGroup < lowestPriorityGroup {
			lowestPriorityGroup = target.PriorityGroup
			lowestPriorityGroupSet = true
		}
	}
	if !lowestPriorityGroupSet {
		return publicRouteTargetConfig{}, nil, false
	}
	for _, target := range route.Targets {
		if target.PriorityGroup != lowestPriorityGroup || !a.targetEligibleForRoute(snap, target) {
			continue
		}
		// Active request counts are local to this proxy process; least-active balancing is per-process.
		candidates = append(candidates, routeTargetCandidate{
			Target:         target,
			TargetID:       target.ID,
			Position:       target.Position,
			Weight:         target.Weight,
			ActiveRequests: a.TargetHealth.activeRequests(target.ID),
		})
	}
	if len(candidates) == 0 {
		return publicRouteTargetConfig{}, nil, false
	}
	selected := candidates[0]
	if a.LoadBalancers != nil {
		var ok bool
		selected, ok = a.LoadBalancers.selectRouteTarget(route, candidates)
		if !ok {
			return publicRouteTargetConfig{}, nil, false
		}
	}
	if selected.Target.Transport != publicRouteTargetTransportAgent {
		return selected.Target, nil, true
	}
	agent := a.selectTargetAgentFromSnapshot(snap, selected.Target)
	if agent == nil {
		return publicRouteTargetConfig{}, nil, false
	}
	return selected.Target, agent, true
}

func (a *App) targetEligibleForRoute(snap *publicProxySnapshot, target publicRouteTargetConfig) bool {
	if !target.Enabled {
		return false
	}
	if target.TargetType == publicRouteTargetTypeStatic {
		return true
	}
	if target.TargetType != publicRouteTargetTypeProxy || target.ParsedURL == nil {
		return false
	}
	if a.TargetHealth != nil && !a.TargetHealth.available(publicRouteTargetHealthConfigFromRouteTarget(target, snap.Agents)) {
		return false
	}
	if target.Transport == publicRouteTargetTransportAgent {
		return a.targetHasEligibleAgent(snap, target)
	}
	return true
}

func (a *App) targetHasEligibleAgent(snap *publicProxySnapshot, target publicRouteTargetConfig) bool {
	if a == nil || a.AgentHub == nil || snap == nil {
		return false
	}
	for agentID, agentConfig := range snap.Agents {
		if !agentConfig.Enabled || !agentSelectorMatchesLabels(target.AgentSelector, agentConfig.Labels) {
			continue
		}
		if a.isAgentUpdateCordoned(agentID) {
			continue
		}
		if a.AgentHub.connectedByID(agentID) != nil {
			if a.TargetHealth == nil || a.TargetHealth.agentAvailable(target.ID, agentID) {
				return true
			}
		}
	}
	return false
}

func (a *App) beginPublicRouteTargetRequest(targetID int64) func() {
	if a.TargetHealth == nil {
		return func() {}
	}
	return a.TargetHealth.beginRequest(targetID)
}

func (a *App) markPublicRouteTargetPassiveFailure(targetID int64, err error) {
	if a.TargetHealth == nil {
		return
	}
	a.TargetHealth.markPassiveFailure(targetID, err)
}

func (a *App) markPublicRouteTargetAgentPassiveFailure(targetID int64, agentID int64, err error) {
	if a.TargetHealth == nil {
		return
	}
	a.TargetHealth.markAgentPassiveFailure(targetID, agentID, err)
}

func applyUpstreamRequestConfig(req *http.Request, backend publicRouteTargetHealthConfig) {
	if backend.ParsedOrigin != nil {
		req.URL.Scheme = backend.ParsedOrigin.Scheme
		req.URL.Host = backend.ParsedOrigin.Host
		req.Host = backend.ParsedOrigin.Host
	}
	req.RequestURI = ""
	for _, header := range backend.UpstreamRequestHeaders {
		req.Header.Set(header.Name, header.Value)
	}
	if backend.UpstreamBasicAuth.Enabled {
		req.SetBasicAuth(backend.UpstreamBasicAuth.Username, backend.UpstreamBasicAuth.Password)
	}
}

func applyUpstreamTargetRequestConfig(req *http.Request, target publicRouteTargetConfig) {
	if target.ParsedURL != nil {
		req.URL.Scheme = target.ParsedURL.Scheme
		req.URL.Host = target.ParsedURL.Host
		req.Host = target.ParsedURL.Host
	}
	req.RequestURI = ""
	for _, header := range target.UpstreamRequestHeaders {
		req.Header.Set(header.Name, header.Value)
	}
	if target.UpstreamBasicAuth.Enabled {
		req.SetBasicAuth(target.UpstreamBasicAuth.Username, target.UpstreamBasicAuth.Password)
	}
}

// These fixed keys are already canonical, so deleting them need not repeat
// Header.Del's canonicalization. Configured names still use Header.Del below.
var publicForwardedIdentityHeaderNames = [...]string{
	"Cf-Connecting-Ip",
	"Cf-Connecting-Ipv6",
	"Cloudfront-Viewer-Address",
	"Fastly-Client-Ip",
	"Fly-Client-Ip",
	"Forwarded",
	"True-Client-Ip",
	"X-Appengine-User-Ip",
	"X-Azure-Clientip",
	"X-Client-Ip",
	"X-Cluster-Client-Ip",
	"X-Envoy-External-Address",
	"X-Forwarded-Client-Ip",
	"X-Forwarded-For",
	"X-Forwarded-Host",
	"X-Forwarded-Proto",
	"X-Forwarded-Port",
	"X-Original-Forwarded-For",
	"X-Real-Ip",
}

func applyTrustedForwardedHeaders(outReq *http.Request, inReq *http.Request, listener publicListenerConfig) {
	if outReq == nil {
		return
	}
	if outReq.Header == nil {
		outReq.Header = make(http.Header)
	}
	for _, name := range publicForwardedIdentityHeaderNames {
		delete(outReq.Header, name)
	}
	if inReq == nil {
		return
	}
	for _, name := range ClientIdentityHeaderNames(inReq.Context()) {
		outReq.Header.Del(name)
	}
	clientIP := ""
	if _, attached := ClientIdentityFromContext(inReq.Context()); attached {
		if addr, ok := ClientIdentityResolved(inReq.Context()); ok {
			clientIP = addr.String()
		}
	} else {
		clientIP = remoteAddrIP(inReq.RemoteAddr)
	}
	if clientIP != "" {
		outReq.Header.Set("X-Forwarded-For", clientIP)
		outReq.Header.Set("X-Real-IP", clientIP)
	}
	if host := normalizeRequestHost(inReq.Host); host != "" {
		outReq.Header.Set("X-Forwarded-Host", host)
	}
	proto := forwardedProtoForPublicListener(listener)
	outReq.Header.Set("X-Forwarded-Proto", proto)
	outReq.Header.Set("X-Forwarded-Port", forwardedPortForPublicListener(listener, proto))
}

func remoteAddrIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		return host
	}
	return strings.TrimSpace(remoteAddr)
}

func forwardedProtoForPublicListener(listener publicListenerConfig) string {
	if listener.Protocol == publicListenerProtocolHTTPS {
		return "https"
	}
	return "http"
}

func forwardedPortForProto(proto string) string {
	if proto == "https" {
		return "443"
	}
	return "80"
}

func forwardedPortForPublicListener(listener publicListenerConfig, proto string) string {
	if listener.Port > 0 {
		return strconv.FormatInt(listener.Port, 10)
	}
	return forwardedPortForProto(proto)
}

func (a *App) resolvePublicRoute(listenerID int64, r *http.Request) (publicRouteResolution, error) {
	match, err := a.matchPublicRoute(listenerID, r)
	if err != nil {
		return publicRouteResolution{}, err
	}
	return a.resolvePublicRouteFromMatch(match)
}

func (a *App) matchPublicRoute(listenerID int64, r *http.Request) (publicRouteMatch, error) {
	return a.matchPublicRouteInSnapshot(a.currentPublicSnapshot(), listenerID, r)
}

func (a *App) matchPublicRouteInSnapshot(snap *publicProxySnapshot, listenerID int64, r *http.Request) (publicRouteMatch, error) {
	if snap == nil {
		return publicRouteMatch{}, errors.New("public proxy config is not loaded")
	}

	listener, ok := snap.Listeners[listenerID]
	if !ok {
		return publicRouteMatch{}, errors.New("listener not found")
	}

	// A configured site claims its host completely: once recognized, requests
	// can only select that site's routes and never fall through to legacy rules.
	if len(snap.SiteHostsByListener[listenerID]) > 0 || len(snap.SiteBindingsByListener[listenerID]) > 0 || snap.DefaultSiteByListener[listenerID].SiteID != 0 {
		host := ""
		if parsed, ok := r.Context().Value(publicSiteAuthorityContextKey{}).(publicSiteAuthorityContext); ok && parsed.Parsed {
			host = parsed.Hostname
		} else {
			var err error
			host, err = parsePublicSiteRequestAuthority(r.Host)
			if err != nil {
				return publicRouteMatch{}, fmt.Errorf("%w: %v", errMalformedPublicAuthority, err)
			}
		}
		hostBinding, listenerBinding, hostManaged := matchPublicSiteForListener(snap, listenerID, host)
		if hostManaged {
			site, exists := snap.Sites[listenerBinding.SiteID]
			if !exists || !site.Enabled {
				return publicRouteMatch{}, errNoPublicRouteAvailable
			}
			if listenerBinding.Behavior == publicSiteListenerBehaviorRedirectHTTPS {
				target, exists := snap.Listeners[listenerBinding.RedirectListenerID]
				if !exists {
					return publicRouteMatch{}, errNoPublicRouteAvailable
				}
				return publicRouteMatch{Snapshot: snap, Listener: listener, Route: publicSiteListenerRedirectRoute(listener, target, site, listenerBinding, hostBinding, host)}, nil
			}
			if hostBinding.Behavior == publicSiteHostBehaviorRedirect && !hostBinding.Primary {
				return publicRouteMatch{Snapshot: snap, Listener: listener, Route: publicSiteRedirectRoute(listener, site)}, nil
			}
			var matchedRoute publicRouteConfig
			var defaultRoute publicRouteConfig
			routes := snap.RoutesBySite[site.ID]
			if routes == nil {
				routes = snap.RoutesByListener[listenerID]
			}
			for _, route := range routes {
				if !route.Enabled || route.SiteID != site.ID {
					continue
				}
				if route.IsDefault {
					if defaultRoute.ID == 0 {
						defaultRoute = route
					}
					continue
				}
				if route.PathPrefix != "" && !pathPrefixMatches(r.URL.Path, route.PathPrefix) {
					continue
				}
				matchedRoute = route
				break
			}
			isDefault := false
			if matchedRoute.ID == 0 {
				if defaultRoute.ID == 0 {
					return publicRouteMatch{}, errNoPublicRouteAvailable
				}
				matchedRoute, isDefault = defaultRoute, true
			}
			return publicRouteMatch{Snapshot: snap, Listener: listener, Route: matchedRoute, DefaultRoute: isDefault}, nil
		}
	}

	host := normalizeRequestHost(r.Host)

	var matchedRoute publicRouteConfig
	var defaultRoute publicRouteConfig
	for _, route := range snap.RoutesByListener[listenerID] {
		if !route.Enabled || route.SiteID != 0 {
			continue
		}
		if route.IsDefault {
			if defaultRoute.ID == 0 {
				defaultRoute = route
			}
			continue
		}
		if route.HostPattern != "" && !hostMatchesPattern(host, route.HostPattern) {
			continue
		}
		if route.PathPrefix != "" && !pathPrefixMatches(r.URL.Path, route.PathPrefix) {
			continue
		}
		matchedRoute = route
		break
	}
	isDefaultRoute := false
	if matchedRoute.ID == 0 {
		if defaultRoute.ID == 0 {
			return publicRouteMatch{}, errNoPublicRouteAvailable
		}
		matchedRoute = defaultRoute
		isDefaultRoute = true
	}

	return publicRouteMatch{
		Snapshot:     snap,
		Listener:     listener,
		Route:        matchedRoute,
		DefaultRoute: isDefaultRoute,
	}, nil
}

func parsePublicSiteRequestAuthority(authority string) (string, error) {
	if authority == "" || authority != strings.TrimSpace(authority) || strings.ContainsAny(authority, "*/\\@,\t\r\n") {
		return "", errors.New("host header is empty or contains forbidden characters")
	}
	host := authority
	if strings.HasPrefix(authority, "[") {
		end := strings.IndexByte(authority, ']')
		if end < 0 {
			return "", errors.New("IPv6 address is missing closing bracket")
		}
		host = authority[1:end]
		rest := authority[end+1:]
		if rest != "" {
			if !strings.HasPrefix(rest, ":") || !validPublicAuthorityPort(rest[1:]) {
				return "", errors.New("invalid port")
			}
		}
		address, addressErr := netip.ParseAddr(host)
		if addressErr != nil || !address.Is6() || address.Zone() != "" {
			return "", errors.New("brackets require an IPv6 address")
		}
	} else {
		switch strings.Count(authority, ":") {
		case 0:
		case 1:
			var port string
			host, port, _ = strings.Cut(authority, ":")
			if !validPublicAuthorityPort(port) {
				return "", errors.New("invalid port")
			}
		default:
			return "", errors.New("IPv6 addresses must be bracketed")
		}
	}
	return normalizePublicSiteRequestHostname(host)
}

func validPublicAuthorityPort(value string) bool {
	port, err := strconv.ParseUint(value, 10, 16)
	return err == nil && port > 0
}

func normalizePublicSiteRequestHostname(host string) (string, error) {
	if host == "" || host != strings.TrimSpace(host) || strings.Contains(host, "*") {
		return "", errors.New("invalid hostname")
	}
	host = strings.ToLower(host)
	if address, err := netip.ParseAddr(host); err == nil {
		if address.Zone() != "" {
			return "", errors.New("IP zone identifiers are not allowed")
		}
		return address.String(), nil
	}
	return normalizePublicSiteRequestDNSName(host)
}

func matchPublicSiteHost(bindings []publicSiteHostConfig, host string) (publicSiteHostConfig, bool) {
	for _, binding := range bindings {
		if binding.HostnamePattern == host {
			return binding, true
		}
	}
	for _, binding := range bindings {
		if strictPublicSiteHostMatches(host, binding.HostnamePattern) {
			return binding, true
		}
	}
	return publicSiteHostConfig{}, false
}

func matchPublicSiteForListener(snap *publicProxySnapshot, listenerID int64, host string) (publicSiteHostConfig, publicSiteListenerBindingConfig, bool) {
	hostBinding, matched := matchPublicSiteHost(snap.SiteHostsByListener[listenerID], host)
	if matched {
		for _, listenerBinding := range snap.SiteBindingsByListener[listenerID] {
			if listenerBinding.SiteID == hostBinding.SiteID {
				return hostBinding, listenerBinding, true
			}
		}
		// Compatibility for focused snapshots created before listener bindings.
		return hostBinding, publicSiteListenerBindingConfig{SiteID: hostBinding.SiteID, ListenerID: listenerID, Behavior: publicSiteListenerBehaviorServe}, true
	}
	if defaultBinding := snap.DefaultSiteByListener[listenerID]; defaultBinding.SiteID != 0 {
		return publicSiteHostConfig{SiteID: defaultBinding.SiteID, Behavior: publicSiteHostBehaviorServe}, defaultBinding, true
	}
	return publicSiteHostConfig{}, publicSiteListenerBindingConfig{}, false
}

func publicSiteRedirectRoute(listener publicListenerConfig, site publicSiteConfig) publicRouteConfig {
	host := site.CanonicalHostname
	if host == "" {
		host = site.PrimaryHostname
	}
	if ip := net.ParseIP(host); ip != nil && strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	defaultPort := (listener.Protocol == publicListenerProtocolHTTPS && listener.Port == 443) || (listener.Protocol != publicListenerProtocolHTTPS && listener.Port == 80)
	if !defaultPort && listener.Port > 0 {
		host = net.JoinHostPort(strings.Trim(host, "[]"), strconv.FormatInt(listener.Port, 10))
	}
	scheme := "http"
	if listener.Protocol == publicListenerProtocolHTTPS {
		scheme = "https"
	}
	return publicRouteConfig{Action: publicRouteActionRedirect, RedirectTargetMode: publicRouteRedirectTargetModeExternalOriginKeepPath, RedirectTarget: (&url.URL{Scheme: scheme, Host: host}).String(), RedirectStatusCode: http.StatusPermanentRedirect, RedirectPreserveQuery: true, PathSecurityMode: publicRoutePathSecurityModeAllowEncodedSeparators, Enabled: true, SiteID: site.ID, ListenerID: listener.ID}
}

func publicSiteListenerRedirectRoute(source, target publicListenerConfig, site publicSiteConfig, binding publicSiteListenerBindingConfig, hostBinding publicSiteHostConfig, requestHost string) publicRouteConfig {
	host := binding.RedirectHostname
	if host == "" && hostBinding.Behavior == publicSiteHostBehaviorRedirect {
		host = site.CanonicalHostname
	}
	if host == "" {
		host = requestHost
	}
	if ip := net.ParseIP(host); ip != nil && strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if target.Port > 0 && target.Port != 443 {
		host = net.JoinHostPort(strings.Trim(host, "[]"), strconv.FormatInt(target.Port, 10))
	}
	return publicRouteConfig{Action: publicRouteActionRedirect, RedirectTargetMode: publicRouteRedirectTargetModeExternalOriginKeepPath, RedirectTarget: (&url.URL{Scheme: "https", Host: host}).String(), RedirectStatusCode: http.StatusPermanentRedirect, RedirectPreserveQuery: true, PathSecurityMode: publicRoutePathSecurityModeAllowEncodedSeparators, Enabled: true, SiteID: site.ID, ListenerID: source.ID}
}

func (a *App) resolvePublicRouteFromMatch(match publicRouteMatch) (publicRouteResolution, error) {
	if match.Err != nil {
		return publicRouteResolution{}, match.Err
	}
	if match.Snapshot == nil {
		return publicRouteResolution{}, errors.New("public proxy config is not loaded")
	}
	matchedRoute := match.Route
	listener := match.Listener
	routeID := sql.NullInt64{Int64: matchedRoute.ID, Valid: true}
	action := normalizePublicRouteAction(matchedRoute.Action)
	if action == publicRouteActionRedirect {
		return publicRouteResolution{
			Snapshot:     match.Snapshot,
			Listener:     listener,
			Route:        matchedRoute,
			Action:       publicRouteActionRedirect,
			DefaultRoute: match.DefaultRoute,
			ListenerID:   sql.NullInt64{Int64: listener.ID, Valid: true},
			RouteID:      routeID,
		}, nil
	}
	target, agent, ok := a.selectRouteTarget(match.Snapshot, matchedRoute)
	if !ok {
		return publicRouteResolution{}, errNoRouteTargetAvailable
	}

	resolution := publicRouteResolution{
		Snapshot:           match.Snapshot,
		Target:             target,
		Agent:              agent,
		Listener:           listener,
		Route:              matchedRoute,
		Action:             publicRouteActionForward,
		DefaultRoute:       match.DefaultRoute,
		ListenerID:         sql.NullInt64{Int64: listener.ID, Valid: true},
		RouteID:            routeID,
		RouteTargetID:      sql.NullInt64{Int64: target.ID, Valid: target.ID != 0},
		RouteLoadBalancing: matchedRoute.TargetLoadBalancing,
	}
	if agent != nil {
		resolution.AgentID = sql.NullInt64{Int64: agent.AgentID, Valid: true}
	}
	return resolution, nil
}

func normalizeRequestHost(host string) string {
	host = strings.TrimSpace(strings.ToLower(host))
	if strings.HasPrefix(host, "[") {
		if h, _, err := net.SplitHostPort(host); err == nil {
			return normalizeBareRequestHost(h)
		}
		return normalizeBareRequestHost(strings.Trim(host, "[]"))
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		return normalizeBareRequestHost(h)
	}
	if idx := strings.LastIndex(host, ":"); idx > -1 && strings.Count(host, ":") == 1 {
		return normalizeBareRequestHost(host[:idx])
	}
	return normalizeBareRequestHost(host)
}

func safeProxyError(err error) error {
	var upstream *url.Error
	if errors.As(err, &upstream) {
		return errors.New("upstream URL request failed")
	}
	return err
}

func normalizeBareRequestHost(host string) string {
	host = strings.TrimSpace(strings.ToLower(strings.Trim(host, "[]")))
	if strings.Contains(host, ":") {
		return host
	}
	return strings.TrimSuffix(host, ".")
}

func redirectLocationForRequest(r *http.Request, route publicRouteConfig) (string, error) {
	mode := normalizePublicRouteRedirectTargetMode(route.RedirectTargetMode)
	switch mode {
	case publicRouteRedirectTargetModeSameHostPath, publicRouteRedirectTargetModeAbsoluteURL:
		target, err := url.Parse(route.RedirectTarget)
		if err != nil {
			return "", err
		}
		if route.RedirectPreservePathSuffix {
			target.Path = joinRedirectPath(target.Path, redirectPathSuffix(r, route.PathPrefix))
			target.RawPath = ""
		}
		target.RawQuery = mergeRedirectQuery(target.RawQuery, r.URL.RawQuery, route.RedirectPreserveQuery)
		target.ForceQuery = route.RedirectPreserveQuery && r.URL.ForceQuery && target.RawQuery == ""
		return target.String(), nil
	case publicRouteRedirectTargetModeExternalOriginKeepPath:
		target, err := url.Parse(route.RedirectTarget)
		if err != nil {
			return "", err
		}
		target.Path = r.URL.Path
		target.RawPath = r.URL.RawPath
		if target.Path == "" {
			target.Path = "/"
		}
		target.RawQuery = ""
		target.RawQuery = mergeRedirectQuery(target.RawQuery, r.URL.RawQuery, route.RedirectPreserveQuery)
		target.ForceQuery = route.RedirectPreserveQuery && r.URL.ForceQuery && target.RawQuery == ""
		return target.String(), nil
	default:
		return "", errors.New("unsupported redirect target mode")
	}
}

func redirectPathSuffix(r *http.Request, pathPrefix string) string {
	if r == nil || r.URL == nil {
		return ""
	}
	requestPath := r.URL.Path
	if requestPath == "" {
		requestPath = "/"
	}
	pathPrefix = strings.TrimSpace(pathPrefix)
	if pathPrefix == "" || pathPrefix == "/" {
		return normalizeLocalRedirectPath(requestPath)
	}
	if !pathPrefixMatches(requestPath, pathPrefix) {
		return ""
	}
	suffix := strings.TrimPrefix(requestPath, pathPrefix)
	if suffix == "" {
		return ""
	}
	return normalizeLocalRedirectPath(suffix)
}

func joinRedirectPath(basePath string, suffix string) string {
	basePath = normalizeLocalRedirectPath(basePath)
	if suffix == "" {
		return basePath
	}
	suffix = normalizeLocalRedirectPath(suffix)
	if basePath == "/" {
		return suffix
	}
	return strings.TrimRight(basePath, "/") + "/" + strings.TrimLeft(suffix, "/")
}

func isSafeLocalRedirectTarget(path string) bool {
	if !strings.HasPrefix(path, "/") {
		return false
	}
	if len(path) > 1 && (path[1] == '/' || path[1] == '\\') {
		return false
	}
	return true
}

func normalizeLocalRedirectPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "/"
	}
	if isSafeLocalRedirectTarget(path) {
		return path
	}
	path = strings.TrimLeft(path, `/\`)
	if path == "" || path[0] == '/' || path[0] == '\\' {
		return "/"
	}
	normalized := "/" + path
	if !isSafeLocalRedirectTarget(normalized) {
		return "/"
	}
	return normalized
}

func pathPrefixMatches(requestPath string, pathPrefix string) bool {
	pathPrefix = strings.TrimSpace(pathPrefix)
	if pathPrefix == "" || pathPrefix == "/" {
		return true
	}
	if requestPath == "" {
		requestPath = "/"
	}
	if !strings.HasPrefix(requestPath, pathPrefix) {
		return false
	}
	if len(requestPath) == len(pathPrefix) {
		return true
	}
	if strings.HasSuffix(pathPrefix, "/") {
		return true
	}
	return requestPath[len(pathPrefix)] == '/'
}

func mergeRedirectQuery(configuredQuery string, incomingQuery string, preserveIncoming bool) string {
	if !preserveIncoming || incomingQuery == "" {
		return configuredQuery
	}
	if configuredQuery == "" {
		return incomingQuery
	}
	return configuredQuery + "&" + incomingQuery
}

func normalizeUpstreamResponseHeaderTimeout(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return time.Duration(defaultTargetUpstreamResponseHeaderTimeoutMillis) * time.Millisecond
	}
	return timeout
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

func hostMatchesPattern(host string, pattern string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	pattern = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(pattern)), ".")
	if pattern == "" {
		return true
	}
	if strings.HasPrefix(pattern, "*.") {
		suffix := strings.TrimPrefix(pattern, "*")
		return strings.HasSuffix(host, suffix) && len(host) > len(strings.TrimPrefix(suffix, "."))
	}
	return host == pattern
}

func shouldWriteStaticResponseBody(method string, statusCode int) bool {
	if method == http.MethodHead {
		return false
	}
	if statusCode >= 100 && statusCode < 200 {
		return false
	}
	return statusCode != http.StatusNoContent && statusCode != http.StatusNotModified
}

func sortPublicRoutes(routes []publicRouteConfig) {
	sort.SliceStable(routes, func(i, j int) bool {
		if routes[i].Priority == routes[j].Priority {
			return routes[i].ID < routes[j].ID
		}
		return routes[i].Priority < routes[j].Priority
	})
}
