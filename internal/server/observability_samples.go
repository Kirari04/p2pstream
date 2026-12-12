package server

import (
	"sync"
	"time"

	"p2pstream/internal/config"
	"p2pstream/internal/db"
)

// Problem samples exist so an operator can inspect individual failing
// requests; Diagnostics shows at most diagnosticsMaxSampleLimit of them. During
// an error storm every request is a problem, so storing each one would bring
// back the per-request write cost and let one incident evict older samples
// through the row cap. Rollups are computed from every event regardless.
const (
	observabilityProblemSampleWindow        = time.Second
	observabilityProblemSamplesPerKey       = 5
	observabilityProblemSampleKeysPerWindow = 64
)

// observabilityProblemSampleKey groups samples that tell an operator the same
// thing, so a storm on one route cannot crowd out a rare failure on another.
type observabilityProblemSampleKey struct {
	routeID    int64
	statusCode int64
	errorKind  string
	overflow   bool
}

type observabilityProblemSamplePlan struct {
	windowStart time.Time
	admitted    map[observabilityProblemSampleKey]int
}

// observabilityProblemSampleLimiter bounds stored problem samples per window.
// Admission is planned first and applied only after the rows commit, because
// the recorder retries a failed batch and a failed attempt stored nothing.
type observabilityProblemSampleLimiter struct {
	mu          sync.Mutex
	now         func() time.Time
	windowStart time.Time
	counts      map[observabilityProblemSampleKey]int
}

func proxyRequestEventIsProblem(event db.InsertProxyRequestEventAtParams) bool {
	// Keep in step with ListRecentProxyProblemSamplesSince.
	return event.StatusCode >= 400 || event.ErrorKind != "" || event.RetryCount > 0
}

func (a *App) storesEveryProxyRequestEvent() bool {
	// Only an explicit "problems" filters. config.Load always sets a mode; an
	// App built in code without one keeps every row.
	return a.Config == nil || a.Config.ObservabilityRequestEvents != config.ObservabilityRequestEventsProblems
}

// proxyRequestEventRows returns the events that get a stored row. The returned
// plan is nil when every row is stored or none was admitted.
func (a *App) proxyRequestEventRows(events []db.InsertProxyRequestEventAtParams) ([]db.InsertProxyRequestEventAtParams, *observabilityProblemSamplePlan) {
	if a.storesEveryProxyRequestEvent() {
		return events, nil
	}
	return a.observabilityProblemSamples.plan(events)
}

func (l *observabilityProblemSampleLimiter) plan(events []db.InsertProxyRequestEventAtParams) ([]db.InsertProxyRequestEventAtParams, *observabilityProblemSamplePlan) {
	var rows []db.InsertProxyRequestEventAtParams
	var plan *observabilityProblemSamplePlan
	var counts map[observabilityProblemSampleKey]int
	keys := 0
	for _, event := range events {
		if !proxyRequestEventIsProblem(event) {
			continue
		}
		if plan == nil {
			plan = &observabilityProblemSamplePlan{admitted: make(map[observabilityProblemSampleKey]int)}
			plan.windowStart, counts = l.window()
			keys = len(counts)
		}
		key := observabilityProblemSampleKey{routeID: event.RouteID.Int64, statusCode: event.StatusCode, errorKind: event.ErrorKind}
		_, counted := counts[key]
		_, admitted := plan.admitted[key]
		if !counted && !admitted {
			if keys >= observabilityProblemSampleKeysPerWindow {
				key = observabilityProblemSampleKey{overflow: true}
			} else {
				keys++
			}
		}
		if counts[key]+plan.admitted[key] >= observabilityProblemSamplesPerKey {
			continue
		}
		plan.admitted[key]++
		rows = append(rows, event)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return rows, plan
}

// window returns the current window and a snapshot of its counts, which are
// empty when the previous window has ended.
func (l *observabilityProblemSampleLimiter) window() (time.Time, map[observabilityProblemSampleKey]int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.currentTime()
	if l.windowStart.IsZero() || now.Before(l.windowStart) || now.Sub(l.windowStart) >= observabilityProblemSampleWindow {
		return now, nil
	}
	counts := make(map[observabilityProblemSampleKey]int, len(l.counts))
	for key, count := range l.counts {
		counts[key] = count
	}
	return l.windowStart, counts
}

func (l *observabilityProblemSampleLimiter) apply(plan *observabilityProblemSamplePlan) {
	if plan == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !plan.windowStart.Equal(l.windowStart) {
		if plan.windowStart.Before(l.windowStart) {
			return
		}
		l.windowStart = plan.windowStart
		l.counts = nil
	}
	if l.counts == nil {
		l.counts = make(map[observabilityProblemSampleKey]int, len(plan.admitted))
	}
	for key, count := range plan.admitted {
		l.counts[key] += count
	}
}

func (l *observabilityProblemSampleLimiter) currentTime() time.Time {
	if l.now != nil {
		return l.now()
	}
	return time.Now()
}
