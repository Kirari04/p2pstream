//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
)

const (
	recoveryConfig = dir + "/rollback.yaml"
	frozenBase     = dir + "/base.yaml"
	frozenEnv      = dir + "/environment"
	reserve        = dir + "/reserve"
)

func cleanupTransaction() {
	for _, p := range []string{reserve, socketDir + "/reserve", recoveryConfig, frozenBase, frozenEnv} {
		os.Remove(p)
	}
}

// Use the same files for the comparison, activation and any crash recovery.
// The environment may contain credentials. Keep it private and short-lived.
func (d deployment) prepare(offline bool) error {
	base, err := os.ReadFile("compose.yaml")
	if err != nil {
		return err
	}
	env, err := os.ReadFile(".env")
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err = write(frozenBase, base); err != nil {
		return err
	}
	if err = write(frozenEnv, env); err != nil {
		return err
	}
	expected, err := compose("config", "--hash", "p2pstream")
	if err != nil {
		return err
	}
	id, err := serverID(offline)
	if err != nil {
		return err
	}
	actual, err := docker("inspect", "-f", `{{index .Config.Labels "com.docker.compose.config-hash"}}`, id)
	if err != nil || len(actual) != 64 || expected != "p2pstream "+actual {
		return errors.New("Compose settings differ from the running server. Persist shell settings in .env and recreate the service with a compatible Compose version")
	}
	var fs syscall.Statfs_t
	if err = syscall.Statfs(".", &fs); err != nil {
		return err
	}
	if fs.Bavail*uint64(fs.Bsize) < 32<<20 {
		return errors.New("need 32 MiB free in the deployment directory")
	}
	if err = write(reserve, make([]byte, 16<<20)); err != nil {
		return err
	}
	return write(recoveryConfig, d.config())
}

func (d deployment) restoreService() error {
	os.Remove(reserve)
	raw, err := os.ReadFile(recoveryConfig)
	if os.IsNotExist(err) {
		// Also recover journals written before rollback files were introduced.
		raw, err = os.ReadFile(override)
		if err != nil || string(raw) != string(d.config()) {
			return d.up()
		}
	} else {
		if err != nil || string(raw) != string(d.config()) {
			return errors.New("invalid rollback configuration")
		}
		if err = os.Rename(recoveryConfig, override); err != nil {
			return err
		}
		if err = syncDir("."); err != nil {
			return err
		}
	}
	return d.startService()
}

func (d deployment) startService() error {
	if _, err := docker("volume", "inspect", d.Volume); err != nil {
		return err
	}
	_, err := compose("up", "-d", "--no-deps", "--pull", "never", "p2pstream")
	return err
}

func (d deployment) channel() string {
	if validTag(d.Version, "staging") {
		return "staging"
	}
	return "stable"
}

func (d deployment) exactReference() bool {
	return strings.Contains(d.Reference, "@sha256:") || releaseTag(d.Reference)
}

func releaseTag(ref string) bool {
	tag := ref[strings.LastIndex(ref, ":")+1:]
	return validTag(tag, "stable") || validTag(tag, "staging")
}

// Resolve the exact candidate by project, service and mounted volume. Never
// remove a container by service name, which may already refer to the rollback.
func candidateID(volume string) string {
	id, err := compose("ps", "-aq", "p2pstream")
	if err != nil || len(id) != 64 {
		return ""
	}
	actual, err := docker("inspect", "-f", `{{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}`, id)
	if err != nil || actual != volume {
		return ""
	}
	return id
}

func discardCandidate(volume string) error {
	if !strings.HasPrefix(volume, "p2pstream-update-") {
		return errors.New("unmanaged candidate")
	}
	if id := candidateID(volume); id != "" {
		if _, err := docker("rm", "-f", id); err != nil {
			return err
		}
	}
	return removeClone(volume)
}

// A container can restart with the same ID while SQLite is being checked.
// Require the same running process throughout readiness and validation.
type candidateProcess struct {
	id, started string
}

