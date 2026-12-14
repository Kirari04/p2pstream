//go:build linux

package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Supply a locally built release image to exercise real migrations, the
// readiness gate and Compose recovery without publishing ports or using
// the operator's Compose project.
func TestComposeRecovery(t *testing.T) {
	image := os.Getenv("P2PSTREAM_UPDATER_TEST_IMAGE")
	if image == "" {
		t.Skip("set P2PSTREAM_UPDATER_TEST_IMAGE to a local test build")
	}
	t.Chdir(t.TempDir())
	oldDir := socketDir
	socketDir = dir + "/run"
	t.Cleanup(func() { socketDir = oldDir })
	project := "updatertest" + uuid.NewString()
	t.Setenv("COMPOSE_PROJECT_NAME", project)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(socketDir, 0755))
	must(os.WriteFile("compose.yaml", []byte(`services:
  p2pstream:
    environment:
      AGENT_UPDATES_ENABLED: "true"
      MANAGEMENT_UI_DISABLED: "true"
      MANAGEMENT_BIND_ADDRESS: "0.0.0.0"
      MANAGEMENT_PUBLIC_URL: "https://localhost:8081"
    network_mode: none
    read_only: true
    tmpfs: [/tmp]
    volumes:
      - base:/data
      - ./.server-updates/run:/run/p2pstream-updates:ro
volumes:
  base:
`), 0600))
	version, err := docker("image", "inspect", "-f", `{{index .Config.Labels "org.opencontainers.image.version"}}`, image)
	must(err)
	d := deployment{Image: image, Version: version, Volume: project}
	_, err = docker("volume", "create", project)
	must(err)
	s := state{Active: d, Policy: defaults()}
	defer func() {
		compose("down", "-v")
		docker("volume", "rm", project)
		if s.Pending != nil {
			removeClone(s.Pending.Volume)
		}
		if s.Active.Volume != project {
			removeClone(s.Active.Volume)
		}
		for _, b := range s.Backups {
			if b.Volume != project {
				removeClone(b.Volume)
			}
		}
	}()
	must(d.up())
	must(d.healthy(20, false))
	// A changed port binding must be rejected before the first stop.
	config, err := os.ReadFile("compose.yaml")
	must(err)
	id, err := compose("ps", "-q", "p2pstream")
	must(err)
	if incompatible := os.Getenv("P2PSTREAM_UPDATER_INCOMPATIBLE_IMAGE"); incompatible != "" {
		next := d
		next.Image = incompatible
		if err = s.apply(d, next, false, time.Now()); err == nil || !strings.Contains(err.Error(), "incompatible updater journal") {
			t.Fatal(err)
		}
	}
	drift := strings.Replace(string(config), "    read_only:", "    ports: [\"127.0.0.1::8081\"]\n    read_only:", 1)
	must(os.WriteFile("compose.yaml", []byte(drift), 0600))
	if err = s.apply(d, d, false, time.Now()); err == nil || !strings.Contains(err.Error(), "Compose settings differ") {
		t.Fatalf("accepted configuration drift: %v", err)
	}
	after, err := compose("ps", "-q", "p2pstream")
	must(err)
	if after != id || s.Pending != nil {
		t.Fatal("preflight disrupted server")
	}
	must(os.WriteFile("compose.yaml", config, 0600))
	_, err = compose("exec", "-T", "p2pstream", "sh", "-c", "echo old >/data/sentinel")
	must(err)
	candidateRelease := d
	if image := os.Getenv("P2PSTREAM_UPDATER_NEXT_IMAGE"); image != "" {
		candidateRelease.Image = image
		candidateRelease.Version, err = docker("image", "inspect", "-f", `{{index .Config.Labels "org.opencontainers.image.version"}}`, image)
		must(err)
	}
	// Simulate reaching the window boundary during a long live data scan.
	s.Policy.Enabled, s.Policy.Windows = true, nil
	s.progress = func(phase string) {
		if phase == "Checking active database and credentials" {
			s.Policy.Windows = []*window{{Days: []uint32{uint32(time.Now().UTC().AddDate(0, 0, 3).Weekday())}, Start: "02:00", End: "05:00"}}
		}
	}
	must(s.apply(d, candidateRelease, true, time.Now()))
	s.progress = nil
	diskBefore, err := load()
	must(err)
	after, err = serverID(false)
	must(err)
	if after != id || diskBefore.Pending != nil || diskBefore.Active != d || diskBefore.Status != "Waiting for maintenance window" {
		t.Fatal("late preflight disrupted the server", diskBefore.Status)
	}
	s.Policy.Windows = nil
	// Kill an approved process while the commit is still being verified.
	// Keep the updater paused here so a local-only gate would reopen.
	restarted := false
	s.progress = func(phase string) {
		if phase != "Checking live server" {
			return
		}
		id, err := serverID(false)
		must(err)
		status, first, err := processReadiness(id, readinessDeadline(5))
		must(err)
		if status != "held" {
			t.Fatal("candidate opened before updater approval")
		}
		must(write(socketDir+"/hold", []byte(s.Active.Transaction+"\n"+first)))
		must(s.Active.healthy(10, false))
		_, err = docker("restart", "-t", "2", id)
		must(err)
		must(s.Active.healthy(15, true))
		status, second, err := processReadiness(id, readinessDeadline(5))
		must(err)
		if status != "held" || first == second {
			t.Fatal("restart inherited the previous process approval")
		}
		restarted = true
	}
	must(s.apply(d, candidateRelease, true, time.Now()))
	s.progress = nil
	if !restarted || s.RecoveryRequired || !strings.HasPrefix(s.Health, "Passed") {
		t.Fatal("replacement did not pass fresh verification", s.Status)
	}
	if s.Active.Image != candidateRelease.Image || s.Active.Volume == project || len(s.Backups) != 1 || s.Backups[0].DatabaseIdentity == "" {
		t.Fatal("failed to commit", s.Status)
	}
	must(s.Active.healthy(10, false))
	_, err = compose("exec", "-T", "p2pstream", "sh", "-c", "echo new >/data/sentinel")
	must(err)
	// A serving proxy can have a missing authority key. Catch it before
	// stopping, then allow an explicit restore from known good data.
	damaged := s.Active
	defer removeClone(damaged.Volume)
	id, err = serverID(false)
	must(err)
	before, err := docker("inspect", "-f", "{{.State.StartedAt}}", id)
	must(err)
	_, err = compose("exec", "-T", "p2pstream", "mv", "/data/agent-update-management-authority.json", "/data/lost-key")
	must(err)
	s.Policy.Enabled, s.Policy.Windows = true, nil
	if err = s.apply(damaged, damaged, true, time.Now()); !invalidSource(err) || s.Policy.Enabled || s.Pending != nil || s.RetryAt != "" {
		t.Fatal("invalid source should pause installation", err)
	}
	after, err = docker("inspect", "-f", "{{.State.StartedAt}}", id)
	must(err)
	if before != after {
		t.Fatal("preflight restarted damaged server")
	}
	must(s.run("restore", s.Backups[0].Saved))
	if s.Active == damaged || len(s.Backups) != 1 || s.Backups[0].Volume != project {
		t.Fatal("could not restore without rotating the damaged volume into backups")
	}
	_, err = docker("volume", "inspect", damaged.Volume)
	must(err)
	check := func() {
		t.Helper()
		value, err := compose("exec", "-T", "p2pstream", "cat", "/data/sentinel")
		must(err)
		if value != "old" {
			t.Fatal("backup was modified", value)
		}
	}
	check()
	// Recreated, mismatched and corrupt recovery points must all be rejected
	// before stopping the live service, even if the volume name is correct.
	id, err = serverID(false)
	must(err)
	started, err := docker("inspect", "-f", "{{.State.StartedAt}}", id)
	must(err)
	broken := s.Backups[0]
	broken.Volume = "p2pstream-update-" + uuid.NewString()
	defer removeClone(broken.Volume)
	reject := func(reason string) {
		t.Helper()
		if err := s.apply(broken, broken, false, time.Now()); err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("expected %s, got %v", reason, err)
		}
		current, err := docker("inspect", "-f", "{{.State.StartedAt}}", id)
		must(err)
		if current != started || s.Pending != nil {
			t.Fatal("invalid recovery point disrupted the server")
		}
		check()
	}
	_, err = docker("volume", "create", "--label", "p2pstream.server-updater=true", broken.Volume)
	must(err)
	reject("missing, corrupt")
	must(removeClone(broken.Volume))
	must(s.Backups[0].clone(broken.Volume))
	move := func(from, to string) {
		t.Helper()
		_, err := docker("run", "--rm", "--network", "none", "--user", "0", "--mount", "source="+broken.Volume+",target=/data", image, "mv", from, to)
		must(err)
	}
	move("/data/p2pstream.db.key", "/data/lost-db-key")
	reject("database key")
	move("/data/lost-db-key", "/data/p2pstream.db.key")
	move("/data/certs/management", "/data/lost-tls")
	reject("management TLS")
	move("/data/lost-tls", "/data/certs/management")
	db, _, ok := strings.Cut(broken.DatabaseIdentity, ":")
	if !ok {
		t.Fatal("backup missing TLS identity")
	}
	broken.DatabaseIdentity = db + ":" + strings.Repeat("0", 64)
	reject("identity does not match")
	broken.DatabaseIdentity = db
	_, err = s.verifyBackup(broken)
	must(err)
	_, err = docker("run", "--rm", "--network", "none", "--user", "0", "--mount", "source="+broken.Volume+",target=/data", image, "mv", "/data/agent-update-management-authority.json", "/data/lost-key")
	must(err)
	reject("agent credentials")
	_, err = docker("run", "--rm", "--network", "none", "--user", "0", "--mount", "source="+broken.Volume+",target=/data", image, "mv", "/data/lost-key", "/data/agent-update-management-authority.json")
	must(err)
	broken.DatabaseIdentity = strings.Repeat("0", 64)
	reject("identity does not match")
	_, err = docker("run", "--rm", "--network", "none", "--user", "0", "--mount", "source="+broken.Volume+",target=/data", "--entrypoint", "/bin/sh", image, "-ec", "test -f /data/p2pstream.db && echo invalid >/data/p2pstream.db")
	must(err)
	reject("missing, corrupt")
	// A candidate may die after the first three probes, during the data scan.
	previous := s.Active
	stopped := false
	s.progress = func(phase string) {
		if phase == "Confirming candidate readiness" {
			_, err := compose("stop", "p2pstream")
			must(err)
			stopped = true
		}
	}
	must(s.apply(previous, previous, false, time.Now()))
	s.progress = nil
	if !stopped || s.Active != previous || s.Pending != nil || s.History[0].Result != "Rolled back" {
		t.Fatal("committed a stopped candidate", s.Status)
	}
	check()
	// Repeat with an emergency restore from a deployment whose verification
	// failed. The rollback must start it held and approve its new process.
	_, err = compose("stop", "p2pstream")
	must(err)
	must(write(socketDir+"/hold", []byte(previous.Transaction)))
	s.RecoveryRequired, s.emergency = true, true
	rechecked := false
	s.progress = func(phase string) {
		switch phase {
		case "Confirming candidate readiness":
			journal, err := load()
			must(err)
			if journal.Pending == nil || !journal.RollbackHeld {
				t.Fatal("lost verification requirement before rollback")
			}
			_, err = compose("stop", "p2pstream")
			must(err)
		case "Rechecking previous server":
			must(s.Active.healthy(15, true))
			rechecked = true
		}
	}
	must(s.apply(s.Backups[0], s.Backups[0], false, time.Now()))
	s.progress, s.emergency = nil, false
	if !rechecked || s.Active != previous || s.RecoveryRequired || s.RollbackHeld || s.Pending != nil || s.LastError == "" {
		t.Fatal("emergency rollback did not revalidate the previous server or report restore failure", s.Status)
	}
	must(s.Active.healthy(10, false))
	check()
	candidate := d
	candidate.Volume = "p2pstream-update-" + uuid.NewString()
	candidate.Transaction = candidate.Volume
	must(s.Active.prepare(false))
	s.Pending = &candidate
	must(s.save())
	must(s.activate(s.Active, candidate))
	must(os.WriteFile("compose.yaml", []byte("services: ["), 0600))
	must(os.WriteFile(".env", []byte("invalid variable !"), 0600))
	disk, err := load()
	must(err)
	must(disk.recover("interrupted", time.Now()))
	must(os.WriteFile("compose.yaml", config, 0600))
	must(os.Remove(".env"))
	check()
	s = *disk
	if disk.Pending != nil || disk.Quarantined != "" {
		t.Fatal(fmt.Sprint(disk))
	}
	// Start the original volume against the same managed control mount.
	must(d.up())
	must(d.healthy(15, true))
	s.Policy.Enabled = true
	must(s.recover("startup", time.Now()))
	if !s.RecoveryRequired || s.Policy.Enabled || !strings.Contains(s.LastError, "override") {
		t.Fatal("did not detect stale deployment", s.Status)
	}
	must(d.healthy(10, true))
	must(os.Remove(override))
	must(s.recover("startup", time.Now()))
	raw, err := os.ReadFile(override)
	must(err)
	if string(raw) != string(s.Active.config()) || !s.RecoveryRequired {
		t.Fatal("missing override not reconstructed or stale server accepted")
	}
	must(s.Active.startService())
	must(s.recover("startup", time.Now()))
	if s.RecoveryRequired || s.Policy.Enabled || s.LastError != "" {
		t.Fatal("repair did not clear the warning or re-enabled automatic installation")
	}
}

func TestComposeCrashLoop(t *testing.T) {
	image := os.Getenv("P2PSTREAM_UPDATER_TEST_IMAGE")
	if image == "" {
		t.Skip("requires a local release fixture")
	}
	t.Chdir(t.TempDir())
	project := "crash" + uuid.NewString()
	t.Setenv("COMPOSE_PROJECT_NAME", project)
	if err := os.WriteFile("compose.yaml", []byte(fmt.Sprintf(`services:
  p2pstream:
    image: %s
    restart: unless-stopped
    network_mode: none
    command: ["sh", "-c", "exit 2"]
    volumes: [data:/data]
volumes:
  data:
`, image)), 0600); err != nil {
		t.Fatal(err)
	}
	defer compose("down", "-v")
	if _, err := compose("up", "-d", "--pull", "never"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Second) {
		if candidateFailure(project+"_data") == confirmedFailure {
			return
		}
	}
	t.Fatal("failed to detect nonzero exit during restart loop")
}
