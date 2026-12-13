package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestPassedChallengeStillEvaluatesLowerPriorityRules(t *testing.T) {
	for _, action := range []string{publicWafActionCaptcha, publicWafActionWaitingRoom} {
		t.Run(action, func(t *testing.T) {
			now := time.Now()
			rule := testWafRule(1, action)
			snap := testWafSnapshot(rule, nil)
			snap.WafRules = append(snap.WafRules, testWafRule(2, publicWafActionBlock))
			waf := newPublicWAF()
			waf.reconcile(snap)
			listener := snap.Listeners[1]
			r := httptest.NewRequest("GET", "https://example.test/", nil)
			kind := publicWafCaptchaCookieKind
			if action == publicWafActionWaitingRoom {
				kind = publicWafAdmissionCookieKind
				waf.rules[1].waitingRoom.admitted["visitor"] = now.Add(time.Minute)
			}
			r.AddCookie(waf.signedRuleCookie(rule, listener, r, kind, "visitor", time.Minute, now))
			if decision, allowed := waf.evaluate(snap, listener, r, now, nil); allowed || decision.Rule.ID != 2 {
				t.Fatalf("missed block after %s", action)
			}
			if action == publicWafActionWaitingRoom {
				delete(waf.rules[1].waitingRoom.admitted, "visitor")
				if decision, allowed := waf.evaluate(snap, listener, r, now, nil); allowed || decision.Rule.ID != 1 {
					t.Fatal("accepted inactive admission")
				}
			}
			r.RemoteAddr = "203.0.113.1:8080"
			if waf.validRuleCookieLocked(r, rule, listener, kind, now) {
				t.Fatal("accepted pass from another visitor")
			}
		})
	}
}

func TestWaitingRoomSkipsAbandonedHead(t *testing.T) {
	now := time.Now()
	waf, rule, listener, _, r, _ := newScopedWafCookieForTest(t, publicWafActionWaitingRoom, publicWafQueueCookieKind, "visitor")
	rt := newPublicWaitingRoomRuntime()
	rt.enqueueLocked("gone", now.Add(-20*time.Second))
	rt.enqueueLocked("visitor", now.Add(-time.Second))
	r.AddCookie(waf.signedRuleCookie(rule, listener, r, publicWafQueueCookieKind, "visitor", time.Minute, now))
	decision, _ := rt.evaluateLocked(waf, rule, listener, r, now, false)
	if decision.StatusCode != http.StatusSeeOther || !rt.admitted["visitor"].After(now) {
		t.Fatal("stale queue head blocked admission")
	}
}

func TestPolicyAndCacheRejectAmbiguousInput(t *testing.T) {
	req := httptest.NewRequest("GET", "https://example.test/", nil)
	for _, raw := range []string{"a=one;b=two", "a=%zz"} {
		req.URL.RawQuery = raw
		if _, err := publicPolicyMatchActivation(publicListenerConfig{}, req, true); err == nil {
			t.Fatal("invalid query parsed")
		}
		for _, mode := range []string{publicCacheQueryModeAllowlist, publicCacheQueryModeDenylist} {
			if _, err := publicCacheQueryKey(req.URL, publicCacheRuleConfig{QueryMode: mode}); err == nil {
				t.Fatalf("invalid query cached in %s", mode)
			}
		}
	}
	req.URL.RawQuery = ""
	req.Header.Add("Cookie", "test=1; test=2")
	if _, err := publicPolicyMatchActivation(publicListenerConfig{}, req, true); err == nil {
		t.Fatal("duplicate cookie accepted")
	}
	pathPolicy := publicPolicyMatchConfig{CELExpression: `path == "/"`}
	cookiePolicy := publicPolicyMatchConfig{CELExpression: `cookies["test"] == "1"`}
	if matched, err := pathPolicy.evaluate(publicListenerConfig{}, req); !matched || err != nil {
		t.Fatalf("unrelated cookies blocked a path-only policy: %v", err)
	}
	if _, err := cookiePolicy.evaluate(publicListenerConfig{}, req); err == nil {
		t.Fatal("cookie-aware policy accepted ambiguous credentials")
	}
	for _, expires := range []string{"0", "-1", time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)} {
		if ttl, ok := publicCacheOriginTTL(http.Header{"Expires": {expires}}); !ok || ttl > 0 {
			t.Errorf("used fallback for Expires %s", expires)
		}
	}
}

