//go:build linux

package main

import (
	"os"
	"strings"
	"testing"
	"time"

	pb "p2pstream/gen/proto/p2pstream/v1"
)

func TestQuarantineSurvivesRestartAndClearIsSelective(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s := state{Policy: defaults(), Quarantined: "v1.0.2"}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := load()
	if err != nil {
		t.Fatal(err)
	}
	loaded.quarantine("v1.0.1", "readiness")
	loaded.quarantine("v1.0.2", "failed again")
	if err = loaded.save(); err != nil {
		t.Fatal(err)
	}
	loaded, err = load()
	if err != nil || len(loaded.Failures) != 2 || loaded.Failures["v1.0.2"].Attempts != 2 {
		t.Fatal(loaded, err)
	}
	old := github.Transport
	t.Cleanup(func() { github.Transport = old })
	github.Transport = fakeGitHub{"https://api.github.com/repos/" + repo + "/releases?per_page=100": `[{"tag_name":"v1.0.2","published_at":"2020-01-01T00:00:00Z"},{"tag_name":"v1.0.1","published_at":"2020-01-01T00:00:00Z"}]`}
	_, r, err := lookup(loaded.Policy, "v1.0.0", loaded.Failures)
	if err != nil || r.Version != "" {
		t.Fatal(r, err)
	}
	c := controller{view: loaded.snapshot()}
	q := &pb.ServerUpdatesRequest{Action: "clear-failure", Target: "v1.0.1", Revision: "0"}
	v, err := c.request(q)
	if err != nil || len(v.Failures) != 1 || v.Failures[0].Version != "v1.0.2" {
		t.Fatal(v, err)
	}
	if _, err = c.request(q); err == nil {
		t.Fatal("accepted stale revision")
	}
}

func TestAutomaticFailureRecordsAttemptedRelease(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	old := github.Transport
	t.Cleanup(func() { github.Transport = old })
	github.Transport = fakeGitHub{"https://api.github.com/repos/" + repo + "/releases?per_page=100": `[{"tag_name":"v1.0.2","published_at":"2099-01-01T00:00:00Z"},{"tag_name":"v1.0.1","published_at":"2020-01-01T00:00:00Z"}]`}
	s := state{Policy: defaults(), Active: deployment{Version: "v1.0.0"}}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	c := controller{view: s.snapshot()}
	c.worker("auto", "")
	if c.view.Available != "v1.0.2" || len(c.view.History) != 1 || c.view.History[0].Version != "v1.0.1" {
		t.Fatal(c.view)
	}
}

