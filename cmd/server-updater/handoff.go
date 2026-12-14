//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	pb "p2pstream/gen/proto/p2pstream/v1"
	"p2pstream/internal/releaseversion"
)

// The active server is already committed and accepting writes. Only the
// updater image can change in this transaction.
type handoff struct {
	Started   time.Time
	Name      string
	Previous  deployment
	Attempted bool
	Restores  int
}

func updaterIdentity() (deployment, error) {
	var d deployment
	host, err := os.Hostname()
	if err != nil {
		return d, err
	}
	raw, err := docker("inspect", "--type", "container", "-f", `{{.Image}} {{.Config.Image}} {{index .Config.Labels "org.opencontainers.image.version"}} {{index .Config.Labels "com.docker.compose.service"}}`, host)
	if err != nil {
		return d, err
	}
	fields := strings.Fields(raw)
	if len(fields) != 4 || fields[3] != "server-updater" || !releaseversion.Valid(fields[2]) {
		return d, errors.New("cannot establish updater identity")
	}
	d.Version = fields[2]
	if strings.HasPrefix(fields[1], registry+"@sha256:") {
		d.Image = fields[1]
		return d, nil
	}
	refs, err := docker("image", "inspect", "-f", `{{range .RepoDigests}}{{println .}}{{end}}`, fields[0])
	if err != nil {
		return d, err
	}
	for _, ref := range strings.Fields(refs) {
		if strings.HasPrefix(ref, registry+"@sha256:") {
			d.Image = ref
			return d, nil
		}
	}
	return d, errors.New("cannot pin running updater digest")
}

func (s *state) prepareHandoff() {
	s.UpdaterWarning = ""
	s.Repair = nil
	if s.running.Image == "" || s.running.Image == s.Active.Image {
		return
	}
	s.Handoff = &handoff{Started: time.Now(), Name: "p2pstream-replace-" + uuid.NewString(), Previous: s.running}
}

const helperLabel = "p2pstream.updater.helper="

