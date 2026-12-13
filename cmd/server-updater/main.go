//go:build linux

// The updater runs in the standard Compose deployment. Only the
// bounded management protocol is exposed to the server container.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"syscall"
	"time"

	"google.golang.org/protobuf/proto"
	pb "p2pstream/gen/proto/p2pstream/v1"
)

type controller struct {
	mu          sync.Mutex
	view        *pb.ServerUpdatesResponse
	self        deployment
	waiting     bool
	last        time.Time
	wasOpen     bool
	lastCleanup time.Time
}

func (c *controller) request(q *pb.ServerUpdatesRequest) (*pb.ServerUpdatesResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// During replacement the helper is the sole writer. Both old and new
	// controllers serve status only, until its final atomic state write.
	if c.waiting {
		s, err := load()
		if err != nil {
			return nil, err
		}
		c.view = s.snapshot()
		c.waiting = s.Handoff != nil
		if !c.waiting {
			cleanupTransaction()
		}
	}
	v := c.view
	v.UpdaterVersion = c.self.Version
	if q.Action == "status" || q.Action == "readiness" {
		return response(v, q), nil
	}
	if v.RecoveryRequired {
		return nil, errors.New("server recovery required. Repair the server and restart the updater or use emergency restore")
	}
	if v.Busy {
		return nil, errors.New("updater is busy")
	}
	if q.Action != "auto" && q.Revision != v.Revision {
		return nil, errors.New("settings changed; reload before continuing")
	}
	if v.RepairRequired && (q.Action == "install" || q.Action == "restore") {
		return nil, errors.New("repair updater before changing the server")
	}
	switch q.Action {
	case "clear-failure":
		s, err := load()
		if err != nil {
			return nil, err
		}
		if s.Failures[q.Target] == nil {
			return nil, errors.New("release is no longer quarantined")
		}
		s.clearFailure(q.Target)
		s.record(q.Target, "Quarantine cleared", "Eligible for automatic selection", time.Now())
		if err = s.save(); err != nil {
			return nil, err
		}
		c.view = s.snapshot()
		c.view.UpdaterVersion = c.self.Version
		return response(c.view, q), nil
	case "save":
		if err := validate(q.Policy); err != nil {
			return nil, err
		}
		s, err := load()
		if err != nil {
			return nil, err
		}
		s.Policy = q.Policy
		s.StagedImage = ""
		s.RetryAt = ""
		s.Revision++
		s.Status = "Settings saved"
		s.Available = ""
		if err = s.save(); err != nil {
			return nil, err
		}
		c.view = s.snapshot()
		c.view.UpdaterVersion = c.self.Version
		c.last = time.Time{}
		return response(c.view, q), nil
	case "retry-updater":
		if v.UpdaterWarning == "" || q.Target != v.Current {
			return nil, errors.New("no pending updater repair")
		}
	case "check":
	case "auto":
		if !v.Policy.Enabled || v.RepairRequired {
			return nil, nil
		}
		pause, _ := time.Parse(time.RFC3339, v.Policy.PausedUntil)
		if time.Now().Before(pause) {
			return nil, nil
		}
		retry, _ := time.Parse(time.RFC3339, v.RetryAt)
		if time.Now().Before(retry) {
			return nil, nil
		}
		open := allowed(v.Policy, time.Now())
		entering := open && !c.wasOpen
		c.wasOpen = open
		if !entering && time.Since(c.last) < 15*time.Minute {
			return nil, nil
		}
		c.last = time.Now()
	case "install":
		if q.Target == "" || q.Target != v.Available {
			return nil, errors.New("check for updates first")
		}
	case "restore":
		if q.Target == "" {
			return nil, errors.New("choose a backup")
		}
	default:
		return nil, errors.New("unknown action")
	}
	v.Busy = true
	v.Status = map[string]string{"auto": "Checking automatic updates", "check": "Checking releases", "install": "Preparing update", "restore": "Preparing restore", "retry-updater": "Retrying updater replacement"}[q.Action]
	go c.worker(q.Action, q.Target)
	return response(v, q), nil
}

func (c *controller) worker(action, target string) { c.runWorker(action, target, false) }