func TestPublicCacheEnforcesQuotaOnCommit(t *testing.T) {
	app, resolution, closeDB := newTestPublicCacheApp(t)
	defer closeDB()
	cache := app.PublicCache
	cache.mu.Lock()
	cache.settings.MaxEntries = 1
	cache.settings.MaxDiskBytes = 4
	cache.lastCleanup = time.Now()
	cache.mu.Unlock()
	for _, path := range []string{"a", "b", "c"} {
		req := httptest.NewRequest("GET", "http://assets.example.test/assets/"+path+".txt", nil)
		decision := app.checkPublicCache(req, resolution)
		resp := &http.Response{StatusCode: 200, Header: http.Header{"Cache-Control": {"max-age=300"}}, Body: io.NopCloser(strings.NewReader("body"))}
		body := app.capturePublicCacheResponseBody(context.Background(), req, resolution, &decision, resp, nil)
		if _, err := io.Copy(io.Discard, body); err != nil {
			t.Fatal(err)
		}
		if err := body.Close(); err != nil {
			t.Fatal(err)
		}
		totals, err := app.DB.SumPublicCacheBytes(context.Background())
		if err != nil || totals.EntryCount != 1 || totals.TotalBytes != 4 {
			t.Fatalf("after %s: %+v %v", path, totals, err)
		}
	}
}

func TestTrustedChainIgnoresUntrustedPrefix(t *testing.T) {
	resolver := mustClientIdentityResolver(t, []TrustedProxySource{{Name: "edge", Enabled: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, HeaderName: "X-Forwarded-For", HeaderMode: TrustedProxyHeaderTrustedChain}}, ClientIdentityResolverOptions{MaxHops: 1, MaxHeaderBytes: 32})
	r := httptest.NewRequest("GET", "https://example.test/", nil)
	r.RemoteAddr = "192.0.2.1:444"
	r.Header.Add("X-Forwarded-For", strings.Repeat("bogus,", 100))
	r.Header.Add("X-Forwarded-For", "203.0.113.4, 192.0.2.2")
	if got := resolver.Resolve(r); got.Unknown || got.Resolved.String() != "203.0.113.4" {
		t.Fatalf("identity: %+v", got)
	}
}

func TestGatewayCredentialsAndTraceBounds(t *testing.T) {
	h := http.Header{"Cookie": {"app=ok; p2pstream_session=secret; private_4=secret; private_csrf_4=secret; p2pstream_waf_1_queue=secret"}}
	removeGatewayCookies(h, &publicProxySnapshot{gatewayCookies: map[string]bool{"private_4": true, "private_csrf_4": true}})
	if h.Get("Cookie") != "app=ok" {
		t.Fatalf("cookies: %v", h)
	}
	if len(redactSensitiveQuery(strings.Repeat("x=1&", 10000))) > 512 {
		t.Error("unbounded query")
	}
	if strings.Contains(safeProxyError(&url.Error{Op: "Get", URL: "https://upstream.test/?secret", Err: errors.New("timeout")}).Error(), "secret") {
		t.Error("query leaked")
	}
}

func TestWafRateDecaysAfterIdleWindow(t *testing.T) {
	rule := testWafRule(1, publicWafActionCaptcha)
	var rt publicWafRuleRuntime
	now := time.Now()
	for range 50000 {
		rt.recordAndRate(rule, now)
	}
	if rt.requestCount != 50000 {
		t.Fatal(rt.requestCount)
	}
	if rate := rt.recordAndRate(rule, now.Add(time.Hour)); rate != 0.1 {
		t.Fatal(rate)
	}
}
