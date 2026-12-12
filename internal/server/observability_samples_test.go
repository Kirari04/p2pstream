package server

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"p2pstream/internal/config"
	"p2pstream/internal/db"
)

type problemSampleTestClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *problemSampleTestClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *problemSampleTestClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newProblemSampleTestApp(t *testing.T, mode string) (*App, *problemSampleTestClock) {
	t.Helper()
	app := NewApp(&config.Config{ObservabilityRequestEvents: mode}, newServerTestDB(t))
	clock := &problemSampleTestClock{now: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)}
	app.observabilityProblemSamples.now = clock.Now
	return app, clock
}

func problemSampleTestEvents(count int, status int64, errorKind string, retryCount int64) []db.InsertProxyRequestEventAtParams {
	occurredAt := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	events := make([]db.InsertProxyRequestEventAtParams, count)
	for i := range events {
		events[i] = db.InsertProxyRequestEventAtParams{
			OccurredAt: occurredAt.Add(time.Duration(i) * time.Millisecond),
			StatusCode: status,
			DurationMs: 3,
			ErrorKind:  errorKind,
			Method:     "GET",
			Host:       "samples.test",
			PathPrefix: "/",
			RetryCount: retryCount,
		}
	}
	return events
}

func problemSampleTestCount(t *testing.T, app *App, query string, args ...any) int64 {
	t.Helper()
	var count int64
	if err := app.DB.QueryRowContext(t.Context(), query, args...).Scan(&count); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return count
}

func problemSampleTestInsert(t *testing.T, app *App, events []db.InsertProxyRequestEventAtParams) {
	t.Helper()
	if err := app.insertProxyRequestEventsWithRollupsAndCacheTouches(t.Context(), events, nil); err != nil {
		t.Fatal(err)
	}
}

func problemSampleTestMixedBatch() []db.InsertProxyRequestEventAtParams {
	events := problemSampleTestEvents(20, 200, "", 0)
	events = append(events, problemSampleTestEvents(2, 404, "", 0)...)
	events = append(events, problemSampleTestEvents(1, 502, "upstream_connect", 0)...)
	events = append(events, problemSampleTestEvents(1, 200, "", 1)...)
	events = append(events, problemSampleTestEvents(1, 200, "client_canceled", 0)...)
	return events
}