func (d deployment) runningProcess(deadline time.Time) (candidateProcess, error) {
	id, err := d.verifiedServerID(false, deadline)
	if err != nil {
		return candidateProcess{}, err
	}
	started, err := dockerTimeout(remaining(deadline), "inspect", "-f", `{{if eq .State.Status "running"}}{{.State.StartedAt}}{{end}}`, id)
	if err != nil || started == "" {
		return candidateProcess{}, errors.New("candidate is no longer running")
	}
	return candidateProcess{id, started}, nil
}

func (d deployment) confirmCandidate(expected candidateProcess, instance string, deadline time.Time) error {
	current, err := d.runningProcess(deadline)
	if err != nil {
		return err
	}
	if current != expected {
		return errors.New("candidate changed or restarted during verification")
	}
	// Require process-aware readiness before crossing the rollback boundary.
	status, actual, err := processReadiness(current.id, deadline)
	if err != nil || status != "held" || actual != instance {
		return readinessFailure
	}
	return nil
}

func processReadiness(id string, deadline time.Time) (string, string, error) {
	out, err := dockerTimeout(min(5*time.Second, remaining(deadline)), "exec", id, "/app/p2pstream", "server-health", "--process")
	status, process, _ := strings.Cut(out, " ")
	if err != nil || len(process) != 36 || uuid.Validate(process) != nil || !time.Now().Before(deadline) {
		return "", "", readinessFailure
	}
	return status, process, nil
}

var errPublicRoute = errors.New("public route failed on the verified server")

// A restart can race the last probe. A process that saw the old grant
// stays held after unlink. Restore the hold and sample it from scratch.
func (d deployment) completeVerification(id, expected string, deadline time.Time) (bool, error) {
	if err := removeHold(); err != nil {
		return false, err
	}
	status, process, err := processReadiness(id, deadline)
	if err == nil && process == expected && (status == "ready" || status == "busy") {
		return true, nil
	}
	return false, write(socketDir+"/hold", []byte(d.Transaction))
}

// The journal is durable, but a restart can occur even between the last
// probe and the atomic rename. Only the sampled process can use the grant.
// A replacement starts over with three held samples, even during a route check.
func (d deployment) verifyCommittedProcess(timeout uint32, host string) error {
	deadline := readinessDeadline(timeout)
	var id, last string
	var held, checkingRoute bool
	successes, routes := 0, 0
	for ; time.Now().Before(deadline); time.Sleep(min(time.Second, time.Until(deadline))) {
		if id == "" {
			// The daemon can be briefly unavailable during startup. Never
			// retry a positively identified deployment mismatch.
			var err error
			id, err = d.verifiedServerID(true, deadline)
			if errors.Is(err, errDeploymentMismatch) || errors.Is(err, errOverrideChanged) {
				return err
			}
			if err != nil {
				continue
			}
		}
		status, process, err := processReadiness(id, deadline)
		if err != nil || (status != "held" && status != "ready" && status != "busy") {
			successes, routes = 0, 0
			continue
		}
		if last != process || held != (status == "held") {
			last, held = process, status == "held"
			successes, routes = 0, 0
		}
		successes++
		if successes < 3 {
			continue
		}
		if held {
			if err := write(socketDir+"/hold", []byte(d.Transaction+"\n"+process)); err != nil {
				return err
			}
			successes = 0
			continue
		}
		if host == "" || routes == 3 {
			done, err := d.completeVerification(id, process, deadline)
			if err != nil || done {
				return err
			}
			id, successes, routes = "", 0, 0
			continue
		}
		// Agent-backed routes need a live server. Grant one additional
		// window for the route, never a fresh timeout for each restart.
		if !checkingRoute {
			checkingRoute = true
			deadline = readinessDeadline(timeout)
		}
		if result, err := dockerTimeout(min(5*time.Second, remaining(deadline)), "exec", id, "/app/p2pstream", "server-health", host); err == nil && result == "ready" {
			routes++
		} else {
			routes = 0
		}
	}
	// A route failure is only a warning if the verified process still serves.
	if checkingRoute && !held && successes >= 3 {
		done, err := d.completeVerification(id, last, readinessDeadline(5))
		if err != nil {
			return err
		}
		if done {
			return errPublicRoute
		}
	}
	return readinessFailure
}

