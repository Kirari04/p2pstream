//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	pb "p2pstream/gen/proto/p2pstream/v1"
)

func TestStrictJournalMigration(t *testing.T) {
	fakeDocker(t, `echo "$SCHEMA"`)
	legacy, err := json.Marshal(map[string]any{"Policy": defaults(), "Revision": 42, "Quarantined": "v1.2.3"})
	if err != nil {
		t.Fatal(err)
	}
	if err = write(stateFile, legacy); err != nil {
		t.Fatal(err)
	}
	s, err := load()
	if err != nil || s.Revision != 42 || s.Failures["v1.2.3"] == nil || s.Schema != journalSchema {
		t.Fatal(s, err)
	}
	if err = s.save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(stateFile)
	if err != nil || !bytes.Contains(data, []byte(`"Schema":2`)) {
		t.Fatal(string(data), err)
	}
	for _, bad := range []string{
		strings.Replace(string(data), `"Schema":2`, `"Schema":3`, 1),
		strings.Replace(string(data), `"Policy":{`, `"Policy":{"future":true,`, 1),
		string(data) + "{}",
	} {
		if err = write(stateFile, []byte(bad)); err != nil {
			t.Fatal(err)
		}
		if _, err = load(); err == nil {
			t.Fatal("accepted incompatible state")
		}
		after, err := os.ReadFile(stateFile)
		if err != nil || string(after) != bad {
			t.Fatal("overwrote incompatible state")
		}
	}
	for _, schema := range []string{"", "0", "2", "1"} {
		t.Setenv("SCHEMA", schema)
		if err = s.Active.checkSchema(); (err == nil) != (schema == "2") {
			t.Fatal(schema, err)
		}
	}
}

func TestLargeJournalStatusAndReadiness(t *testing.T) {
	t.Chdir(t.TempDir())
	old := socketDir
	socketDir = "."
	t.Cleanup(func() { socketDir = old })
	s := state{Policy: defaults(), Active: deployment{Version: "v2.1.0"}, Handoff: &handoff{Started: time.Now()}}
	for i := range 700 {
		s.quarantine(fmt.Sprintf("v1.0.%d", i), strings.Repeat("failed", 100))
		s.Cleanup = append(s.Cleanup, fmt.Sprintf("p2pstream-update-%d", i))
	}
	for range 50 {
		s.record("v1.1.1", "Failed", strings.Repeat("⚠️", 1000), time.Now())
	}
	c := controller{view: s.snapshot(), self: deployment{Version: "v2.1.0"}}
	if proto.Size(c.view) < maxResponse {
		t.Fatal("undersized fixture")
	}
	seen := map[string]bool{}
	for i := uint32(1); i <= 70; i++ {
		req, _ := proto.Marshal(&pb.ServerUpdatesRequest{Action: "status", FailurePage: i, CleanupPage: ^uint32(0)})
		w := httptest.NewRecorder()
		c.ServeHTTP(w, httptest.NewRequest("POST", "/control", bytes.NewReader(req)))
		var v pb.ServerUpdatesResponse
		if w.Code != 200 || w.Body.Len() > maxResponse || proto.Unmarshal(w.Body.Bytes(), &v) != nil || v.FailurePages != 70 || v.CleanupPage != 70 || len(v.PendingCleanup) != 10 || len(v.History) != 50 {
			t.Fatal(w.Code, w.Body.Len())
		}
		for _, f := range v.Failures {
			seen[f.Version] = true
		}
	}
	if len(seen) != 700 || len(c.view.Failures) != 700 {
		t.Fatal("pagination lost releases")
	}
	l, err := net.Listen("unix", "control.sock")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go http.Serve(l, &c)
	deadline := readinessDeadline(5)
	if !s.probeUpdater(c.self.Version, deadline) || s.probeUpdater("v3.0.0", deadline) {
		t.Fatal("replacement probe failed")
	}
	idle := controller{view: (&state{Policy: defaults()}).snapshot()}
	req, _ := proto.Marshal(&pb.ServerUpdatesRequest{Action: "restore-offline", Target: stamp(), Revision: idle.view.Revision})
	w := httptest.NewRecorder()
	idle.ServeHTTP(w, httptest.NewRequest("POST", "/control", bytes.NewReader(req)))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "unknown action") {
		t.Fatal("shared control socket accepted private operation", w.Code)
	}
}