func TestProblemRequestEventModeStoresOnlyProblemRowsAndCountsEveryRequest(t *testing.T) {
	app, _ := newProblemSampleTestApp(t, config.ObservabilityRequestEventsProblems)
	problemSampleTestInsert(t, app, problemSampleTestMixedBatch())

	if got := problemSampleTestCount(t, app, "SELECT COUNT(*) FROM proxy_request_events"); got != 5 {
		t.Fatalf("stored event rows = %d, want the 5 problem requests", got)
	}
	if got := problemSampleTestCount(t, app, "SELECT COUNT(*) FROM proxy_request_events WHERE status_code < 400 AND error_kind = '' AND retry_count = 0"); got != 0 {
		t.Fatalf("stored clean rows = %d, want 0", got)
	}
	if got := problemSampleTestCount(t, app, "SELECT COALESCE(SUM(requests), 0) FROM proxy_request_rollup_minutes"); got != 25 {
		t.Fatalf("rollup requests = %d, want every one of the 25 requests", got)
	}
	if got := problemSampleTestCount(t, app, "SELECT COALESCE(SUM(requests), 0) FROM proxy_request_status_rollup_minutes WHERE status_code = 200"); got != 22 {
		t.Fatalf("status 200 rollup requests = %d, want 22", got)
	}
	samples, err := app.DB.ListRecentProxyProblemSamplesSince(t.Context(), db.ListRecentProxyProblemSamplesSinceParams{
		Since: time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC),
		Limit: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 5 {
		t.Fatalf("diagnostic samples = %d, want 5", len(samples))
	}
}

func TestProblemRequestEventModeStoresNothingForCleanTraffic(t *testing.T) {
	app, _ := newProblemSampleTestApp(t, config.ObservabilityRequestEventsProblems)
	problemSampleTestInsert(t, app, problemSampleTestEvents(300, 200, "", 0))

	if got := problemSampleTestCount(t, app, "SELECT COUNT(*) FROM proxy_request_events"); got != 0 {
		t.Fatalf("stored event rows = %d, want 0", got)
	}
	if got := problemSampleTestCount(t, app, "SELECT COALESCE(SUM(requests), 0) FROM proxy_request_rollup_minutes"); got != 300 {
		t.Fatalf("rollup requests = %d, want 300", got)
	}
}

func TestAllAndUnsetRequestEventModesStoreEveryRowWithoutSampleCap(t *testing.T) {
	for _, mode := range []string{config.ObservabilityRequestEventsAll, ""} {
		t.Run("mode="+mode, func(t *testing.T) {
			app, _ := newProblemSampleTestApp(t, mode)
			events := append(problemSampleTestMixedBatch(), problemSampleTestEvents(200, 502, "upstream_connect", 0)...)
			problemSampleTestInsert(t, app, events)

			if got := problemSampleTestCount(t, app, "SELECT COUNT(*) FROM proxy_request_events"); got != int64(len(events)) {
				t.Fatalf("stored event rows = %d, want %d", got, len(events))
			}
		})
	}
}

func TestProblemSampleCapBoundsStoredRowsPerWindow(t *testing.T) {
	app, clock := newProblemSampleTestApp(t, config.ObservabilityRequestEventsProblems)
	storm := problemSampleTestEvents(500, 502, "upstream_connect", 0)
	rare := problemSampleTestEvents(3, 404, "", 0)

	problemSampleTestInsert(t, app, append(append([]db.InsertProxyRequestEventAtParams(nil), storm...), rare...))
	wantStorm := int64(observabilityProblemSamplesPerKey)
	if got := problemSampleTestCount(t, app, "SELECT COUNT(*) FROM proxy_request_events WHERE status_code = 502"); got != wantStorm {
		t.Fatalf("storm rows = %d, want %d", got, wantStorm)
	}
	if got := problemSampleTestCount(t, app, "SELECT COUNT(*) FROM proxy_request_events WHERE status_code = 404"); got != 3 {
		t.Fatalf("rare failure rows = %d, want all 3 beside the storm", got)
	}
	if got := problemSampleTestCount(t, app, "SELECT COALESCE(SUM(requests), 0) FROM proxy_request_rollup_minutes"); got != 503 {
		t.Fatalf("rollup requests = %d, want 503", got)
	}

	// A later batch in the same window is charged against the same budget.
	clock.Advance(observabilityProblemSampleWindow / 2)
	problemSampleTestInsert(t, app, storm)
	if got := problemSampleTestCount(t, app, "SELECT COUNT(*) FROM proxy_request_events WHERE status_code = 502"); got != wantStorm {
		t.Fatalf("storm rows after second batch = %d, want %d", got, wantStorm)
	}

	clock.Advance(observabilityProblemSampleWindow)
	problemSampleTestInsert(t, app, storm)
	if got := problemSampleTestCount(t, app, "SELECT COUNT(*) FROM proxy_request_events WHERE status_code = 502"); got != 2*wantStorm {
		t.Fatalf("storm rows in next window = %d, want %d", got, 2*wantStorm)
	}
	if got := problemSampleTestCount(t, app, "SELECT COALESCE(SUM(requests), 0) FROM proxy_request_rollup_minutes"); got != 1503 {
		t.Fatalf("rollup requests = %d, want 1503", got)
	}
}

func TestProblemSampleCapBoundsDistinctKeysPerWindow(t *testing.T) {
	app, _ := newProblemSampleTestApp(t, config.ObservabilityRequestEventsProblems)
	distinct := observabilityProblemSampleKeysPerWindow + 40
	var events []db.InsertProxyRequestEventAtParams
	for i := range distinct {
		events = append(events, problemSampleTestEvents(1, 502, fmt.Sprintf("kind_%03d", i), 0)...)
	}
	problemSampleTestInsert(t, app, events)

	want := int64(observabilityProblemSampleKeysPerWindow + observabilityProblemSamplesPerKey)
	if got := problemSampleTestCount(t, app, "SELECT COUNT(*) FROM proxy_request_events"); got != want {
		t.Fatalf("stored rows = %d, want %d (one per tracked key plus the shared overflow budget)", got, want)
	}
	if got := problemSampleTestCount(t, app, "SELECT COALESCE(SUM(requests), 0) FROM proxy_request_rollup_minutes"); got != int64(distinct) {
		t.Fatalf("rollup requests = %d, want %d", got, distinct)
	}
}

func TestProblemSampleCapIsNotChargedByFailedBatch(t *testing.T) {
	app, _ := newProblemSampleTestApp(t, config.ObservabilityRequestEventsProblems)
	storm := problemSampleTestEvents(50, 502, "upstream_connect", 0)

	if _, err := app.DB.ExecContext(t.Context(), `CREATE TRIGGER problem_sample_test_fail BEFORE INSERT ON proxy_request_rollup_minutes BEGIN SELECT RAISE(ABORT, 'problem sample test failure'); END`); err != nil {
		t.Fatal(err)
	}
	err := app.insertProxyRequestEventsWithRollupsAndCacheTouches(t.Context(), storm, nil)
	if err == nil || !strings.Contains(err.Error(), "problem sample test failure") {
		t.Fatalf("insert error = %v, want the injected rollup failure", err)
	}
	if got := problemSampleTestCount(t, app, "SELECT COUNT(*) FROM proxy_request_events"); got != 0 {
		t.Fatalf("rows after failed batch = %d, want 0", got)
	}
	if _, err := app.DB.ExecContext(t.Context(), `DROP TRIGGER problem_sample_test_fail`); err != nil {
		t.Fatal(err)
	}

	// The recorder retries the same batch; the failed attempt stored nothing
	// and must not have used up the window.
	problemSampleTestInsert(t, app, storm)
	if got := problemSampleTestCount(t, app, "SELECT COUNT(*) FROM proxy_request_events"); got != int64(observabilityProblemSamplesPerKey) {
		t.Fatalf("rows after retried batch = %d, want %d", got, observabilityProblemSamplesPerKey)
	}
	if got := problemSampleTestCount(t, app, "SELECT COALESCE(SUM(requests), 0) FROM proxy_request_rollup_minutes"); got != 50 {
		t.Fatalf("rollup requests = %d, want 50", got)
	}
}
