package server

import (
	"bytes"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type publicWaitingRoomRuntime struct {
	queue           []string
	queueHead       int
	queueIndex      map[string]int
	lastSeen        map[string]time.Time
	pollGrace       time.Duration
	queued          map[string]time.Time
	admitted        map[string]time.Time
	admissionTokens float64
	lastRefillAt    time.Time
}

func newPublicWaitingRoomRuntime() *publicWaitingRoomRuntime {
	return &publicWaitingRoomRuntime{
		queueIndex: make(map[string]int),
		lastSeen:   make(map[string]time.Time),
		queued:     make(map[string]time.Time),
		admitted:   make(map[string]time.Time),
	}
}

func (rt *publicWaitingRoomRuntime) admittedRequest(w *publicWAF, rule publicWafRuleConfig, listener publicListenerConfig, r *http.Request, now time.Time) bool {
	cookie, err := r.Cookie(wafCookieName(rule.ID, publicWafAdmissionCookieKind))
	if err != nil {
		return false
	}
	payload, ok := w.verifyCookieValueLocked(cookie.Value, now)
	return ok && rt.admitted[payload.SessionID].After(now) && w.publicWafCookieMatchesRequest(payload, r, rule, listener, publicWafAdmissionCookieKind)
}

func (rt *publicWaitingRoomRuntime) evaluateLocked(w *publicWAF, rule publicWafRuleConfig, listener publicListenerConfig, r *http.Request, now time.Time, automaticActive bool) (publicWafDecision, bool) {
	if rt == nil {
		rt = newPublicWaitingRoomRuntime()
	}
	if rt.admittedRequest(w, rule, listener, r, now) {
		return publicWafDecision{}, true
	}
	sessionID := ""
	if payload, ok := w.queueCookiePayloadLocked(r, rule, listener, now); ok {
		sessionID = payload.SessionID
	}
	if sessionID == "" {
		sessionID = randomWAFSessionID()
	}
	queueTimeout := time.Duration(rule.WaitingRoom.QueueTimeoutMillis) * time.Millisecond
	if queueTimeout <= 0 {
		queueTimeout = defaultWafWaitingRoomQueueTimeout
	}
	poll := time.Duration(rule.WaitingRoom.QueuePollIntervalMillis) * time.Millisecond
	if poll <= 0 {
		poll = defaultWafWaitingRoomPollInterval
	}
	rt.pollGrace = 3 * max(poll, time.Second)
	rt.pruneLocked(now, queueTimeout)
	if _, ok := rt.queued[sessionID]; !ok {
		if len(rt.queued) >= maxWafWaitingRoomQueuedSessions {
			retryAfter := time.Duration(rule.WaitingRoom.QueuePollIntervalMillis) * time.Millisecond
			if retryAfter <= 0 {
				retryAfter = defaultWafWaitingRoomPollInterval
			}
			return publicWafDecision{
				Rule:            rule,
				Listener:        listener,
				Action:          publicWafActionWaitingRoom,
				StatusCode:      http.StatusServiceUnavailable,
				ErrorKind:       "waf_waiting_room_queue_full",
				RetryAfter:      retryAfter,
				AutomaticActive: automaticActive,
				ChallengeKind:   publicWafActionWaitingRoom,
				QueuePosition:   int64(rt.queueLenLocked() + 1),
			}, false
		}
		rt.enqueueLocked(sessionID, now)
	}
	rt.lastSeen[sessionID] = now
	position := rt.positionLocked(sessionID)
	queueCookie := w.signedRuleCookie(rule, listener, r, publicWafQueueCookieKind, sessionID, queueTimeout, now)
	if rt.canAdmitLocked(rule, now, sessionID) {
		admissionTTL := time.Duration(rule.WaitingRoom.AdmissionSessionTTLMillis) * time.Millisecond
		if admissionTTL <= 0 {
			admissionTTL = defaultWafWaitingRoomAdmissionTTL
		}
		delete(rt.queued, sessionID)
		delete(rt.lastSeen, sessionID)
		rt.removeFromQueueLocked(sessionID)
		rt.admitted[sessionID] = now.Add(admissionTTL)
		return publicWafDecision{
			Rule:             rule,
			Listener:         listener,
			Action:           publicWafActionWaitingRoom,
			StatusCode:       http.StatusSeeOther,
			RedirectLocation: sanitizeWAFReturnTo(r.URL.RequestURI()),
			Cookies:          []*http.Cookie{queueCookie, w.signedRuleCookie(rule, listener, r, publicWafAdmissionCookieKind, sessionID, admissionTTL, now)},
			AutomaticActive:  automaticActive,
			ChallengeKind:    publicWafActionWaitingRoom,
			QueuePosition:    position,
		}, false
	}
	retryAfter := time.Duration(rule.WaitingRoom.QueuePollIntervalMillis) * time.Millisecond
	if retryAfter <= 0 {
		retryAfter = defaultWafWaitingRoomPollInterval
	}
	return publicWafDecision{
		Rule:            rule,
		Listener:        listener,
		Action:          publicWafActionWaitingRoom,
		StatusCode:      http.StatusServiceUnavailable,
		ErrorKind:       "waf_waiting_room",
		Cookies:         []*http.Cookie{queueCookie},
		RetryAfter:      retryAfter,
		AutomaticActive: automaticActive,
		ChallengeKind:   publicWafActionWaitingRoom,
		QueuePosition:   position,
	}, false
}

func (rt *publicWaitingRoomRuntime) pruneLocked(now time.Time, queueTimeout time.Duration) {
	for sessionID, expiresAt := range rt.admitted {
		if !expiresAt.After(now) {
			delete(rt.admitted, sessionID)
		}
	}
	if queueTimeout <= 0 {
		queueTimeout = defaultWafWaitingRoomQueueTimeout
	}
	// Enqueue times are FIFO, so a non-expired head means later sessions are not expired.
	for rt.queueHead < len(rt.queue) {
		sessionID := rt.queue[rt.queueHead]
		enqueuedAt, ok := rt.queued[sessionID]
		if !ok {
			delete(rt.queueIndex, sessionID)
			rt.queue[rt.queueHead] = ""
			rt.queueHead++
			continue
		}
		if now.Sub(enqueuedAt) <= queueTimeout && (rt.pollGrace <= 0 || now.Sub(rt.lastSeen[sessionID]) <= rt.pollGrace) {
			break
		}
		delete(rt.queued, sessionID)
		delete(rt.lastSeen, sessionID)
		delete(rt.queueIndex, sessionID)
		rt.queue[rt.queueHead] = ""
		rt.queueHead++
	}
	rt.compactQueueLocked()
}

func (rt *publicWaitingRoomRuntime) canAdmitLocked(rule publicWafRuleConfig, now time.Time, sessionID string) bool {
	if rt.queueLenLocked() == 0 || rt.queue[rt.queueHead] != sessionID {
		return false
	}
	maxAdmitted := rule.WaitingRoom.MaxAdmittedSessions
	if maxAdmitted <= 0 {
		maxAdmitted = defaultWafWaitingRoomMaxAdmitted
	}
	if int64(len(rt.admitted)) >= maxAdmitted {
		return false
	}
	rate := rule.WaitingRoom.AdmissionRatePerSecond
	if rate <= 0 {
		rate = defaultWafWaitingRoomAdmissionRate
	}
	if rt.lastRefillAt.IsZero() {
		rt.lastRefillAt = now
		rt.admissionTokens = float64(rate)
	}
	elapsed := now.Sub(rt.lastRefillAt).Seconds()
	if elapsed > 0 {
		rt.admissionTokens += elapsed * float64(rate)
		if rt.admissionTokens > float64(rate) {
			rt.admissionTokens = float64(rate)
		}
		rt.lastRefillAt = now
	}
	if rt.admissionTokens < 1 {
		return false
	}
	rt.admissionTokens--
	return true
}

func (rt *publicWaitingRoomRuntime) positionLocked(sessionID string) int64 {
	idx, ok := rt.queueIndex[sessionID]
	if ok && idx >= rt.queueHead && idx < len(rt.queue) {
		return int64(idx - rt.queueHead + 1)
	}
	return int64(rt.queueLenLocked() + 1)
}

func (rt *publicWaitingRoomRuntime) removeFromQueueLocked(sessionID string) {
	idx, ok := rt.queueIndex[sessionID]
	if !ok || idx < rt.queueHead || idx >= len(rt.queue) {
		return
	}
	delete(rt.queueIndex, sessionID)
	if idx == rt.queueHead {
		rt.queue[idx] = ""
		rt.queueHead++
		rt.compactQueueLocked()
		return
	}
	copy(rt.queue[idx:], rt.queue[idx+1:])
	rt.queue[len(rt.queue)-1] = ""
	rt.queue = rt.queue[:len(rt.queue)-1]
	for shiftedIdx := idx; shiftedIdx < len(rt.queue); shiftedIdx++ {
		rt.queueIndex[rt.queue[shiftedIdx]] = shiftedIdx
	}
}

func (rt *publicWaitingRoomRuntime) enqueueLocked(sessionID string, now time.Time) {
	if rt.queueIndex == nil {
		rt.queueIndex = make(map[string]int)
	}
	rt.queued[sessionID] = now
	rt.lastSeen[sessionID] = now
	rt.queueIndex[sessionID] = len(rt.queue)
	rt.queue = append(rt.queue, sessionID)
}

func (rt *publicWaitingRoomRuntime) queueLenLocked() int {
	return len(rt.queue) - rt.queueHead
}

func (rt *publicWaitingRoomRuntime) compactQueueLocked() {
	if rt.queueHead == 0 {
		return
	}
	if rt.queueHead == len(rt.queue) {
		clear(rt.queueIndex)
		rt.queue = rt.queue[:0]
		rt.queueHead = 0
		return
	}
	if rt.queueHead < 1024 && rt.queueHead*2 < len(rt.queue) {
		return
	}
	active := copy(rt.queue, rt.queue[rt.queueHead:])
	for idx := active; idx < len(rt.queue); idx++ {
		rt.queue[idx] = ""
	}
	rt.queue = rt.queue[:active]
	rt.queueHead = 0
	for idx, sessionID := range rt.queue {
		rt.queueIndex[sessionID] = idx
	}
}

func writeWaitingRoomPage(w http.ResponseWriter, r *http.Request, decision publicWafDecision) {
	setInterstitialHeaders(w.Header())
	status := decision.StatusCode
	if status == 0 {
		status = http.StatusServiceUnavailable
	}
	title := decision.Rule.WaitingRoom.PageTitle
	if title == "" {
		title = defaultWafWaitingRoomPageTitle
	}
	body := decision.Rule.WaitingRoom.PageBody
	if body == "" {
		body = defaultWafWaitingRoomPageBody
	}
	pollSeconds := maxInt(1, int(decision.RetryAfter.Seconds()))
	primaryHTML := fmt.Sprintf(`<div class="cf-queue-grid">
        <div class="cf-stat">
          <span>Queue position</span>
          <strong>%s</strong>
        </div>
        <div class="cf-stat">
          <span>Next check</span>
          <strong>%ss</strong>
        </div>
      </div>`,
		html.EscapeString(strconv.FormatInt(decision.QueuePosition, 10)),
		html.EscapeString(strconv.Itoa(pollSeconds)),
	)
	referenceID := publicWafReferenceID(decision.Rule.ID)
	statusURL := publicWafWaitingRoomStatusPath
	if decision.Rule.ID > 0 {
		values := url.Values{}
		values.Set("rule_id", strconv.FormatInt(decision.Rule.ID, 10))
		if r != nil && r.URL != nil {
			values.Set("return_to", sanitizeWAFReturnTo(r.URL.RequestURI()))
		}
		statusURL += "?" + values.Encode()
	}
	if tmpl := decision.Rule.waitingRoomPage; tmpl != nil {
		var rendered bytes.Buffer
		err := tmpl.Execute(&rendered, map[string]any{
			"queue_position":      strconv.FormatInt(decision.QueuePosition, 10),
			"retry_after_seconds": strconv.Itoa(pollSeconds),
			"host":                publicWafRequestHost(r),
			"rule_name":           decision.Rule.Name,
			"reference_id":        referenceID,
			"page_title":          title,
			"page_body":           body,
			"status_url":          statusURL,
		})
		if err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(status)
			_, _ = w.Write(rendered.Bytes())
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	writePublicWafInterstitialPage(w, publicWafPageModel{
		Title:          title,
		Heading:        title,
		Lead:           body,
		ReferenceID:    referenceID,
		FooterLabel:    "Waiting room by p2pstream",
		RefreshSeconds: pollSeconds,
		Diagnostics: []publicWafPageDiagnostic{
			{Label: "Browser", Status: "Connected", Tone: "ok"},
			{Label: "p2pstream", Status: "Waiting room", Tone: "warn"},
			{Label: "Destination", Status: "Protected", Tone: "muted"},
		},
		PrimaryHTML:   primaryHTML,
		SecondaryHTML: `<p>Keep this page open. You will continue automatically when capacity is available. Request bodies are not replayed after admission.</p>`,
	})
}

func (a *App) servePublicWAFWaitingRoomStatus(w http.ResponseWriter, r *http.Request, listenerID int64) publicWafDecision {
	return a.servePublicWAFWaitingRoomStatusWithSnapshot(a.currentPublicSnapshot(), w, r, listenerID)
}

func (a *App) servePublicWAFWaitingRoomStatusWithSnapshot(snap *publicProxySnapshot, w http.ResponseWriter, r *http.Request, listenerID int64) publicWafDecision {
	ruleID, _ := strconv.ParseInt(r.URL.Query().Get("rule_id"), 10, 64)
	if snap == nil || a.PublicWAF == nil || ruleID <= 0 {
		http.NotFound(w, r)
		return publicWafDecision{Action: publicWafActionWaitingRoom, StatusCode: http.StatusNotFound, ErrorKind: "waf_waiting_room_not_found"}
	}
	var rule publicWafRuleConfig
	for _, candidate := range snap.WafRules {
		if candidate.ID == ruleID && candidate.Action == publicWafActionWaitingRoom {
			rule = candidate
			break
		}
	}
	if rule.ID == 0 {
		http.NotFound(w, r)
		return publicWafDecision{Action: publicWafActionWaitingRoom, StatusCode: http.StatusNotFound, ErrorKind: "waf_waiting_room_not_found"}
	}
	listener := publicListenerConfig{ID: listenerID}
	if configured, ok := snap.Listeners[listenerID]; ok {
		listener = configured
	}
	now := time.Now()
	a.PublicWAF.mu.Lock()
	defer a.PublicWAF.mu.Unlock()
	runtime := a.PublicWAF.runtimeLocked(rule)
	original := r.Clone(r.Context())
	if u, err := url.ParseRequestURI(sanitizeWAFReturnTo(r.URL.Query().Get("return_to"))); err == nil {
		original.URL = u
	}
	if runtime.waitingRoom.admittedRequest(a.PublicWAF, rule, listener, original, now) {
		redirectTo := sanitizeWAFReturnTo(r.URL.Query().Get("return_to"))
		redirectTo = strings.ReplaceAll(redirectTo, `\`, "/")
		redirectURL, err := url.Parse(redirectTo)
		if err == nil && redirectURL.Hostname() == "" {
			http.Redirect(w, r, redirectURL.String(), http.StatusSeeOther)
		} else {
			http.Redirect(w, r, "/", http.StatusSeeOther)
		}
		return publicWafDecision{Rule: rule, Listener: listener, Action: publicWafActionWaitingRoom, StatusCode: http.StatusSeeOther, ChallengeKind: publicWafActionWaitingRoom}
	}
	sessionID := ""
	if payload, ok := a.PublicWAF.queueCookiePayloadLocked(original, rule, listener, now); ok {
		sessionID = payload.SessionID
	}
	position := int64(0)
	if _, ok := runtime.waitingRoom.queued[sessionID]; ok {
		runtime.waitingRoom.lastSeen[sessionID] = now
		position = runtime.waitingRoom.positionLocked(sessionID)
	}
	decision := publicWafDecision{
		Rule:          rule,
		Listener:      listener,
		Action:        publicWafActionWaitingRoom,
		StatusCode:    http.StatusServiceUnavailable,
		ErrorKind:     "waf_waiting_room",
		RetryAfter:    time.Duration(rule.WaitingRoom.QueuePollIntervalMillis) * time.Millisecond,
		ChallengeKind: publicWafActionWaitingRoom,
		QueuePosition: position,
	}
	writeWaitingRoomPage(w, r, decision)
	return decision
}

func maxInt(a int, b int) int {
	if a > b {
		return a
	}
	return b
}
