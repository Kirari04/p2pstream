package server

import (
	"database/sql"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	p2pstreamv1 "p2pstream/gen/proto/p2pstream/v1"
)

type proxyResponseRecorder struct {
	http.ResponseWriter
	statusCode       int
	bytes            uint64
	request          *http.Request
	requestBodyState *publicRequestBodyState
}

func (r *proxyResponseRecorder) WriteHeader(statusCode int) {
	if r.statusCode == 0 {
		r.closeConnectionForUnreadRequestBody()
		r.statusCode = statusCode
	}
	r.ResponseWriter.WriteHeader(statusCode)
}

func (r *proxyResponseRecorder) Write(data []byte) (int, error) {
	if r.statusCode == 0 {
		r.closeConnectionForUnreadRequestBody()
		r.statusCode = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(data)
	r.bytes += uint64(n)
	return n, err
}

func (r *proxyResponseRecorder) ReadFrom(src io.Reader) (int64, error) {
	if r.statusCode == 0 {
		r.closeConnectionForUnreadRequestBody()
		r.statusCode = http.StatusOK
	}
	if readerFrom, ok := r.ResponseWriter.(io.ReaderFrom); ok {
		n, err := readerFrom.ReadFrom(src)
		r.bytes += uint64(n)
		return n, err
	}
	n, err := io.Copy(r.ResponseWriter, src)
	r.bytes += uint64(n)
	return n, err
}

// net/http otherwise drains unread HTTP/1 request bodies before it writes an
// early response. That drain bypasses handler wrappers, so an incomplete
// chunked upload could hold a rejected request forever. Closing only those
// affected keep-alive connections avoids the drain while preserving normal
// requests whose known-length bodies have been fully consumed.
func (r *proxyResponseRecorder) closeConnectionForUnreadRequestBody() {
	if r == nil || r.request == nil || r.request.ProtoMajor >= 2 || r.requestBodyState == nil || r.requestBodyState.complete.Load() {
		return
	}
	r.Header().Set("Connection", "close")
}

func (r *proxyResponseRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (r *proxyResponseRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func (r *proxyResponseRecorder) responseBytes() uint64 {
	if r == nil {
		return 0
	}
	return r.bytes
}

type countingReadCloser struct {
	io.ReadCloser
	bytes *atomic.Uint64
}

func (r *countingReadCloser) Read(data []byte) (int, error) {
	n, err := r.ReadCloser.Read(data)
	if n > 0 && r.bytes != nil {
		r.bytes.Add(uint64(n))
	}
	return n, err
}

type trafficRequestTrace struct {
	tracer         *trafficTracer
	requestID      uuid.UUID
	startedAt      time.Time
	level          p2pstreamv1.TrafficTraceLevel
	method         string
	host           string
	path           string
	query          string
	requestHeaders map[string]string
	requestBytes   uint64
	recorder       *proxyResponseRecorder
	upstreamTiming atomic.Pointer[agentProxyTiming]
}

func (a *App) newTrafficRequestTrace(r *http.Request, recorder *proxyResponseRecorder, safePath string) *trafficRequestTrace {
	if a == nil || a.TrafficTracer == nil {
		return nil
	}
	level, ok := a.TrafficTracer.enabledLevel()
	if !ok {
		return nil
	}
	requestID, err := uuid.NewV7()
	if err != nil {
		requestID = uuid.New()
	}
	if safePath == "" {
		safePath = "/"
	}
	trace := &trafficRequestTrace{
		tracer:    a.TrafficTracer,
		requestID: requestID,
		startedAt: time.Now(),
		level:     level,
		method:    strings.Clone(truncateProxyRequestContextValue(r.Method, 32)),
		host:      strings.Clone(truncateProxyRequestContextValue(r.Host, 256)),
		path:      safePath,
		query:     redactSensitiveQuery(r.URL.RawQuery),
		recorder:  recorder,
	}
	if level >= p2pstreamv1.TrafficTraceLevel_TRAFFIC_TRACE_LEVEL_HEADERS {
		trace.requestHeaders = sanitizedHeaderMap(r.Header)
	}
	if level >= p2pstreamv1.TrafficTraceLevel_TRAFFIC_TRACE_LEVEL_DEBUG && r.ContentLength > 0 {
		trace.requestBytes = uint64(r.ContentLength)
	}
	return trace
}

func (t *trafficRequestTrace) uuid() uuid.UUID {
	if t == nil {
		return uuid.Nil
	}
	return t.requestID
}

func (t *trafficRequestTrace) emitReceived(listenerID int64) {
	if t == nil {
		return
	}
	t.emit(p2pstreamv1.TrafficTraceStage_TRAFFIC_TRACE_STAGE_RECEIVED, &publicRouteResolution{
		ListenerID: sql.NullInt64{Int64: listenerID, Valid: true},
	}, nil, 0, "", nil, map[string]string{
		"listener_id": int64TraceString(listenerID),
	})
}

func (t *trafficRequestTrace) emit(
	stage p2pstreamv1.TrafficTraceStage,
	resolution *publicRouteResolution,
	agent *AgentConn,
	statusCode int,
	errorKind string,
	responseHeaders http.Header,
	debugAttributes map[string]string,
) {
	if t == nil || t.tracer == nil {
		return
	}
	event := &p2pstreamv1.TrafficTraceEvent{
		RequestId:            t.requestID.String(),
		Stage:                stage,
		OccurredAtUnixMillis: time.Now().UnixMilli(),
		Method:               t.method,
		Path:                 t.path,
		DurationMs:           time.Since(t.startedAt).Milliseconds(),
	}
	if statusCode > 0 {
		event.StatusCode = int64(statusCode)
	}
	if errorKind != "" {
		event.ErrorKind = errorKind
	}
	if t.level >= p2pstreamv1.TrafficTraceLevel_TRAFFIC_TRACE_LEVEL_DETAILED {
		event.Host = t.host
		event.Query = t.query
	}
	if t.level >= p2pstreamv1.TrafficTraceLevel_TRAFFIC_TRACE_LEVEL_HEADERS {
		event.RequestHeaders = t.requestHeaders
		event.ResponseHeaders = sanitizedHeaderMap(responseHeaders)
	}
	if t.level >= p2pstreamv1.TrafficTraceLevel_TRAFFIC_TRACE_LEVEL_DEBUG {
		event.RequestBytes = t.requestBytes
		event.ResponseBytes = t.recorder.responseBytes()
		event.DebugAttributes = debugAttributes
		if event.DebugAttributes == nil {
			event.DebugAttributes = map[string]string{}
		}
		event.DebugAttributes["elapsed_ms"] = int64TraceString(event.DurationMs)
		t.upstreamTiming.Load().attributes(event.DebugAttributes)
	}
	if resolution != nil {
		fillTrafficTraceResolution(event, *resolution)
	}
	if agent != nil {
		event.AgentId = agent.AgentID
		event.AgentPublicId = agent.PublicID
		event.AgentName = agent.Name
	}
	t.tracer.publish(event)
}

func redactSensitiveTraceURL(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return trafficTraceRedactedValue
	}
	if parsed.User != nil {
		parsed.User = url.User(trafficTraceRedactedValue)
	}
	parsed.RawQuery = redactSensitiveQuery(parsed.RawQuery)
	return parsed.String()
}

func redactSensitiveQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	if len(rawQuery) > 4096 || strings.Count(rawQuery, "&") >= 32 {
		return trafficTraceRedactedValue
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return ""
	}
	for key := range values {
		values[key] = []string{trafficTraceRedactedValue}
	}
	return strings.Clone(truncateProxyRequestContextValue(values.Encode(), 512))
}

func publicTracePathForRequest(app *App, snap *publicProxySnapshot, listenerID int64, r *http.Request) string {
	if r == nil || r.URL == nil {
		return "/"
	}
	requestPath := r.URL.Path
	if requestPath == "" {
		requestPath = "/"
	}
	if app == nil || snap == nil {
		return redactedProxyPathPrefix(requestPath)
	}
	match, err := app.matchPublicRouteInSnapshot(snap, listenerID, r)
	if err != nil {
		return redactedProxyPathPrefix(requestPath)
	}
	if match.DefaultRoute {
		return redactedProxyPathPrefix(requestPath)
	}
	prefix := strings.TrimSpace(match.Route.PathPrefix)
	if prefix == "" {
		prefix = "/"
	}
	if requestPath == prefix || (prefix == "/" && requestPath == "/") {
		return prefix
	}
	if prefix == "/" {
		return "/..."
	}
	return strings.TrimRight(prefix, "/") + "/..."
}

func fillTrafficTraceResolution(event *p2pstreamv1.TrafficTraceEvent, resolution publicRouteResolution) {
	if resolution.Listener.ID != 0 {
		event.ListenerId = resolution.Listener.ID
		event.ListenerName = resolution.Listener.Name
	} else if resolution.ListenerID.Valid {
		event.ListenerId = resolution.ListenerID.Int64
	}
	if resolution.Route.ID != 0 {
		event.RouteId = resolution.Route.ID
	}
	event.DefaultRoute = resolution.DefaultRoute
	event.RouteLabel = traceRouteLabel(resolution)
	if resolution.Target.ID != 0 {
		event.RouteTargetId = resolution.Target.ID
		event.RouteTargetName = resolution.Target.Name
		event.RouteTargetType = protoPublicRouteTargetTypeFromString(resolution.Target.TargetType)
		event.RouteTargetTransport = protoPublicRouteTargetTransportFromString(resolution.Target.Transport)
		if resolution.Target.URL != "" {
			event.TargetOrigin = redactSensitiveTraceURL(resolution.Target.URL)
		}
	} else if resolution.RouteTargetID.Valid {
		event.RouteTargetId = resolution.RouteTargetID.Int64
	}
	if resolution.AgentID.Valid && event.AgentId == 0 {
		event.AgentId = resolution.AgentID.Int64
	}
	if resolution.RateLimitRuleID != 0 {
		event.RateLimitRuleId = resolution.RateLimitRuleID
		event.RateLimitRuleName = resolution.RateLimitRuleName
		event.RateLimitAlgorithm = protoRateLimitAlgorithmFromString(resolution.RateLimitAlgorithm)
	}
	if resolution.TrafficShaperRuleID != 0 {
		event.TrafficShaperRuleId = resolution.TrafficShaperRuleID
		event.TrafficShaperRuleName = resolution.TrafficShaperRuleName
		event.TrafficShaperBudgetScope = protoTrafficShaperBudgetScopeFromString(resolution.TrafficShaperBudgetScope)
		event.TrafficShaperUploadBytesPerSecond = resolution.TrafficShaperUploadBytesPerSecond
		event.TrafficShaperDownloadBytesPerSecond = resolution.TrafficShaperDownloadBytesPerSecond
		event.TrafficShaperRequestExemptBytes = resolution.TrafficShaperRequestExemptBytes
		event.TrafficShaperResponseExemptBytes = resolution.TrafficShaperResponseExemptBytes
	}
	if resolution.WafRuleID != 0 {
		event.WafRuleId = resolution.WafRuleID
		event.WafRuleName = resolution.WafRuleName
		event.WafAction = protoWafRuleActionFromString(resolution.WafAction)
		event.WafActivationMode = protoWafActivationModeFromString(resolution.WafActivationMode)
		event.WafAutomaticActive = resolution.WafAutomaticActive
		event.WafChallengeKind = resolution.WafChallengeKind
	}
	if resolution.CacheRuleID != 0 {
		event.CacheRuleId = resolution.CacheRuleID
		event.CacheRuleName = resolution.CacheRuleName
	}
	if resolution.CacheStatus != "" {
		event.CacheStatus = resolution.CacheStatus
	}
	if resolution.CacheKeyDigest != "" {
		event.CacheKeyDigest = resolution.CacheKeyDigest
	}
	if resolution.RetryRuleID != 0 {
		event.RetryRuleId = resolution.RetryRuleID
		event.RetryRuleName = resolution.RetryRuleName
	}
	event.RetryCount = resolution.RetryCount
	event.RetryOutcome = resolution.RetryOutcome
}

func traceRouteLabel(resolution publicRouteResolution) string {
	if resolution.DefaultRoute {
		return "Default route"
	}
	if resolution.Route.ID == 0 {
		return ""
	}
	var parts []string
	if resolution.Route.HostPattern != "" {
		parts = append(parts, resolution.Route.HostPattern)
	}
	if resolution.Route.PathPrefix != "" {
		parts = append(parts, resolution.Route.PathPrefix)
	}
	if len(parts) == 0 {
		return "Route #" + int64TraceString(resolution.Route.ID)
	}
	return strings.Join(parts, " ")
}

func int64TraceString(value int64) string {
	return strconv.FormatInt(value, 10)
}