// A daemon error, OOM or signal alone does not implicate the release.
// Only inspect the exact container mounted on this attempt's new volume.
type failureEvidence int

const (
	inconclusive failureEvidence = iota
	unexpectedStartup
	confirmedFailure
)

func activationFailure(volume string, cause error) failureEvidence {
	// A held, responsive process can still have migrated the wrong data.
	// Bound repeated validation failures without counting Docker errors.
	if invalidSource(cause) || errors.Is(cause, errIdentityChanged) {
		return unexpectedStartup
	}
	return candidateFailure(volume)
}

func candidateFailure(volume string) failureEvidence {
	id := candidateID(volume)
	if id == "" {
		return inconclusive
	}
	raw, err := docker("inspect", "-f", `{{json .State}}`, id)
	var st struct {
		Status, Error string
		OOMKilled     bool
		ExitCode      int
	}
	if err != nil || json.Unmarshal([]byte(raw), &st) != nil || st.Error != "" || st.OOMKilled {
		return inconclusive
	}
	switch st.Status {
	case "exited", "restarting":
		// 125–127 are runtime errors and >=128 commonly indicates a signal.
		if st.ExitCode > 0 && st.ExitCode < 125 {
			return confirmedFailure
		}
		if st.ExitCode == 0 {
			return unexpectedStartup
		}
	case "running":
		out, err := dockerTimeout(5*time.Second, "exec", id, "/app/p2pstream", "server-health", "--diagnose")
		if err == nil {
			switch out {
			case "unhealthy":
				return confirmedFailure
			case "ready", "busy", "unreachable", "unexpected":
				return unexpectedStartup
			}
		}
	}
	return inconclusive
}

// Resolve relative bind mounts against the host path even when executing
// Compose from the updater or its temporary replacement helper.
func hostCompose(host string, args ...string) (string, error) {
	return hostComposeBefore(time.Time{}, host, args...)
}

func hostComposeBefore(deadline time.Time, host string, args ...string) (string, error) {
	path, err := dockerTimeout(remaining(deadline), "inspect", "-f", `{{range .Mounts}}{{if eq .Destination "/deployment"}}{{.Source}}{{end}}{{end}}`, host)
	if err != nil || !filepath.IsAbs(path) {
		return "", errors.New("cannot resolve deployment directory")
	}
	base, env := frozenBase, frozenEnv
	if _, err := os.Stat(base); os.IsNotExist(err) {
		// Recover a handoff started by the previous updater.
		base, env = "compose.yaml", ".env"
	}
	files := []string{"compose", "--project-directory", path}
	if _, err := os.Stat(env); err == nil {
		files = append(files, "--env-file", "/deployment/"+env)
	} else if env == frozenEnv || !os.IsNotExist(err) {
		return "", err
	}
	files = append(files, "-f", "/deployment/"+base)
	if _, err := os.Stat(override); err == nil {
		files = append(files, "-f", "/deployment/"+override)
	}
	return dockerTimeout(remaining(deadline), append(files, args...)...)
}

const controlTarget = "/run/p2pstream-updates"

func validateManagementBind(bind string) error {
	bind = strings.TrimSpace(bind)
	ip := net.ParseIP(bind)
	if bind == "" || strings.EqualFold(bind, "localhost") || ip.IsUnspecified() || ip.Equal(net.IPv4(127, 0, 0, 1)) {
		return nil
	}
	return errors.New("managed updates require management access on 127.0.0.1:8081 inside the container. Set MANAGEMENT_BIND_ADDRESS=0.0.0.0 in .env and recreate the server")
}