func TestCommitReleaseFailureReplaysWithoutRollback(t *testing.T) {
	fakeDocker(t, `case "$*" in
 "compose "*" ps "*) echo server;;
 "image inspect "*) echo expected;;
 "inspect "*) echo 'expected live P2PSTREAM_UPDATE_TRANSACTION=live';;
 "exec server /app/p2pstream server-health --process")
   process=0074b882-c136-4f94-9344-5cb958171906
   if [ ! -e .server-updates/control/hold ] || grep -q "$process" .server-updates/control/hold; then echo ready "$process"; else echo held "$process"; fi;;
 *) exit 1;;
 esac`)
	old := socketDir
	socketDir = dir + "/control"
	t.Cleanup(func() { socketDir = old })
	s := state{Policy: defaults(), Active: deployment{Volume: "live", Image: "candidate", Transaction: "live"}, CommitPhase: releasing}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if err := s.finishCommit(); err == nil {
		t.Fatal("missing gate ignored")
	}
	disk, err := load()
	if err != nil || disk.Pending != nil || disk.CommitPhase != releasing || disk.Active != s.Active {
		t.Fatal(disk, err)
	}
	if err = os.Mkdir(socketDir, 0755); err != nil {
		t.Fatal(err)
	}
	// The journal can commit while the deployment is unavailable. Leave
	// the hold intact and the emergency restore socket usable on timeout.
	if err = disk.finishCommit(); err != nil {
		t.Fatal(err)
	}
	disk, err = load()
	if err != nil || !disk.RecoveryRequired || disk.CommitPhase != "" || disk.Handoff != nil {
		t.Fatal("unverified commit did not enter recovery", disk, err)
	}
	if raw, err := os.ReadFile(socketDir + "/hold"); err != nil || string(raw) != "live" {
		t.Fatal("failed verification opened the gate", string(raw), err)
	}
	if err = write(override, s.Active.config()); err != nil {
		t.Fatal(err)
	}
	if err = disk.recover("startup", time.Now()); err != nil || disk.CommitPhase != verifying {
		t.Fatal("did not resume process checks", err)
	}
	disk.progress = func(phase string) {
		if phase == "Checking live server" {
			hold, err := os.ReadFile(socketDir + "/hold")
			if err != nil || string(hold) != disk.Active.Transaction {
				t.Fatal("replay allowed unvalidated restarts", err)
			}
		}
	}
	if err = disk.finishCommit(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(socketDir + "/hold"); !os.IsNotExist(err) {
		t.Fatal("completed verification left a hold", err)
	}
	raw, err := os.ReadFile(socketDir + "/committed")
	if err != nil || string(raw) != "live" || disk.RecoveryRequired || disk.LastError != "" || disk.CommitPhase != "" || !strings.HasPrefix(disk.Health, "Passed") {
		t.Fatal(disk, err)
	}
}

func TestCleanupRetriesAndProtectsReferences(t *testing.T) {
	fakeDocker(t, `case "$1 $2" in
 "volume ls") echo 'p2pstream-update-live p2pstream-update-backup p2pstream-update-stale';;
 "volume inspect") echo true;;
 "volume rm") echo "$3" >> calls; test -f space;;
 *) exit 1;;
 esac`)
	s := state{Policy: defaults(), Active: deployment{Volume: "p2pstream-update-live"}, Backups: []deployment{{Volume: "p2pstream-update-backup"}}, Cleanup: []string{"p2pstream-update-live", "p2pstream-update-backup", "p2pstream-update-stale", "p2pstream-update-gone"}}
	if err := s.drainCleanup(); err != nil {
		t.Fatal(err)
	}
	disk, err := load()
	if err != nil || len(disk.Cleanup) != 1 {
		t.Fatal(err, disk)
	}
	if err = write("space", nil); err != nil {
		t.Fatal(err)
	}
	if err = disk.drainCleanup(); err != nil {
		t.Fatal(err)
	}
	calls, err := os.ReadFile("calls")
	if err != nil || string(calls) != strings.Repeat("p2pstream-update-stale\n", 2) || len(disk.Cleanup) != 0 {
		t.Fatal(string(calls), err)
	}
}

func TestStuckHelperEntersRepair(t *testing.T) {
	fakeDocker(t, `case "$1" in ps) echo restarting;; rm) exit 0;; *) exit 1;; esac`)
	s := state{Policy: defaults(), running: deployment{Image: "old"}, Active: deployment{Image: "new"}, Handoff: &handoff{Name: "p2pstream-replace-test", Started: time.Now().Add(-time.Hour)}}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if err := s.ensureHelper(); err != nil {
		t.Fatal(err)
	}
	disk, err := load()
	if err != nil || disk.Repair == nil || disk.Handoff != nil || disk.snapshot().Busy || disk.Active.UpdaterImage != "old" {
		t.Fatal(disk, err)
	}
}

func TestHelperCapsPersistentRestoreFailures(t *testing.T) {
	fakeDocker(t, "exit 1")
	s := &state{Policy: defaults(), Active: deployment{Image: "new", Volume: "live"}, running: deployment{Image: "previous", Version: "v1.0.0"}}
	s.prepareHandoff()
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		err := s.replaceUpdater()
		if (err == nil) != (i == 3) {
			t.Fatalf("restore attempt %d: %v", i, err)
		}
		s, err = load()
		if err != nil {
			t.Fatal(err)
		}
		if i < 3 && (s.Handoff == nil || s.Handoff.Restores != i) {
			t.Fatalf("lost restore count at %d", i)
		}
	}
	if s.Handoff != nil || s.Repair == nil || s.Repair.Restores != 3 || s.Active.Image != "new" || s.Active.UpdaterImage != "previous" {
		t.Fatal(s)
	}
	raw, err := os.ReadFile(repairConfig)
	if err != nil || string(raw) != string(s.Active.config()) {
		t.Fatal("missing recovery configuration", err)
	}
	c := controller{view: s.snapshot()}
	if _, err = c.request(&pb.ServerUpdatesRequest{Action: "restore", Target: "old", Revision: c.view.Revision}); err == nil {
		t.Fatal("repair allowed deployment")
	}
	if _, err = c.request(&pb.ServerUpdatesRequest{Action: "save", Revision: c.view.Revision, Policy: defaults()}); err != nil {
		t.Fatal("repair blocked policy edit", err)
	}
}