func TestCandidateFailureClassification(t *testing.T) {
	fakeDocker(t, `case "$*" in
        compose*) printf '%064d\n' 0;;
        *Mounts*) echo copy;;
        inspect*) echo "$STATE";;
        exec*" /app/p2pstream server-health --diagnose") test "$RESULT" != "transport"; echo "$RESULT";;
        *) exit 1;;
    esac`)
	for _, tc := range []struct {
		state, result string
		want          failureEvidence
	}{
		{`{"Status":"restarting","ExitCode":2}`, "", confirmedFailure},
		{`{"Status":"exited","ExitCode":1}`, "", confirmedFailure},
		{`{"Status":"exited","ExitCode":137}`, "", inconclusive},
		{`{"Status":"exited","ExitCode":2,"OOMKilled":true}`, "", inconclusive},
		{`{"Status":"exited","ExitCode":2,"Error":"disk full"}`, "", inconclusive},
		{`{"Status":"running"}`, "unhealthy", confirmedFailure},
		{`{"Status":"running"}`, "unreachable", unexpectedStartup},
		{`{"Status":"running"}`, "unexpected", unexpectedStartup},
		{`{"Status":"running"}`, "ready", unexpectedStartup},
		{`{"Status":"running"}`, "transport", inconclusive},
		{`{"Status":"running"}`, "held", inconclusive},
	} {
		t.Setenv("STATE", tc.state)
		t.Setenv("RESULT", tc.result)
		if candidateFailure("copy") != tc.want || candidateFailure("other") != inconclusive {
			t.Fatal(tc)
		}
	}
}