// A unique Docker name makes re-entry after a crash idempotent. The helper
// inherits the three mounts, never the old updater's process lifetime.
func (s *state) ensureHelper() error {
	h := s.Handoff
	if h == nil {
		return nil
	}
	label := helperLabel + os.Getenv("COMPOSE_PROJECT_NAME")
	existing, err := docker("ps", "-a", "--filter", "label="+label, "--filter", "name=^/"+h.Name+"$", "--format", "{{.State}}")
	if err != nil {
		return err
	}
	latest, err := load()
	if err != nil {
		return err
	}
	if latest.Handoff == nil || latest.Handoff.Name != h.Name {
		return nil
	}
	if h.Started.IsZero() {
		// Journals from older releases did not record the handoff start.
		if info, e := os.Stat(stateFile); e == nil {
			h.Started = info.ModTime()
		}
	}
	if !h.Started.IsZero() && time.Since(h.Started) > 3*h.limit(s.Policy) && s.running.Image != "" {
		if existing != "" {
			if _, err = docker("rm", "-f", h.Name); err != nil {
				return err
			}
		}
		latest, err = load()
		if err != nil || latest.Handoff == nil || latest.Handoff.Name != h.Name {
			return err
		}
		if err = latest.requireRepair(latest.Handoff, s.running); err != nil {
			return err
		}
		*s = *latest
		return nil
	}
	if existing != "" {
		if existing == "running" && h.overdue(s.Policy) {
			started, e := docker("inspect", "-f", "{{.State.StartedAt}}", h.Name)
			t, e2 := time.Parse(time.RFC3339Nano, started)
			if e == nil && e2 == nil && time.Since(t) > h.limit(s.Policy) {
				_, err = docker("restart", "-t", "5", h.Name)
			}
		}
		if existing == "created" || existing == "exited" {
			_, err = docker("start", h.Name)
		}
		return err
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	_, err = docker("run", "-d", "--pull", "never", "--label", label, "--name", h.Name, "--restart", "unless-stopped",
		"--network", "none", "--read-only", "--cap-drop", "ALL", "--cap-add", "DAC_OVERRIDE",
		"--security-opt", "no-new-privileges", "--user", "0:65532", "--workdir", "/deployment",
		"--tmpfs", "/tmp:rw,nosuid,nodev,mode=1777", "--tmpfs", "/data:rw,nosuid,nodev,noexec",
		"--volumes-from", host, "-e", "COMPOSE_PROJECT_NAME", "-e", "HOME=/tmp", "-e", "DOCKER_CONFIG=/tmp/docker",
		"--entrypoint", "/app/p2pstream-server-updater", h.Previous.Image, "replace", h.Name)
	if err == nil {
		return nil
	}
	// A lost docker run response does not imply the helper failed to start.
	if running, e := docker("inspect", "-f", "{{.State.Running}}", h.Name); e == nil && running == "true" {
		return nil
	}
	return err
}

const repairConfig = dir + "/repair.yaml"

// Only the helper writes during replacement. A controller taking over
// after the hard deadline first fences that helper and reloads the journal.
func (s *state) requireRepair(h *handoff, working deployment) error {
	s.Repair = h
	s.Handoff = nil
	s.Active.UpdaterImage = working.Image
	s.UpdaterWarning = "Updater recovery stopped after repeated failures. Check Docker storage and Compose settings, then retry the updater."
	s.record(s.Active.Version, "Updater repair required", s.UpdaterWarning, time.Now())
	if err := write(override, s.Active.config()); err != nil {
		return err
	}
	return s.save()
}

func runHelper(name string) error {
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	actual, err := docker("inspect", "--type", "container", "-f", "{{.Name}}", host)
	if err != nil || actual != "/"+name || !strings.HasPrefix(name, "p2pstream-replace-") {
		return errors.New("unexpected helper identity")
	}
	s, err := load()
	if err != nil {
		return err
	}
	if h := s.Handoff; h != nil && h.Name == name {
		if err := s.replaceUpdater(); err != nil {
			return err
		}
	}
	// Restart across a Docker daemon restart until the result is durable.
	// Remove only this helper. Docker terminates its process during removal.
	_, err = docker("rm", "-fv", host)
	return err
}

func (s *state) replaceUpdater() error {
	start := time.Now()
	h := s.Handoff
	var failure error
	interrupted := h.Attempted
	if !h.Attempted {
		// If the helper is interrupted after this point, recover conservatively.
		h.Attempted = true
		if err := s.save(); err != nil {
			return err
		}
		failure = s.switchUpdater(s.Active)
	} else {
		failure = errors.New("replacement interrupted")
	}
	if failure != nil {
		log.Print(failure)
		if h.Restores >= 3 {
			return s.requireRepair(h, h.Previous)
		}
		h.Restores++
		if err := s.save(); err != nil {
			return err
		}
		if err := s.switchUpdater(h.Previous); err != nil {
			if h.Restores >= 3 {
				return s.requireRepair(h, h.Previous)
			}
			return fmt.Errorf("restore previous updater: %w", err)
		}
		reason := "Updater replacement failed."
		if interrupted {
			reason = "Updater replacement was interrupted."
		}
		s.UpdaterWarning = reason + " Restored " + h.Previous.Version + ". The server is still running " + s.Active.Version + "."
		s.record(s.Active.Version, "Updater rolled back", s.UpdaterWarning, start)
	} else {
		s.UpdaterWarning = ""
		s.record(s.Active.Version, "Updater updated", "Server and updater verified", start)
	}
	s.Handoff = nil
	// The controller retires the frozen inputs after observing this durable result.
	return s.save()
}

func (s *state) switchUpdater(target deployment) error {
	// Two switches (forward and rollback) must fit the watchdog's two
	// minutes of Docker overhead, in addition to the two readiness windows.
	deadline := time.Now().Add(45 * time.Second)
	if err := target.checkImageBefore(deadline); err != nil {
		return err
	}
	if err := target.checkSchemaBefore(deadline); err != nil {
		return err
	}
	s.Active.UpdaterImage = target.Image
	if err := write(override, s.Active.config()); err != nil {
		return err
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	if _, err := hostComposeBefore(deadline, host,
		"up", "-d", "--no-deps", "--pull", "never", "server-updater"); err != nil {
		return err
	}
	return s.awaitUpdater(target, readinessDeadline(s.Policy.TimeoutSeconds))
}

func (target deployment) updaterProcess(deadline time.Time) (candidateProcess, bool) {
	id, err := composeTimeout(time.Until(deadline), "ps", "-q", "server-updater")
	if err != nil || id == "" || strings.Contains(id, "\n") {
		return candidateProcess{}, false
	}
	raw, err := dockerTimeout(time.Until(deadline), "inspect", "-f", "{{if .State.Running}}{{.Config.Image}} {{.State.StartedAt}}{{end}}", id)
	image, started, _ := strings.Cut(raw, " ")
	return candidateProcess{id, started}, err == nil && image == target.Image && started != ""
}

func (s *state) awaitUpdater(target deployment, deadline time.Time) error {
	var last candidateProcess
	successes := 0
	for ; time.Now().Before(deadline); time.Sleep(min(time.Second, time.Until(deadline))) {
		before, ok := target.updaterProcess(deadline)
		if !ok || !s.probeUpdater(target.Version, deadline) {
			successes = 0
			continue
		}
		after, ok := target.updaterProcess(deadline)
		if !ok || before != after || !time.Now().Before(deadline) {
			successes = 0
			continue
		}
		if last != after {
			successes = 0
		}
		last = after
		successes++
		if successes == 3 {
			return nil
		}
	}
	return errors.New("updater failed readiness checks")
}

func (s *state) probeUpdater(version string, deadline time.Time) bool {
	timeout := min(2*time.Second, time.Until(deadline))
	if timeout <= 0 {
		return false
	}
	client := http.Client{Timeout: timeout, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socketDir+"/control.sock")
	}}}
	body, _ := proto.Marshal(&pb.ServerUpdatesRequest{Action: "readiness"})
	res, err := client.Post("http://localhost/control", "application/octet-stream", bytes.NewReader(body))
	if err != nil {
		return false
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	var v pb.ServerUpdatesResponse
	return err == nil && len(raw) <= maxResponse && res.StatusCode == 200 && proto.Unmarshal(raw, &v) == nil && v.Busy && v.UpdaterVersion == version && v.Current == s.Active.Version && v.Revision == strconv.FormatUint(s.Revision, 10) && proto.Equal(v.Policy, s.Policy)
}

func (h *handoff) limit(p *policy) time.Duration {
	return 2*time.Duration(p.TimeoutSeconds)*time.Second + 2*time.Minute
}

func (h *handoff) overdue(p *policy) bool { return time.Since(h.Started) > h.limit(p) }

func (c *controller) watchHelper() {
	c.mu.Lock()
	waiting := c.waiting
	c.mu.Unlock()
	if !waiting {
		return
	}
	s, err := load()
	if err == nil && s.Handoff != nil {
		s.running = c.self
		err = s.ensureHelper()
	}
	if err != nil {
		log.Print("helper recovery: ", err)
	}
}