func (c *controller) runWorker(action, target string, emergency bool) *pb.ServerUpdatesResponse {
	s, err := load()
	if err != nil {
		log.Fatal(err)
	}
	s.running = c.self
	s.emergency = emergency
	s.progress = func(msg string) { c.mu.Lock(); defer c.mu.Unlock(); c.view.Status = msg; c.view.Disk = s.Disk }
	if action == "auto" || action == "install" || action == "restore" {
		s.RetryAt = ""
		s.LastError = ""
	}
	start := time.Now()
	if err = s.run(action, target); err != nil {
		disk, readErr := load()
		if readErr != nil || disk.Pending != nil || disk.Active != s.Active || s.Pending != nil || disk.CommitPhase != "" || s.CommitPhase != "" {
			log.Fatal("recovery required: ", err)
		}
		log.Print(err)
		s.Status = err.Error()
		if action != "check" {
			s.failed(s.Status)
		}
		if action == "install" || action == "restore" || action == "auto" {
			version := s.attempted
			if version == "" && action == "install" {
				version = target
			}
			if version == "" {
				version = s.Active.Version
			}
			s.record(version, "Failed", err.Error(), start)
		}
	}
	if err = s.save(); err != nil {
		log.Fatal(err)
	}
	if err := s.cleanImages(); err != nil {
		log.Fatal(err)
	}
	if err := s.ensureHelper(); err != nil {
		log.Print("helper launch will retry: ", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waiting = s.Handoff != nil
	c.view = s.snapshot()
	return proto.CloneOf(c.view)
}

func (c *controller) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var q pb.ServerUpdatesRequest
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
	if r.Method != "POST" || r.URL.Path != "/control" || err != nil || proto.Unmarshal(body, &q) != nil || q.Action == "auto" {
		http.Error(w, "invalid request", 400)
		return
	}
	result, err := c.request(&q)
	if err != nil {
		http.Error(w, err.Error(), 409)
		return
	}
	if q.Action != "readiness" && result.Policy.Enabled && len(result.Policy.Windows) > 0 {
		result.NextWindow = nextWindow(result.Policy, time.Now())
	}
	data, err := proto.Marshal(result)
	if err != nil || len(data) > maxResponse {
		http.Error(w, "invalid response", 500)
		return
	}
	// Policy fields can contain administrator input. Keep the protobuf
	// response binary and prevent clients from inferring a document type.
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", `attachment; filename="status.pb"`)
	// This POST returns a complete RPC result. Conditional and range headers
	// must never turn a completed action into a partial or failed response.
	http.ServeContent(w, &http.Request{Method: r.Method}, "status.pb", time.Time{}, bytes.NewReader(data))
}

func (s *state) adopt(current deployment) {
	// Only a pristine floating policy follows the deployment's channel.
	// A saved policy or an existing pin always needs an explicit change.
	if current.exactReference() || (s.Revision == 1 && s.Policy.Pin == "") {
		s.Policy.Channel = current.channel()
	}
	if current.exactReference() {
		s.Policy.Pin = current.Version
	}
	s.Active = current
	s.Available, s.Checked = "", ""
	s.Status = "Detected manual Compose upgrade"
	s.Revision++
}

func (s *state) ownsTransaction() bool {
	return s.Pending != nil || s.CommitPhase != "" || s.Handoff != nil
}

func serve() error {
	self, err := updaterIdentity()
	if err != nil {
		return err
	}
	_, statErr := os.Stat(stateFile)
	fresh := os.IsNotExist(statErr)
	if fresh {
		cleanupTransaction()
		if err := bootstrap(); err != nil {
			return err
		}
	}
	s, err := load()
	if err != nil {
		return err
	}
	// A crash can leave only part of the frozen Compose inputs on disk.
	// Retire those before any discovery, unless recovery still needs them.
	if !s.ownsTransaction() {
		cleanupTransaction()
	}
	// A manual Compose upgrade can change the channel tag before the first
	// managed activation. Never adopt another container during recovery.
	if !fresh && !s.ownsTransaction() && isOriginal(s.Active.Volume) {
		if _, err := os.Stat(override); os.IsNotExist(err) {
			current, err := discover(true)
			if err != nil {
				return err
			}
			if current != s.Active {
				s.adopt(current)
				if err := s.save(); err != nil {
					return err
				}
			}
		}
	}
	s.running = self
	os.Remove(socketDir + "/reservation")
	if err = s.recover("Interrupted update", time.Now()); err != nil {
		return err
	}
	if err = s.finishCommit(); err != nil {
		return err
	}
	if s.Handoff == nil {
		cleanupTransaction()
		if err = s.drainCleanup(); err != nil {
			return err
		}
	}
	path := socketDir + "/control.sock"
	if err = os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err = os.Chown(path, -1, os.Getgid()); err != nil {
		return err
	}
	if err = os.Chmod(path, 0660); err != nil {
		return err
	}
	if err := s.ensureHelper(); err != nil {
		log.Print("helper launch will retry: ", err)
	}
	c := &controller{view: s.snapshot(), self: self, waiting: s.Handoff != nil}
	private, err := c.listenRecovery()
	if err != nil {
		return err
	}
	defer private.Close()
	go func() {
		for {
			_, _ = c.request(&pb.ServerUpdatesRequest{Action: "auto"})
			c.watchHelper()
			c.retryCleanup()
			time.Sleep(20 * time.Second)
		}
	}()
	server := http.Server{Handler: c, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 4096}
	return server.Serve(listener)
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "replace" {
		if err := runHelper(os.Args[2]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "restore" && os.Args[3] == "--confirm" {
		if err := requestRestore(os.Args[2]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) != 2 {
		log.Fatal("usage: p2pstream-server-updater serve|status|restore <backup timestamp> --confirm")
	}
	lock, err := os.Open(".")
	if err != nil {
		log.Fatal(err)
	}
	defer lock.Close()
	if os.Args[1] == "status" {
		data, err := os.ReadFile(stateFile)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(string(data))
		return
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		log.Fatal("another updater is active")
	}
	switch os.Args[1] {
	case "serve":
		err = serve()
	default:
		err = errors.New("expected serve or status")
	}
	if err != nil {
		log.Fatal(err)
	}
}

// Reserve the same single writer slot used by updates, including when
// automatic installations are disabled.
func (c *controller) retryCleanup() {
	c.mu.Lock()
	if c.waiting || c.view.Busy || len(c.view.PendingCleanup) == 0 && c.view.PendingImages == 0 || time.Since(c.lastCleanup) < 5*time.Minute {
		c.mu.Unlock()
		return
	}
	c.lastCleanup = time.Now()
	c.view.Busy = true
	c.mu.Unlock()
	s, err := load()
	if err == nil {
		s.running = c.self
		err = s.drainCleanup()
	}
	if err != nil {
		log.Print(err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		c.view = s.snapshot()
	} else {
		c.view.Busy = false
	}
}
