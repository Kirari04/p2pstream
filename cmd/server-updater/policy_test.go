//go:build linux

package main

import (
	"bytes"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	pb "p2pstream/gen/proto/p2pstream/v1"
)

func instant(value string) time.Time {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return t
}

func TestSchedule(t *testing.T) {
	p := defaults()
	p.Timezone = "Europe/Helsinki"
	p.Windows = []*window{{Days: []uint32{5}, Start: "23:00", End: "03:00"}, {Days: []uint32{1}, Start: "08:00", End: "09:00"}}
	if allowed(p, instant("2026-12-11T21:00:00Z")) {
		t.Fatal("disabled policy")
	}
	p.Enabled = true
	for stamp, want := range map[string]bool{
		"2026-12-11T20:59:59Z": false, "2026-12-11T21:00:00Z": true,
		"2026-12-12T00:59:59Z": true, "2026-12-12T01:00:00Z": false,
		"2026-12-12T22:00:00Z": false, "2026-12-14T06:00:00Z": true,
	} {
		if allowed(p, instant(stamp)) != want {
			t.Error(stamp)
		}
	}
	p.PausedUntil = "2026-12-13T21:00:00Z"
	if allowed(p, instant("2026-12-11T21:00:00Z")) {
		t.Fatal("pause ignored")
	}
	if got := nextWindow(p, instant("2026-12-10T00:00:00Z")); got != "2026-12-14T08:00:00+02:00" {
		t.Error(got)
	}
	p.PausedUntil = ""
	p.Windows = []*window{{Days: []uint32{0}, Start: "03:15", End: "03:45"}}
	if got := nextWindow(p, instant("2026-03-29T00:00:00Z")); got != "2026-04-05T03:15:00+03:00" {
		t.Error("skipped hour", got)
	}
	for _, value := range []string{"2026-10-25T00:30:00Z", "2026-10-25T01:30:00Z"} {
		if !allowed(p, instant(value)) {
			t.Error("repeated hour", value)
		}
	}
}

func TestSelection(t *testing.T) {
	p := defaults()
	for _, tag := range []string{"v1.2.3", "v1.1.9", "v1.3.0", "v1.2.4-staging.1", "v1.2.4+dev", "latest"} {
		if matches(p, "v1.2.3", tag) {
			t.Error(tag)
		}
	}
	if !matches(p, "v1.2.3", "v1.2.10") {
		t.Fatal("numeric patch order")
	}
	p.Scope = "minor"
	if !matches(p, "v1.2.3", "v1.3.0") || matches(p, "v1.2.3", "v2.0.0") {
		t.Fatal("minor scope")
	}
	p.Channel = "staging"
	p.Pin = "v2.0.0-staging.2"
	if validate(p) != nil || !matches(p, "v1.2.3", p.Pin) || matches(p, "v1.2.3", "v1.2.4-staging.1") {
		t.Fatal("pin")
	}
}

func TestControlPolicyPersistsAndRejectsStaleEdits(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s := state{Policy: defaults(), Revision: 1}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	c := controller{view: s.snapshot()}
	send := func(q *pb.ServerUpdatesRequest, want int) {
		t.Helper()
		body, err := proto.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		c.ServeHTTP(w, httptest.NewRequest("POST", "/control", bytes.NewReader(body)))
		if w.Code != want {
			t.Fatalf("got %d, want %d", w.Code, want)
		}
	}
	p := defaults()
	q := &pb.ServerUpdatesRequest{Action: "save", Policy: p, Revision: "1"}
	p.Windows[0].Start = "25:00"
	send(q, 409)
	p.Windows[0].Start = "01:00"
	p.Timezone = "invalid/zone"
	send(q, 409)
	p.Timezone = "Europe/Helsinki"
	send(q, 200)
	send(q, 409)
	disk, err := load()
	if err != nil || !proto.Equal(p, disk.Policy) || disk.Revision != 2 {
		t.Fatal("policy not saved", err)
	}
	send(&pb.ServerUpdatesRequest{Action: "auto"}, 400)
	send(&pb.ServerUpdatesRequest{Action: "install", Target: "latest", Revision: "2"}, 409)
	c.view.Busy = true
	send(&pb.ServerUpdatesRequest{Action: "status"}, 200)
	send(&pb.ServerUpdatesRequest{Action: "check", Revision: "2"}, 409)
}

func TestHealthHostAndBootstrapPins(t *testing.T) {
	p := defaults()
	for _, host := range []string{"localhost", "127.0.0.1", "https://app.example.org", "x.example/path", "x.example:443", "--help"} {
		p.HealthHost = host
		if validate(p) == nil {
			t.Error(host)
		}
	}
	p.HealthHost = "app.example.org"
	if err := validate(p); err != nil {
		t.Fatal(err)
	}
	for ref, exact := range map[string]bool{registry + ":latest": false, registry + ":staging": false, registry + ":v1.0.3": true, registry + "@sha256:abc": true} {
		if (deployment{Reference: ref}).exactReference() != exact {
			t.Error(ref)
		}
	}
}

func TestControlResponseIsBinary(t *testing.T) {
	c := controller{view: (&state{Policy: defaults(), Status: "<status>"}).snapshot()}
	for _, action := range []string{"status", "readiness", "unknown"} {
		req, err := proto.Marshal(&pb.ServerUpdatesRequest{Action: action, Revision: "0"})
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/control", bytes.NewReader(req))
		r.Header.Set("Range", "bytes=0-2")
		r.Header.Set("If-None-Match", "*")
		c.ServeHTTP(w, r)
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s missing nosniff", action)
		}
		if action == "unknown" {
			if w.Code != 409 || w.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
				t.Fatal(w.Code, w.Header())
			}
			continue
		}
		var result pb.ServerUpdatesResponse
		if w.Code != 200 || proto.Unmarshal(w.Body.Bytes(), &result) != nil || action == "status" && result.Status != "<status>" {
			t.Fatal(action, w.Code)
		}
		if w.Header().Get("Content-Type") != "application/octet-stream" || w.Header().Get("Content-Disposition") != `attachment; filename="status.pb"` {
			t.Errorf("%s got %v", action, w.Header())
		}
	}
}
