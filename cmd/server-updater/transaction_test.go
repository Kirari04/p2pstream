//go:build linux

package main

import (
	"os"
	"strings"
	"testing"
	"time"

	pb "p2pstream/gen/proto/p2pstream/v1"
)

func fakeDocker(t *testing.T, script string) {
	t.Helper()
	t.Chdir(t.TempDir())
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile("docker", []byte("#!/bin/sh\nset -eu\n"+script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", cwd+":"+os.Getenv("PATH"))
}

func TestRecoveryReusesPreparedFile(t *testing.T) {
	fakeDocker(t, `test ! -f .server-updates/reserve
 test -f compose.override.yaml`)
	active := deployment{Volume: "good", Image: "previous"}
	if err := write(reserve, []byte("space")); err != nil {
		t.Fatal(err)
	}
	if err := write(recoveryConfig, active.config()); err != nil {
		t.Fatal(err)
	}
	prior, err := os.Stat(recoveryConfig)
	if err != nil {
		t.Fatal(err)
	}
	if err = write(override, []byte("candidate")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = active.restoreService(); err != nil {
			t.Fatal(err)
		}
		current, err := os.Stat(override)
		if err != nil || !os.SameFile(prior, current) {
			t.Fatal("rollback allocated a new file", err)
		}
	}
}

func TestComposeV2UpdaterHash(t *testing.T) {
	// Compose 5.8.1 config --format json and Compose 2.38.2 config --hash
	// for the same service with the standard socket, deployment and control mounts.
	const hash = "b34849349fb566e890ec81c2afd1907047ff4da5232e415f777a8fcb902ab224"
	const model = `{"services":{"server-updater":{
		"scale":1,"command":null,"entrypoint":null,"image":"updater:test","networks":{"default":null},
		"volumes":[
			{"type":"bind","source":"/var/run/docker.sock","target":"/var/run/docker.sock","bind":{"create_host_path":false}},
			{"type":"bind","source":"/srv/test","target":"/deployment","bind":{}},
			{"type":"volume","source":"updater-control","target":"/run/p2pstream-updates","volume":{}}
		]
	}}}`
	if !matchesComposeV2Updater(model, hash) {
		t.Fatal("identical service rejected across Compose versions")
	}
	for _, change := range [][2]string{
		{"updater:test", "updater:other"},
		{"/srv/test", "/srv/other"},
		{"false", "true"},
		{`"bind":{}`, `"bind":{"propagation":"shared"}`},
		{`"command":null`, `"command":["other"]`},
	} {
		if matchesComposeV2Updater(strings.Replace(model, change[0], change[1], 1), hash) {
			t.Fatalf("accepted changed service %v", change)
		}
	}
}

func TestHelperWatchdog(t *testing.T) {
	fakeDocker(t, `case "$1" in
 ps) echo "$STATE";;
 inspect) echo 2000-01-01T00:00:00Z;;
 *) echo "$1" >> calls;;
 esac`)
	s := state{Policy: defaults(), Handoff: &handoff{Name: "p2pstream-replace-test", Started: time.Now().Add(-time.Hour)}}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	c := controller{waiting: true}
	for _, status := range []string{"exited", "", "running"} {
		t.Setenv("STATE", status)
		c.watchHelper()
	}
	s.Handoff = nil
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	c.watchHelper()
	raw, err := os.ReadFile("calls")
	if err != nil || strings.Join(strings.Fields(string(raw)), ",") != "start,run,restart" {
		t.Fatal(string(raw), err)
	}
}

func TestAutomaticFailureBackoffSurvivesRestart(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s := state{Policy: defaults()}
	s.Policy.Enabled = true
	s.failed("disk full")
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := load()
	if err != nil {
		t.Fatal(err)
	}
	c := controller{view: loaded.snapshot()}
	if v, err := c.request(&pb.ServerUpdatesRequest{Action: "auto"}); v != nil || err != nil || c.view.Busy || c.view.Quarantined != "" {
		t.Fatal(v, err)
	}
}

func TestMissingOverrideRequiresMatchingCommitAndOwnership(t *testing.T) {
	fakeDocker(t, `case "$*" in
		"volume inspect "*) echo "$OWNED";;
		"compose "*" ps "*) echo server;;
		"image inspect "*) echo expected;;
		"inspect "*) echo "expected p2pstream-update-live P2PSTREAM_UPDATE_TRANSACTION=$TRANSACTION";;
		*) exit 1;;
	esac`)
	old := socketDir
	socketDir = dir
	t.Cleanup(func() { socketDir = old })
	const volume = "p2pstream-update-live"
	s := state{Active: deployment{Volume: volume, Image: "current", Transaction: volume}, Policy: defaults()}
	t.Setenv("TRANSACTION", volume)
	for _, tc := range []struct{ marker, owned string }{{"wrong", "true"}, {volume, "false"}, {volume, "true"}} {
		t.Setenv("OWNED", tc.owned)
		if err := write(dir+"/committed", []byte(tc.marker)); err != nil {
			t.Fatal(err)
		}
		err := s.checkDeployment()
		if tc.marker != volume || tc.owned != "true" {
			if _, stat := os.Stat(override); err == nil || !os.IsNotExist(stat) {
				t.Fatal("regenerated unverified deployment")
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TRANSACTION", "wrong")
	if err := s.checkDeployment(); err == nil {
		t.Fatal("accepted wrong transaction on correct image and volume")
	}
	if err := write(override, []byte("operator settings")); err != nil {
		t.Fatal(err)
	}
	if err := s.checkDeployment(); err == nil {
		t.Fatal("accepted edited file")
	}
	if err := publish(override, s.Active.config(), false); !os.IsExist(err) {
		t.Fatal("overwrote a concurrent edit", err)
	}
	if raw, err := os.ReadFile(override); err != nil || string(raw) != "operator settings" {
		t.Fatal("lost operator settings", err)
	}
}

func TestSourceFailureDistinguishesDockerAndInvalidCredentials(t *testing.T) {
	fakeDocker(t, `case "$1" in
		volume) exit 0;;
		run) test "$RESULT" != "transport"; echo "$RESULT";;
		*) exit 1;;
	esac`)
	for _, result := range []string{"transport", "invalid", "invalid-tls"} {
		t.Setenv("RESULT", result)
		s := state{Policy: defaults()}
		s.Policy.Enabled = true
		_, err := s.databaseIdentity("active")
		if err == nil {
			t.Fatal("accepted", result)
		}
		s.failed(s.sourceFailure(err).Error())
		if err = s.save(); err != nil {
			t.Fatal(err)
		}
		disk, err := load()
		if err != nil || disk.Policy.Enabled != (result == "transport") || (disk.RetryAt != "") != disk.Policy.Enabled {
			t.Fatal(result, err, disk)
		}
	}
}
