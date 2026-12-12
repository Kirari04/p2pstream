//go:build linux

package main

import (
	"os"
	"strings"
	"testing"

	pb "p2pstream/gen/proto/p2pstream/v1"
)

func TestHandoffLocksWritesAndReloadsResult(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	previous := deployment{Image: registry + "@sha256:" + strings.Repeat("a", 64), Version: "v1.0.0"}
	active := deployment{Image: registry + "@sha256:" + strings.Repeat("b", 64), Version: "v1.0.1", UpdaterImage: previous.Image, Volume: "copy"}
	s := state{Active: active, running: previous, Policy: defaults(), Revision: 4}
	s.prepareHandoff()
	if s.Handoff == nil || s.Handoff.Previous != previous {
		t.Fatal("missing recovery identity")
	}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	c := controller{self: previous, waiting: true}
	for _, action := range []string{"save", "auto", "install", "retry-updater", "restore", "check"} {
		if _, err := c.request(&pb.ServerUpdatesRequest{Action: action, Revision: "4"}); err == nil || err.Error() != "updater is busy" {
			t.Fatal(action, err)
		}
	}
	status := func() *pb.ServerUpdatesResponse {
		t.Helper()
		res, err := c.request(&pb.ServerUpdatesRequest{Action: "status"})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if v := status(); !v.Busy || v.UpdaterVersion != previous.Version || v.Current != active.Version {
		t.Fatal(v)
	}
	s.Handoff = nil
	s.UpdaterWarning = "previous updater restored"
	s.Revision++
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if v := status(); v.Busy || v.Revision != "5" || v.UpdaterWarning != s.UpdaterWarning {
		t.Fatal(v)
	}
	if _, err := c.request(&pb.ServerUpdatesRequest{Action: "retry-updater", Revision: "5", Target: "v9.9.9"}); err == nil {
		t.Fatal("accepted arbitrary target")
	}
	if !strings.Contains(string(active.config()), "server-updater:\n    image: \""+previous.Image+"\"") {
		t.Fatal("override did not preserve the previous updater")
	}
	s.running = active
	s.prepareHandoff()
	if s.Handoff != nil || s.UpdaterWarning != "" {
		t.Fatal("unnecessary replacement")
	}
}