func TestOwnedImageRetention(t *testing.T) {
	fakeDocker(t, `case "$*" in
        "image ls "*) cat local;;
        "image inspect "*json*) printf '{"Id":"same","Size":1048576,"RepoDigests":["%s"]}\n' "$5";;
        "image inspect "*) test -f present; echo v1.2.3;;
        "pull "*) echo "$2" >> local; touch present;;
        "ps "*) if [ ! -f idle ]; then echo running; fi;;
        "image rm --no-prune "*) echo "$4" >> removed;;
        *) exit 1;;
    esac`)
	ref := func(c string) string { return registry + "@sha256:" + strings.Repeat(c, 64) }
	s := state{Policy: defaults(), Active: deployment{Image: ref("a"), UpdaterImage: ref("b")}, Backups: []deployment{{Image: ref("c")}}, StagedImage: ref("d"), Repair: &handoff{Previous: deployment{Image: ref("e")}}}
	if err := write("local", nil); err != nil {
		t.Fatal(err)
	}
	d := deployment{Image: ref("f"), Version: "v1.2.3"}
	if err := s.download(d); err != nil {
		t.Fatal(err)
	}
	if err := s.download(deployment{Image: ref("0"), Version: "v1.2.3"}); err != nil || len(s.ManagedImages) != 1 {
		t.Fatal(s.ManagedImages, err)
	}
	for _, c := range []string{"a", "b", "c", "d", "e"} {
		s.ManagedImages[ref(c)] = managedImage{ID: "same"}
	}
	if err := s.cleanImages(); err != nil || len(s.ManagedImages) != 6 || s.snapshot().PendingImages != 1 || s.snapshot().ManagedImageBytes != 1048576 {
		t.Fatal(s.ManagedImages, err)
	}
	if err := write("idle", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.cleanImages(); err != nil {
		t.Fatal(err)
	}
	removed, err := os.ReadFile("removed")
	if err != nil || string(removed) != ref("f")+"\n" {
		t.Fatal(string(removed), err)
	}
	disk, err := load()
	if err != nil || len(disk.ManagedImages) != 5 || disk.snapshot().PendingImages != 0 {
		t.Fatal(disk, err)
	}
}

func TestAmbiguousCandidateRetryLimit(t *testing.T) {
	fakeDocker(t, "exit 1")
	s := &state{Policy: defaults()}
	for n := 1; n <= 3; n++ {
		if s.noteStartupFailure("v1.2.3", "daemon", inconclusive) {
			t.Fatal("counted infrastructure failure")
		}
		s.noteStartupFailure("v1.2.3", "unexpected response", unexpectedStartup)
		if err := s.save(); err != nil {
			t.Fatal(err)
		}
		var err error
		s, err = load()
		if err != nil || (s.Failures["v1.2.3"] != nil) != (n == 3) {
			t.Fatal(s, err)
		}
	}
	if s.Failures["v1.2.3"].Attempts != 3 {
		t.Fatal("lost attempt count")
	}
	s.clearFailure("v1.2.3")
	s.noteStartupFailure("v1.2.3", "unexpected response", unexpectedStartup)
	if len(s.Failures) != 0 {
		t.Fatal("retry budget did not reset")
	}
}

func TestCleanupRelinquishesSharedImages(t *testing.T) {
	fakeDocker(t, `case "$*" in
        "image ls "*) echo "$SHARED $REPLACED";;
        "image inspect "*"$SHARED") printf '{"Id":"same","RepoTags":["local:keep"],"RepoDigests":["%s"]}\n' "$5";;
        "image inspect "*"$REPLACED") printf '{"Id":"another","RepoDigests":["%s"]}\n' "$5";;
        *) touch unexpected; exit 1;;
    esac`)
	shared := registry + "@sha256:" + strings.Repeat("a", 64)
	replaced := registry + "@sha256:" + strings.Repeat("b", 64)
	t.Setenv("SHARED", shared)
	t.Setenv("REPLACED", replaced)
	s := state{Policy: defaults(), ManagedImages: map[string]managedImage{shared: {ID: "same"}, replaced: {ID: "same"}}}
	if err := s.cleanImages(); err != nil || len(s.ManagedImages) != 0 {
		t.Fatal(s.ManagedImages, err)
	}
	if _, err := os.Stat("unexpected"); !os.IsNotExist(err) {
		t.Fatal("attempted to delete an image no longer owned")
	}
}

func TestUnhealthyRollbackPermitsRecovery(t *testing.T) {
	fakeDocker(t, `case "$*" in
		"volume inspect "*) echo true;;
		"volume rm "*|"compose "*" up "*) :;;
		"compose "*" ps -aq "*) echo server;;
		"compose "*" ps -q "*) :;;
		"image inspect "*) echo expected;;
		"inspect "*) echo 'expected live P2PSTREAM_UPDATE_TRANSACTION=live';;
		*) exit 1;;
	esac`)
	old := socketDir
	socketDir = dir
	t.Cleanup(func() { socketDir = old })
	s := state{Policy: defaults(), Active: deployment{Volume: "live", Image: "previous", Transaction: "live"}, Pending: &deployment{Volume: "p2pstream-update-copy"}}
	s.Policy.Enabled = true
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if err := s.recover("interrupted", time.Now()); err != nil {
		t.Fatal(err)
	}
	disk, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if disk.Pending != nil || disk.Policy.Enabled || !disk.RecoveryRequired || disk.RetryAt != "" {
		t.Fatal(disk)
	}
	c := controller{view: disk.snapshot()}
	if v, err := c.request(&pb.ServerUpdatesRequest{Action: "status"}); err != nil || !v.RecoveryRequired {
		t.Fatal(v, err)
	}
	for _, action := range []string{"auto", "save", "install", "restore"} {
		if _, err := c.request(&pb.ServerUpdatesRequest{Action: action, Revision: c.view.Revision}); err == nil || !strings.Contains(err.Error(), "recovery required") {
			t.Fatal(action, err)
		}
	}
}

func TestDataCheckFailureBudget(t *testing.T) {
	fakeDocker(t, `case "$1" in
	volume) exit 0;;
	run) echo invalid;;
	*) exit 1;;
	esac`)
	s := &state{Policy: defaults()}
	_, invalid := s.databaseIdentity("copy")
	if invalid == nil {
		t.Fatal("accepted failed data check")
	}
	for i, cause := range []error{errIdentityChanged, invalid, errIdentityChanged} {
		evidence := activationFailure("copy", cause)
		if evidence != unexpectedStartup || !s.noteStartupFailure("v1.0.2", cause.Error(), evidence) {
			t.Fatal("ignored data validation failure", cause)
		}
		if err := s.save(); err != nil {
			t.Fatal(err)
		}
		var err error
		s, err = load()
		if err != nil || (s.Failures["v1.0.2"] != nil) != (i == 2) {
			t.Fatal(i, err)
		}
	}
	if s.Failures["v1.0.2"].Attempts != 3 {
		t.Fatal("inconsistent attempt count")
	}
}

func TestFinalReadinessRequiresSameProcessAndHold(t *testing.T) {
	fakeDocker(t, `case "$*" in
	"compose "*" ps "*) echo "$ID";;
	"image inspect "*) echo expected;;
	"inspect "*StartedAt*) echo "$START";;
	"inspect "*) echo 'expected live';;
	"exec server /app/p2pstream server-health --process") echo "$HEALTH $PROCESS";;
	*) exit 1;;
	esac`)
	d := deployment{Image: "test", Volume: "live"}
	if err := write(override, d.config()); err != nil {
		t.Fatal(err)
	}
	const instance = "0074b882-c136-4f94-9344-5cb958171906"
	t.Setenv("PROCESS", instance)
	for _, tc := range []struct {
		id, start, health string
		ok                bool
	}{
		{"server", "first", "held", true},
		{"server", "second", "held", false},
		{"server", "", "held", false},
		{"new", "first", "held", false},
		{"server", "first", "ready", false},
		{"server", "first", "busy", false},
	} {
		t.Setenv("ID", tc.id)
		t.Setenv("START", tc.start)
		t.Setenv("HEALTH", tc.health)
		err := d.confirmCandidate(candidateProcess{"server", "first"}, instance, readinessDeadline(5))
		if (err == nil) != tc.ok {
			t.Fatal(tc, err)
		}
	}
	t.Setenv("HEALTH", "held")
	t.Setenv("PROCESS", "312fbc85-b213-4096-a8f7-ee362959f7ae")
	if err := d.confirmCandidate(candidateProcess{"server", "first"}, instance, readinessDeadline(5)); err == nil {
		t.Fatal("accepted a replacement between inspect and the final probe")
	}
}

func TestFailedLiveCheckDefersHandoffAcrossRestart(t *testing.T) {
	fakeDocker(t, "exit 1")
	previous := deployment{Image: "old"}
	s := &state{Active: deployment{Image: "new", Volume: "committed", UpdaterImage: previous.Image}, running: previous, Policy: defaults(), CommitPhase: verifying}
	s.Policy.Enabled = true
	s.prepareHandoff()
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	disk, err := load()
	if err != nil || disk.Handoff == nil {
		t.Fatal(err)
	}
	if err := disk.finishCommit(); err != nil {
		t.Fatal(err)
	}
	disk, err = load()
	if err != nil || disk.Active != s.Active || disk.Handoff != nil || disk.Policy.Enabled || disk.UpdaterWarning == "" || disk.CommitPhase != "" {
		t.Fatal(disk, err)
	}
}

func TestEmergencyRestoreChecksProjectHelper(t *testing.T) {
	fakeDocker(t, `test "$*" = "ps -q --filter label=p2pstream.updater.helper=project"
	case "$HELPER" in
	error) exit 1;;
	active) echo helper;;
	esac`)
	t.Setenv("COMPOSE_PROJECT_NAME", "project")
	s := &state{Repair: &handoff{}, RecoveryRequired: true}
	for _, state := range []string{"active", "error", "absent"} {
		t.Setenv("HELPER", state)
		if err := s.checkEmergencyRestore(); (err == nil) != (state == "absent") {
			t.Fatal(state, err)
		}
	}
	s.Handoff = &handoff{}
	if err := s.checkEmergencyRestore(); err == nil {
		t.Fatal("restore allowed while replacement pending")
	}
}

func TestReadinessBudgetsIncludeDockerInspection(t *testing.T) {
	fakeDocker(t, `if [ "$1" = "$SLOW" ]; then exec sleep 3; fi
	case "$1" in
	compose) echo server;;
	image) echo expected;;
	inspect) echo expected;;
	esac`)
	d := deployment{Image: "expected", Volume: original}
	s := &state{Active: d}
	for _, slow := range []string{"compose", "inspect"} {
		t.Setenv("SLOW", slow)
		for _, updater := range []bool{false, true} {
			start := time.Now()
			end := start.Add(150 * time.Millisecond)
			var err error
			if updater {
				err = s.awaitUpdater(d, end)
			} else {
				err = d.healthCheckBefore(end, true, "")
			}
			if elapsed := time.Since(start); err == nil || elapsed < 100*time.Millisecond || elapsed > 1500*time.Millisecond {
				t.Fatalf("slow %s, updater %t, elapsed %s, error %v", slow, updater, elapsed, err)
			}
		}
	}
}

func TestRestoreOutcome(t *testing.T) {
	for _, tc := range []struct {
		active, lastError string
		code              int
		text              string
	}{
		{"new", "", 200, "Restored"},
		{"new", "public route unavailable", 200, "Restore committed with a health warning. public route unavailable"},
		{"old", "restore failed", 409, "Rolled back"},
	} {
		result := &pb.ServerUpdatesResponse{ActiveVolume: tc.active, LastError: tc.lastError, Status: "Restored"}
		if tc.active == "old" {
			result.Status = "Rolled back"
		}
		w := httptest.NewRecorder()
		writeRestoreResult(w, "old", result)
		if w.Code != tc.code || strings.TrimSpace(w.Body.String()) != tc.text {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
}

func TestControlSocketDeadlines(t *testing.T) {
	t.Chdir(t.TempDir())
	l, err := net.Listen("unix", "control.sock")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	done := make(chan struct{})
	defer close(done)
	server := &http.Server{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-done })}
	defer server.Close()
	go server.Serve(l)
	old := socketDir
	socketDir = "."
	t.Cleanup(func() { socketDir = old })
	start := time.Now()
	if (&state{}).probeUpdater("v1.0.0", start.Add(150*time.Millisecond)) || time.Since(start) > 1500*time.Millisecond {
		t.Fatal("replacement probe exceeded remaining deadline or accepted a stalled socket")
	}
	err = requestRestoreAt("control.sock", "backup", 150*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "outcome unknown. Inspect status before retrying") {
		t.Fatal(err)
	}
}

func TestRetryUpdaterRequiresPublicHealth(t *testing.T) {
	fakeDocker(t, `case "$*" in
	"image inspect "*updater.schema*) echo 2;;
	"image inspect "*) echo expected;;
	"compose "*" ps "*) echo server;;
	"inspect "*) echo "expected p2pstream-data";;
	"compose "*" exec "*public.example.org) touch public-probed; exit 1;;
	"compose "*" exec "*) echo ready;;
	*) exit 1;;
	esac`)
	repair := &handoff{}
	s := state{Active: deployment{Volume: original, Image: "new"}, running: deployment{Image: "old"}, Policy: defaults(), UpdaterWarning: "keep", Repair: repair}
	s.Policy.HealthHost = "public.example.org"
	s.Policy.TimeoutSeconds = 4
	err := s.run("retry-updater", "")
	if err == nil || !strings.Contains(err.Error(), "public route") || s.Repair != repair || s.UpdaterWarning != "keep" || s.Handoff != nil || s.Policy.Enabled {
		t.Fatal(err, s.UpdaterWarning)
	}
	if _, err := os.Stat("public-probed"); err != nil {
		t.Fatal(err)
	}
}

func TestCommitGateUsesControlVolumeReserve(t *testing.T) {
	t.Chdir(t.TempDir())
	old := socketDir
	socketDir = t.TempDir()
	t.Cleanup(func() { socketDir = old })
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{reserve, socketDir + "/reserve"} {
		if err := write(path, []byte("reserved")); err != nil {
			t.Fatal(err)
		}
	}
	s := state{Active: deployment{Transaction: "committing"}, CommitPhase: releasing}
	if err := s.releaseGate(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{reserve, socketDir + "/reserve"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal(path, err)
		}
	}
	for _, path := range []string{"committed", "hold"} {
		raw, err := os.ReadFile(socketDir + "/" + path)
		if err != nil || string(raw) != "committing" {
			t.Fatal(path, err)
		}
	}
}

func TestManagementBindPreflight(t *testing.T) {
	for _, bind := range []string{"", "0.0.0.0", "127.0.0.1", "localhost", "::"} {
		if err := validateManagementBind(bind); err != nil {
			t.Fatal(bind, err)
		}
	}
	for _, bind := range []string{"192.0.2.1", "::1", "127.0.0.2", "server.internal"} {
		if err := validateManagementBind(bind); err == nil || !strings.Contains(err.Error(), "MANAGEMENT_BIND_ADDRESS") {
			t.Fatal(bind, err)
		}
	}
}

func TestAdoptFloatingChannel(t *testing.T) {
	staging := deployment{Version: "v1.0.1-staging.1", Reference: registry + ":staging"}
	for _, tc := range []struct {
		revision  uint64
		pin, want string
	}{{1, "", "staging"}, {2, "", "stable"}, {1, "v1.0.0", "stable"}} {
		s := state{Policy: defaults(), FollowComposeChannel: tc.revision == 1, Revision: tc.revision, Active: deployment{Version: "v1.0.0", Reference: registry + ":latest"}}
		s.Policy.Pin = tc.pin
		s.adopt(staging)
		if s.Policy.Channel != tc.want || s.Policy.Pin != tc.pin || s.Active != staging {
			t.Fatal(tc, s.Policy)
		}
	}
}

func TestLegacyBackupCorroboration(t *testing.T) {
	fakeDocker(t, `case "$*" in
	"volume inspect "*) exit 0;;
	*source=previous,*) echo "$OLD";;
	*) echo "$LIVE";;
	esac`)
	db := strings.Repeat("a", 64)
	old := db + ":" + strings.Repeat("b", 64)
	live := db + ":" + strings.Repeat("c", 64)
	t.Setenv("OLD", old)
	t.Setenv("LIVE", live)
	s := state{Active: deployment{Volume: "current"}}
	backup := deployment{Volume: "previous"}
	if got, err := s.verifyBackup(backup); err != nil || got != old {
		t.Fatal(got, err)
	}
	backup.DatabaseIdentity = live
	if _, err := s.verifyBackup(backup); err == nil {
		t.Fatal("ignored saved TLS identity")
	}
	backup.DatabaseIdentity = ""
	t.Setenv("LIVE", strings.ReplaceAll(live, "a", "d"))
	if _, err := s.verifyBackup(backup); err == nil {
		t.Fatal("accepted a different database")
	}
}

func TestReplacementComposeDeadline(t *testing.T) {
	fakeDocker(t, `case "$1" in
	inspect) echo /deployment;;
	compose) touch invoked; sleep 4 & wait;;
	esac`)
	start := time.Now()
	_, err := hostComposeBefore(start.Add(250*time.Millisecond), "self", "up", "server-updater")
	if elapsed := time.Since(start); err == nil || elapsed > time.Second {
		t.Fatal("replacement command exceeded its budget", elapsed, err)
	}
	if _, err := os.Stat("invoked"); err != nil {
		t.Fatal("never ran compose", err)
	}
}

func TestUpdaterRestartResetsReadiness(t *testing.T) {
	fakeDocker(t, `case "$1" in
	compose) echo same;;
	inspect) echo sample >> samples
	if [ "$(wc -l < samples)" -le 5 ]; then echo 'target first'; else echo 'target second'; fi;;
	esac`)
	old := socketDir
	socketDir = "."
	t.Cleanup(func() { socketDir = old })
	s := state{Policy: defaults(), Active: deployment{Version: "v2.0.0"}, Handoff: &handoff{Started: time.Now()}}
	c := controller{view: s.snapshot(), self: deployment{Image: "target", Version: "v2.0.0"}}
	l, err := net.Listen("unix", "control.sock")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go http.Serve(l, &c)
	if err = s.awaitUpdater(c.self, readinessDeadline(10)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("samples")
	if err != nil || len(strings.Fields(string(data))) != 12 {
		t.Fatal("expected three fresh samples after restart", string(data), err)
	}
}

func TestCommittedProcessRestartDuringRouteCheck(t *testing.T) {
	fakeDocker(t, `case "$*" in
	"compose "*" ps "*) echo server;;
	"image inspect "*) echo expected;;
	"inspect "*) echo 'expected live P2PSTREAM_UPDATE_TRANSACTION=live';;
	"exec server /app/p2pstream server-health --process")
	  p=0074b882-c136-4f94-9344-5cb958171906
	  if [ -f restarted ]; then p=312fbc85-b213-4096-a8f7-ee362959f7ae; fi
	  if [ ! -e .server-updates/hold ] || grep -q "$p" .server-updates/hold; then
	    echo ready "$p"
	  else
	    echo held "$p"
	    if [ -f restarted ]; then echo held >> replacement; fi
	  fi;;
	"exec server /app/p2pstream server-health public.example.org")
	  if [ -f restarted ]; then echo checked >> routes; else touch restarted; fi
	  echo ready;;
	*) exit 1;;
	esac`)
	old := socketDir
	socketDir = dir
	t.Cleanup(func() { socketDir = old })
	d := deployment{Image: "candidate", Volume: "live", Transaction: "live"}
	if err := write(override, d.config()); err != nil {
		t.Fatal(err)
	}
	s := state{Active: d, Policy: defaults(), CommitPhase: verifying}
	s.Policy.HealthHost = "public.example.org"
	s.Policy.TimeoutSeconds = 15
	if err := s.finishCommit(); err != nil || s.RecoveryRequired || !strings.HasPrefix(s.Health, "Passed") {
		t.Fatal(err, s.Health)
	}
	for _, path := range []string{"replacement", "routes"} {
		raw, err := os.ReadFile(path)
		if err != nil || len(strings.Fields(string(raw))) != 3 {
			t.Fatal("expected three fresh checks after restart", path, string(raw), err)
		}
	}
}

func TestCommittedRouteFailureKeepsVerifiedProcessLive(t *testing.T) {
	fakeDocker(t, `case "$*" in
	"compose "*" ps "*) echo server;;
	"image inspect "*) echo expected;;
	"inspect "*) echo 'expected live P2PSTREAM_UPDATE_TRANSACTION=live';;
	"exec server /app/p2pstream server-health --process")
	  echo ready 0074b882-c136-4f94-9344-5cb958171906;;
	"exec server /app/p2pstream server-health public.example.org")
	  touch route-failed; exit 1;;
	*) exit 1;;
	esac`)
	old := socketDir
	socketDir = dir
	t.Cleanup(func() { socketDir = old })
	d := deployment{Image: "candidate", Volume: "live", Transaction: "live"}
	if err := write(override, d.config()); err != nil {
		t.Fatal(err)
	}
	s := state{Active: d, Policy: defaults(), CommitPhase: verifying, running: deployment{Image: "previous"}}
	s.Policy.HealthHost = "public.example.org"
	s.Policy.TimeoutSeconds = 4
	s.Policy.Enabled = true
	s.prepareHandoff()
	if err := s.finishCommit(); err != nil || s.RecoveryRequired || s.Policy.Enabled || s.Handoff != nil || !strings.Contains(s.LastError, "public route") {
		t.Fatal("expected a warning without recovery or handoff", err, s.LastError)
	}
	if _, err := os.Stat("route-failed"); err != nil {
		t.Fatal("public route was not checked", err)
	}
	if _, err := os.Stat(socketDir + "/hold"); !os.IsNotExist(err) {
		t.Fatal("public route failure blocked subsequent restarts", err)
	}
}

func TestComposeChannelOwnershipSurvivesRestart(t *testing.T) {
	fakeDocker(t, "exit 1")
	stable := deployment{Version: "v1.0.0", Reference: registry + ":latest"}
	staging := deployment{Version: "v1.0.1-staging.1", Reference: registry + ":staging"}
	// Migrate an untouched journal that did not yet track policy ownership.
	s := &state{Active: stable, Policy: defaults(), Revision: 1}
	for _, current := range []deployment{staging, stable} {
		if err := s.save(); err != nil {
			t.Fatal(err)
		}
		revision := s.Revision
		var err error
		s, err = load()
		if err != nil {
			t.Fatal(err)
		}
		s.adopt(current)
		if s.Revision != revision+1 || s.Policy.Channel != current.channel() {
			t.Fatal("manual adoption lost the default channel", s.Policy.Channel, s.Revision)
		}
	}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	c := controller{view: s.snapshot()}
	if _, err := c.request(&pb.ServerUpdatesRequest{Action: "save", Policy: defaults(), Revision: c.view.Revision}); err != nil {
		t.Fatal(err)
	}
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	s.adopt(staging)
	if s.Policy.Channel != "stable" {
		t.Fatal("overrode an explicitly saved channel")
	}
	staging.Reference = registry + ":" + staging.Version
	s.adopt(staging)
	if s.Policy.Pin != staging.Version || s.Policy.Channel != "staging" {
		t.Fatal("exact reference did not initialize a matching pin")
	}
}

func TestCommitRetriesLookupAndReapprovesLateRestart(t *testing.T) {
	fakeDocker(t, `case "$*" in
	"compose "*" ps "*) echo server;;
	"image inspect "*)
	  if [ ! -f retried ]; then touch retried; exit 1; fi
	  echo expected;;
	"inspect "*) echo 'expected live P2PSTREAM_UPDATE_TRANSACTION=live';;
	"exec server /app/p2pstream server-health --process")
	  hold=.server-updates/hold
	  if [ ! -f "$hold" ]; then touch restart; fi
	  if [ ! -f restart ]; then
	    echo ready 0074b882-c136-4f94-9344-5cb958171906
	  else
	    process=312fbc85-b213-4096-a8f7-ee362959f7ae
	    if [ -f approved ] || grep -qs "$process" "$hold"; then
	      touch approved; echo ready "$process"
	    else
	      if [ -f "$hold" ]; then echo held >> checked; fi
	      echo held "$process"
	    fi
	  fi;;
	*) exit 1;;
	esac`)
	old := socketDir
	socketDir = dir
	t.Cleanup(func() { socketDir = old })
	d := deployment{Image: "candidate", Volume: "live", Transaction: "live"}
	if err := write(override, d.config()); err != nil {
		t.Fatal(err)
	}
	s := state{Active: d, Policy: defaults(), CommitPhase: verifying}
	s.Policy.TimeoutSeconds = 15
	if err := s.finishCommit(); err != nil || s.RecoveryRequired || !strings.HasPrefix(s.Health, "Passed") {
		t.Fatal("verification failed", err, s.Health)
	}
	raw, err := os.ReadFile("checked")
	if err != nil || len(strings.Fields(string(raw))) != 3 {
		t.Fatal("late replacement did not receive three fresh checks", string(raw), err)
	}
	if _, err := os.Stat(socketDir + "/hold"); !os.IsNotExist(err) {
		t.Fatal("hold left behind after successful revalidation", err)
	}
}

func TestCommittedDeploymentMismatchStopsBeforeGrant(t *testing.T) {
	fakeDocker(t, `case "$1" in
	compose) echo server;;
	image) echo expected;;
	inspect) echo 'expected wrong P2PSTREAM_UPDATE_TRANSACTION=live';;
	exec) touch probed;;
	esac`)
	d := deployment{Image: "test", Volume: "live", Transaction: "live"}
	if err := write(override, d.config()); err != nil {
		t.Fatal(err)
	}
	if err := d.verifyCommittedProcess(2, ""); err != errDeploymentMismatch {
		t.Fatal("expected deployment mismatch", err)
	}
	if _, err := os.Stat("probed"); !os.IsNotExist(err) {
		t.Fatal("probed mismatched deployment", err)
	}
}
