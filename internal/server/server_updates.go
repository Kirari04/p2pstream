package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	pb "p2pstream/gen/proto/p2pstream/v1"
	"p2pstream/internal/buildinfo"
)

const updaterDir = "/run/p2pstream-updates"

func (a *App) ServerUpdates(ctx context.Context, req *connect.Request[pb.ServerUpdatesRequest]) (*connect.Response[pb.ServerUpdatesResponse], error) {
	if _, err := a.requireAdmin(ctx, req.Header()); err != nil {
		return nil, err
	}
	data, err := proto.Marshal(req.Msg)
	if err != nil || len(data) > 8192 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid updater request"))
	}
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", updaterDir+"/control.sock")
	}}
	client := http.Client{Transport: transport, Timeout: 4 * time.Second}
	request, err := http.NewRequestWithContext(ctx, "POST", "http://localhost/control", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	res, err := client.Do(request)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("Updater unavailable. Check the server-updater Compose service and its control volume."))
	}
	defer res.Body.Close()
	const maxResponse = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if len(raw) > maxResponse {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("updater response exceeds 64 KiB"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if res.StatusCode != 200 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New(string(raw)))
	}
	status := new(pb.ServerUpdatesResponse)
	if err = proto.Unmarshal(raw, status); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(status), nil
}

// A managed candidate must see its own durable commit. An empty or
// incorrectly mounted control volume must never authorize writes.
func (a *App) InitUpdateGate(ctx context.Context) error {
	return a.initUpdateGate(ctx, updaterDir, os.Getenv("P2PSTREAM_UPDATE_TRANSACTION"))
}

func (a *App) initUpdateGate(ctx context.Context, dir, transaction string) error {
	// A container ID and the transaction survive Docker restarts. An approval
	// issued to the previous server process must never unlock its replacement.
	a.updateProcess = uuid.NewString()
	sawHold := false
	authorized := func() (bool, error) {
		data, err := os.ReadFile(dir + "/committed")
		if errors.Is(err, os.ErrNotExist) {
			if transaction != "" {
				return false, nil
			}
		} else if err != nil || transaction == "" || string(data) != transaction {
			return false, err
		}
		// Read the hold last. The updater publishes it before the commit
		// marker and removes it only after live verification finishes.
		hold, err := os.ReadFile(dir + "/hold")
		if errors.Is(err, os.ErrNotExist) {
			if !sawHold {
				return true, nil
			}
			// Verification completed as this process started. Still require
			// its own database and listeners to be ready before serving.
		} else {
			tx, approved, _ := strings.Cut(string(hold), "\n")
			if err != nil || transaction == "" || tx != transaction {
				return false, err
			}
			sawHold = true
			if approved != a.updateProcess {
				return false, nil
			}
		}
		probe, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		return a.localUpdateReady(probe), nil
	}
	if ok, err := authorized(); ok || err != nil {
		return err
	}
	a.updateHeld.Store(true)
	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if ok, err := authorized(); err == nil && ok {
					a.updateHeld.Store(false)
					a.resumeTargetChecks()
					return
				}
			}
		}
	}()
	return nil
}

func (a *App) localUpdateReady(ctx context.Context) bool {
	a.proxyMu.Lock()
	active := a.proxyServiceActive
	status := a.proxyStatusLocked()
	a.proxyMu.Unlock()
	if !active || status.LastError != "" || a.DB.PingContext(ctx) != nil {
		return false
	}
	for _, l := range status.Listeners {
		if !l.Disabled && l.State != pb.ProxyState_PROXY_STATE_RUNNING {
			return false
		}
	}
	return true
}

func (a *App) UpdateGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_server_update_ready" {
			host, _, _ := net.SplitHostPort(r.RemoteAddr)
			if !net.ParseIP(host).IsLoopback() {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("X-Server-Version", buildinfo.Version)
			w.Header().Set("X-Update-Process", a.updateProcess)
			if !a.localUpdateReady(r.Context()) {
				w.WriteHeader(503)
				return
			}
			if a.updateHeld.Load() {
				w.Header().Set("X-Update-Held", "true")
			} else if a.updateConflict(r.Context()) {
				w.Header().Set("X-Update-Conflict", "true")
			}
			w.WriteHeader(204)
			return
		}
		if a.updateHeld.Load() {
			w.WriteHeader(503)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Start monitors for the current snapshot only. The proxy may have stopped
// or reloaded while the candidate was waiting for its durable commit.
func (a *App) resumeTargetChecks() {
	if a.TargetHealth == nil {
		return
	}
	a.publicConfigRefreshMu.Lock()
	defer a.publicConfigRefreshMu.Unlock()
	a.proxyMu.Lock()
	defer a.proxyMu.Unlock()
	if a.proxyServiceActive {
		a.TargetHealth.reconcile(a, a.publicSnapshot, true)
	}
}

// Hold the read lock for the entire mutation. The updater publishes a short
// reservation before the final readiness probe, which takes the write lock.
// An operation either observes the reservation or is visible to that probe.
func (a *App) beginUpdateOperation(dir string) (func(), error) {
	a.updateOperations.RLock()
	info, err := os.Stat(dir + "/reservation")
	if (err == nil && time.Since(info.ModTime()) < 90*time.Second) || (err != nil && !os.IsNotExist(err)) {
		a.updateOperations.RUnlock()
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("server maintenance is starting. Retry after the update"))
	}
	return a.updateOperations.RUnlock, nil
}

// Leave a running installation alone while credentials or agent versions
// are changing. This is separate from candidate readiness and recovery.
func (a *App) updateConflict(ctx context.Context) bool {
	if !a.updateOperations.TryLock() {
		return true
	}
	defer a.updateOperations.Unlock()
	if m := a.ManagementTLS; m != nil {
		m.mu.RLock()
		rotating := m.state.Phase != "idle"
		m.mu.RUnlock()
		if rotating {
			return true
		}
	}
	var busy bool
	err := a.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM agent_update_campaigns WHERE state IN ('running','paused'))
 OR EXISTS(SELECT 1 FROM agent_update_assignments WHERE desired_action='rollback' OR cordoned=1)`).Scan(&busy)
	return err != nil || busy
}

// AfterUpdateGate delays background writes and external work until commit.
func (a *App) AfterUpdateGate(ctx context.Context, start func()) {
	if !a.updateHeld.Load() {
		if ctx.Err() == nil {
			start()
		}
		return
	}
	go func() {
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for a.updateHeld.Load() {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
		if ctx.Err() == nil {
			start()
		}
	}()
}
