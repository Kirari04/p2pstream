package server

import (
	"crypto/tls"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type directTransportKey struct {
	RouteTargetID               int64
	TargetOrigin                string
	DestinationPolicy           string
	TLSSkipVerify               bool
	ResponseHeaderTimeoutMillis int64
}

type pooledDirectTransport struct {
	key             directTransportKey
	transport       *http.Transport
	createdAt       time.Time
	lastUsed        time.Time
	lastReclaimedAt time.Time
}

type directTransportPool struct {
	mu              sync.Mutex
	entries         map[directTransportKey]*pooledDirectTransport
	maxConnsPerHost int
	app             *App
}

func newDirectTransportPool(configuredMaxConns ...int) *directTransportPool {
	maxConns := defaultPublicMaxConnectionsPerTarget
	if len(configuredMaxConns) > 0 && configuredMaxConns[0] > 0 {
		maxConns = configuredMaxConns[0]
	}
	return &directTransportPool{
		entries:         make(map[directTransportKey]*pooledDirectTransport),
		maxConnsPerHost: maxConns,
	}
}

func (p *directTransportPool) publicRouteTargetTransport(target publicRouteTargetConfig) http.RoundTripper {
	timeout := normalizeUpstreamResponseHeaderTimeout(target.UpstreamResponseHeaderTimeout)
	key := directTransportKey{
		RouteTargetID:               target.ID,
		TargetOrigin:                routeTargetTransportOrigin(target),
		DestinationPolicy:           target.DestinationPolicy.key,
		TLSSkipVerify:               target.TLSSkipVerify,
		ResponseHeaderTimeoutMillis: int64(timeout / time.Millisecond),
	}

	if p == nil {
		return newDirectPooledHTTPTransport(target.DestinationPolicy, target.TLSSkipVerify, timeout, defaultPublicMaxConnectionsPerTarget)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if existing := p.entries[key]; existing != nil && existing.transport != nil {
		existing.lastUsed = time.Now()
		return existing.transport
	}
	transport := newDirectPooledHTTPTransport(target.DestinationPolicy, target.TLSSkipVerify, timeout, p.maxConnsPerHost)
	if p.app != nil {
		p.accountConnections(transport)
	}
	now := time.Now()
	p.entries[key] = &pooledDirectTransport{
		key:       key,
		transport: transport,
		createdAt: now,
		lastUsed:  now,
	}
	return transport
}

// reclaimOldestIdle asks one least-recently-used transport to drop idle
// keep-alive sockets. CloseIdleConnections leaves active requests alone and
// retaining the entry avoids rebuilding target configuration under pressure.
func (p *directTransportPool) reclaimOldestIdle() bool {
	if p == nil {
		return false
	}
	var oldest *pooledDirectTransport
	p.mu.Lock()
	for _, entry := range p.entries {
		if entry == nil || entry.transport == nil {
			continue
		}
		if oldest == nil || entry.lastReclaimedAt.Before(oldest.lastReclaimedAt) ||
			(entry.lastReclaimedAt.Equal(oldest.lastReclaimedAt) && entry.lastUsed.Before(oldest.lastUsed)) {
			oldest = entry
		}
	}
	if oldest != nil {
		// net/http does not expose an exact idle count. Rotate subsequent
		// bounded sweeps across transports so an old active-only entry cannot
		// permanently hide a newer transport that owns idle sockets.
		oldest.lastReclaimedAt = time.Now()
	}
	p.mu.Unlock()
	if oldest == nil {
		return false
	}
	oldest.transport.CloseIdleConnections()
	return true
}

const defaultPublicMaxConnectionsPerTarget = 0

const directTransportMaxIdleConnections = 1024

func newDirectPooledHTTPTransport(policy directDestinationPolicy, tlsSkipVerify bool, timeout time.Duration, maxConns int) *http.Transport {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		base = &http.Transport{}
	}
	transport := base.Clone()
	policy.apply(transport)
	transport.DisableKeepAlives = false
	// Each pooled transport serves one route target origin, so a per-host cap
	// below the transport total only forces reconnects when more clients than
	// that cap are active: every surplus response closes its upstream socket.
	transport.MaxIdleConns = directTransportMaxIdleConnections
	transport.MaxIdleConnsPerHost = directTransportMaxIdleConnections
	transport.MaxConnsPerHost = maxConns
	if transport.IdleConnTimeout < 90*time.Second {
		transport.IdleConnTimeout = 90 * time.Second
	}
	transport.ResponseHeaderTimeout = timeout
	if tlsSkipVerify {
		if transport.TLSClientConfig == nil {
			transport.TLSClientConfig = &tls.Config{}
		} else {
			transport.TLSClientConfig = transport.TLSClientConfig.Clone()
		}
		transport.TLSClientConfig.InsecureSkipVerify = true
	}
	return transport
}

func (p *directTransportPool) closeRouteTarget(targetID int64) {
	p.closeWhere(func(key directTransportKey) bool {
		return key.RouteTargetID == targetID
	})
}

func (p *directTransportPool) closeAll() {
	p.closeWhere(func(directTransportKey) bool { return true })
}

func (p *directTransportPool) len() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.entries)
}

func (p *directTransportPool) closeWhere(match func(directTransportKey) bool) {
	if p == nil {
		return
	}
	var transports []*http.Transport
	p.mu.Lock()
	for key, entry := range p.entries {
		if !match(key) {
			continue
		}
		if entry.transport != nil {
			transports = append(transports, entry.transport)
		}
		delete(p.entries, key)
	}
	p.mu.Unlock()
	for _, transport := range transports {
		transport.CloseIdleConnections()
	}
}

func routeTargetTransportOrigin(target publicRouteTargetConfig) string {
	if target.transportOrigin != "" {
		return target.transportOrigin
	}
	if target.ParsedURL != nil && target.ParsedURL.Scheme != "" && target.ParsedURL.Host != "" {
		return target.ParsedURL.Scheme + "://" + target.ParsedURL.Host
	}
	parsed, err := url.Parse(target.URL)
	if err == nil && parsed.Scheme != "" && parsed.Host != "" {
		return parsed.Scheme + "://" + parsed.Host
	}
	return target.URL
}