func verifyServices(offline bool) error {
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	raw, err := hostCompose(host, "config", "--format", "json")
	if err != nil {
		return err
	}
	var model struct {
		Services map[string]struct {
			Environment map[string]*string
			Scale       *int
			Volumes     []struct {
				Source, Target, Type string
				ReadOnly             bool `json:"read_only"`
			}
		}
		Volumes map[string]struct{ Name string }
	}
	if err = json.Unmarshal([]byte(raw), &model); err != nil {
		return errors.New("cannot validate Compose model")
	}
	if bind := model.Services["p2pstream"].Environment["MANAGEMENT_BIND_ADDRESS"]; bind != nil {
		if err := validateManagementBind(*bind); err != nil {
			return err
		}
	}
	control := os.Getenv("COMPOSE_PROJECT_NAME") + "_updater-control"
	for _, name := range []string{"p2pstream", "server-updater"} {
		svc, ok := model.Services[name]
		if !ok || svc.Scale != nil && *svc.Scale != 1 {
			return errors.New("expected one server and one updater in Compose")
		}
		found := false
		for _, m := range svc.Volumes {
			if m.Target == controlTarget && m.Type == "volume" && model.Volumes[m.Source].Name == control && m.ReadOnly == (name == "p2pstream") {
				found = true
			}
		}
		if !found {
			return errors.New("Compose control volume changed. Restore the shared updater-control volume before updating")
		}
		flag := "-q"
		if offline && name == "p2pstream" {
			flag = "-aq"
		}
		id, err := compose("ps", flag, name)
		if err != nil || id == "" {
			return errors.New("missing running Compose service")
		}
		actual, err := docker("inspect", "-f", `{{range .Mounts}}{{if eq .Destination "/run/p2pstream-updates"}}{{.Name}} {{.RW}}{{end}}{{end}}`, id)
		if err != nil || actual != control+" "+strconv.FormatBool(name == "server-updater") {
			return errors.New("running control mounts do not match Compose")
		}
		if name == "server-updater" {
			expected, err := hostCompose(host, "config", "--hash", name)
			if err != nil {
				return err
			}
			labels, err := docker("inspect", "-f", `{{index .Config.Labels "com.docker.compose.config-hash"}} {{index .Config.Labels "com.docker.compose.version"}}`, id)
			hash, version, _ := strings.Cut(labels, " ")
			matches := expected == name+" "+hash
			if !matches && strings.HasPrefix(version, "2.") {
				matches = matchesComposeV2Updater(raw, hash)
			}
			if err != nil || len(hash) != 64 || !matches {
				return errors.New("Updater settings differ from Compose. Persist settings in .env and recreate the updater")
			}
		}
	}
	return nil
}

// Compose 2 and the bundled Compose 5 omit opposite defaults for
// bind.create_host_path. Reproduce the v2 hash of the same resolved service
// when the container was created by v2. Never fall back to a partial match.
func matchesComposeV2Updater(raw, hash string) bool {
	var model struct {
		Services map[string]map[string]json.RawMessage
	}
	if json.Unmarshal([]byte(raw), &model) != nil {
		return false
	}
	service := model.Services["server-updater"]
	// Compose excludes these from its service hash. Scale is checked separately.
	delete(service, "depends_on")
	delete(service, "scale")
	// Preserve Compose's mount field order and reject unknown options.
	var volumes []struct {
		Type     string `json:"type"`
		Source   string `json:"source"`
		Target   string `json:"target"`
		ReadOnly bool   `json:"read_only,omitempty"`
		Bind     *struct {
			CreateHostPath *bool `json:"create_host_path,omitempty"`
		} `json:"bind,omitempty"`
		Volume json.RawMessage `json:"volume,omitempty"`
	}
	decoder := json.NewDecoder(bytes.NewReader(service["volumes"]))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&volumes) != nil || len(volumes) == 0 {
		return false
	}
	for _, mount := range volumes {
		if bind := mount.Bind; bind != nil {
			if bind.CreateHostPath == nil {
				bind.CreateHostPath = new(true)
			} else if !*bind.CreateHostPath {
				bind.CreateHostPath = nil
			}
		}
	}
	var err error
	service["volumes"], err = json.Marshal(volumes)
	if err != nil {
		return false
	}
	encoded, err := json.Marshal(service)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]) == hash
}
