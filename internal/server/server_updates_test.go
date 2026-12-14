package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "p2pstream/gen/proto/p2pstream/v1"
	"p2pstream/internal/buildinfo"
)

func TestServerUpdatesRequireAdminBeforeHostAccess(t *testing.T) {
	a := new(App)
	_, err := a.ServerUpdates(t.Context(), connect.NewRequest(&pb.ServerUpdatesRequest{Action: "install"}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatal(err)
	}
	if _, ok := allowedEnvironmentProxyMethods["ServerUpdates"]; ok {
		t.Fatal("host actions must stay local")
	}
}

func TestUpdateGateBlocksTraffic(t *testing.T) {
	a := new(App)
	a.updateHeld.Store(true)
	handler := a.UpdateGate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, h := range []http.Handler{handler, a.publicProxyHandler(1)} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
		if w.Code != 503 {
			t.Fatal(w.Code)
		}
	}
	a.updateHeld.Store(false)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/_server_update_ready", nil))
	if w.Code != 404 {
		t.Fatal("external health endpoint", w.Code)
	}
	w = httptest.NewRecorder()
	probe := httptest.NewRequest("GET", "/_server_update_ready", nil)
	probe.RemoteAddr = "127.0.0.1:8081"
	handler.ServeHTTP(w, probe)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("X-Server-Version") != buildinfo.Version {
		t.Fatal("local probe could not identify an unhealthy server")
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
}

func TestOriginalServerRequiresUnmanagedControlVolume(t *testing.T) {
	dir := t.TempDir()
	for _, marker := range []string{"absent", "", "managed"} {
		if marker != "absent" {
			if err := os.WriteFile(dir+"/committed", []byte(marker), 0644); err != nil {
				t.Fatal(err)
			}
		}
		a := new(App)
		if err := a.initUpdateGate(t.Context(), dir, ""); err != nil {
			t.Fatal(err)
		}
		if a.updateHeld.Load() != (marker != "absent") {
			t.Fatalf("unexpected gate for marker %q", marker)
		}
	}
}

func TestCandidateRequiresMatchingCommit(t *testing.T) {
	dir := t.TempDir()
	a := new(App)
	if err := a.initUpdateGate(t.Context(), dir, "candidate"); err != nil {
		t.Fatal(err)
	}
	if !a.updateHeld.Load() {
		t.Fatal("missing control volume admitted writes")
	}
	put := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(dir+"/"+path, []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	put("committed", "previous")
	time.Sleep(350 * time.Millisecond)
	if !a.updateHeld.Load() {
		t.Fatal("stale authorization")
	}
	put("hold", "")
	put("committed", "candidate")
	time.Sleep(350 * time.Millisecond)
	if !a.updateHeld.Load() {
		t.Fatal("opened before gate release")
	}
	if err := os.Remove(dir + "/hold"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(25 * time.Millisecond) {
		if !a.updateHeld.Load() {
			return
		}
	}
	t.Fatal("commit did not release server")
}

func TestUpdateReservation(t *testing.T) {
	a := new(App)
	dir := t.TempDir()
	end, err := a.beginUpdateOperation(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !a.updateConflict(t.Context()) {
		t.Fatal("in-flight operation invisible to final probe")
	}
	path := dir + "/reservation"
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	end()
	if _, err := a.beginUpdateOperation(dir); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatal("accepted operation during reservation", err)
	}
	past := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	end, err = a.beginUpdateOperation(dir)
	if err != nil {
		t.Fatal("stale reservation blocked operation", err)
	}
	end()
}

func TestTargetChecksWaitForUpdateCommit(t *testing.T) {
	seen := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case seen <- struct{}{}:
		default:
		}
	}))
	defer srv.Close()
	snap := testHealthSnapshot(testHealthTarget(t, 1, publicRouteTargetTransportDirect, srv.URL))
	a := &App{TargetHealth: newPublicRouteTargetHealthMonitor(), proxyServiceActive: true, publicSnapshot: snap}
	dir := t.TempDir()
	if err := a.initUpdateGate(t.Context(), dir, "candidate"); err != nil {
		t.Fatal(err)
	}
	a.TargetHealth.reconcile(a, snap, true)
	defer a.TargetHealth.reconcile(nil, nil, false)
	select {
	case <-seen:
		t.Fatal("candidate contacted target before commit")
	case <-time.After(300 * time.Millisecond):
	}
	if err := os.WriteFile(dir+"/committed", []byte("candidate"), 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-seen:
	case <-time.After(3 * time.Second):
		t.Fatal("target checks did not resume")
	}
}

func TestUpdateGateRevalidatesRestartDuringCommit(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"hold", "committed"} {
		if err := os.WriteFile(dir+"/"+name, []byte("candidate"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	start := func(active bool) *App {
		t.Helper()
		a := &App{DB: newServerTestDB(t), proxyServiceActive: active}
		if err := a.initUpdateGate(t.Context(), dir, "candidate"); err != nil {
			t.Fatal(err)
		}
		if !a.updateHeld.Load() {
			t.Fatal("inherited a previous process's readiness")
		}
		return a
	}
	wait := func(a *App) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(25 * time.Millisecond) {
			if !a.updateHeld.Load() {
				return
			}
		}
		t.Fatal("locally ready process never opened the gate")
	}
	approve := func(a *App) {
		t.Helper()
		if err := os.WriteFile(dir+"/hold", []byte("candidate\n"+a.updateProcess), 0644); err != nil {
			t.Fatal(err)
		}
	}
	first := start(true)
	approve(first)
	wait(first)
	restarted := start(true)
	if restarted.updateProcess == first.updateProcess {
		t.Fatal("restart reused process ID")
	}
	// Local readiness alone was sufficient to inherit access after 750ms.
	time.Sleep(time.Second)
	if !restarted.updateHeld.Load() {
		t.Fatal("healthy replacement inherited a previous process's approval")
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/_server_update_ready", nil)
	r.RemoteAddr = "127.0.0.1:8081"
	restarted.UpdateGate(nil).ServeHTTP(w, r)
	if w.Code != 204 || w.Header().Get("X-Update-Process") != restarted.updateProcess || w.Header().Get("X-Update-Held") != "true" {
		t.Fatal("probe did not identify held replacement", w.Code, w.Header())
	}
	approve(restarted)
	wait(restarted)
	// A process starting as verification ends must not admit writes
	// with a broken database or listeners, even after hold removal.
	late := start(false)
	if err := os.Remove(dir + "/hold"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if !late.updateHeld.Load() {
		t.Fatal("unready replacement admitted writes")
	}
	late.proxyMu.Lock()
	late.proxyServiceActive = true
	late.proxyMu.Unlock()
	time.Sleep(600 * time.Millisecond)
	if !late.updateHeld.Load() {
		t.Fatal("hold removal approved the wrong process")
	}
	normal := &App{DB: newServerTestDB(t), proxyServiceActive: true}
	if err := normal.initUpdateGate(t.Context(), dir, "candidate"); err != nil || normal.updateHeld.Load() {
		t.Fatal("normal restart after completed verification was blocked", err)
	}
	approve(late)
	wait(late)
}
