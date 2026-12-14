//go:build linux

package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Host-side tests must use the operator's Compose command. The private
// transaction files are readable only by the updater inside its container.
func fixtureCompose(args ...string) (string, error) {
	return docker(append([]string{"compose"}, args...)...)
}

// Opt-in integration test. Use a release-shaped build with the updater and
// Docker CLI included. Isolate all names, credentials, volumes and ports.
func TestComposeAutoSetup(t *testing.T) {
	image := os.Getenv("P2PSTREAM_UPDATER_TEST_IMAGE")
	if image == "" {
		t.Skip("set P2PSTREAM_UPDATER_TEST_IMAGE to a local test build")
	}
	raw, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	project := "sidecar" + uuid.NewString()
	t.Setenv("COMPOSE_PROJECT_NAME", project)
	t.Setenv("P2PSTREAM_IMAGE", image)
	t.Setenv("P2PSTREAM_UPDATER_REPLICAS", "1")
	t.Setenv("MANAGEMENT_BIND_ADDRESS", "0.0.0.0")
	t.Setenv("MANAGEMENT_SETUP_TOKEN", "")
	if err = os.WriteFile(".env", []byte("P2PSTREAM_IMAGE="+image+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	config := strings.Replace(string(raw), "    container_name: p2pstream\n", "", 1)
	config = strings.Replace(config, "    name: p2pstream-data\n", "", 1)
	start, end := strings.Index(config, "    ports:"), strings.Index(config, "    group_add:")
	config = config[:start] + "    ports: [\"127.0.0.1::8081\"]\n" + config[end:]
	if strings.Contains(config, "container_name:") || strings.Contains(config, "name: p2pstream-data") {
		t.Fatal("unisolated Compose fixture")
	}
	if err = os.WriteFile("compose.yaml", []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	defer docker("volume", "rm", project+"_p2pstream-data")
	tracked := map[string]bool{}
	defer func() {
		for name := range tracked {
			removeClone(name)
		}
	}()
	defer fixtureCompose("down", "-v")
	if _, err = fixtureCompose("up", "-d", "--pull", "never"); err != nil {
		t.Fatal(err)
	}
	if err = (deployment{Image: image, Volume: project + "_p2pstream-data"}).healthy(30, false); err != nil {
		t.Fatal(err)
	}
	addr, err := fixtureCompose("port", "p2pstream", "8081")
	if err != nil || !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatal("missing loopback mapping", err)
	}
	jar, _ := cookiejar.New(nil)
	client := http.Client{Timeout: 5 * time.Second, Jar: jar, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	rpc := func(method string, body any) map[string]any {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Post("https://"+addr+"/p2pstream.v1.AgentManagementService/"+method, "application/json", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s failed: %s", method, data)
		}
		var v map[string]any
		if err = json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	password := uuid.NewString()
	token, err := fixtureCompose("exec", "-T", "p2pstream", "cat", "/data/setup-token")
	if err != nil || token == "" {
		t.Fatal("missing first-run setup token", err)
	}
	rpc("SetupAdmin", map[string]string{"username": "fixture", "password": password, "setupToken": token})
	rpc("Login", map[string]string{"username": "fixture", "password": password})
	status := func() map[string]any { return rpc("ServerUpdates", map[string]string{"action": "status"}) }
	result := status()
	policy := result["policy"].(map[string]any)
	if result["revision"] != "1" || policy["enabled"] == true {
		t.Fatal("unexpected initial policy")
	}
	policy["timezone"] = "Europe/Helsinki"
	saved := rpc("ServerUpdates", map[string]any{"action": "save", "policy": policy, "revision": result["revision"]})
	if saved["revision"] != "2" {
		t.Fatal("save failed")
	}
	before, _ := fixtureCompose("ps", "-q", "p2pstream")
	// Simulate a crash after freezing only the base file, before any journal claim.
	if _, err = fixtureCompose("exec", "-T", "server-updater", "sh", "-ec", "echo invalid > "+frozenBase); err != nil {
		t.Fatal(err)
	}
	if _, err = fixtureCompose("restart", "server-updater"); err != nil {
		t.Fatal(err)
	}
	// The host-side readiness probe also uses the frozen files when present.
	// Wait for startup to discard the orphan before using that probe.
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if _, err = os.Stat(frozenBase); os.IsNotExist(err) {
			break
		}
		if err != nil || time.Now().After(end) {
			t.Fatal("updater did not discard orphaned Compose file", err)
		}
	}
	if err = (deployment{Image: image, Volume: project + "_p2pstream-data"}).healthy(20, false); err != nil {
		t.Fatal(err)
	}
	after, _ := fixtureCompose("ps", "-q", "p2pstream")
	if before == "" || before != after || status()["policy"].(map[string]any)["timezone"] != "Europe/Helsinki" {
		t.Fatal("restart changed server or lost policy")
	}
	if _, err = os.Stat(override); !os.IsNotExist(err) {
		t.Fatalf("bootstrap wrote %s", override)
	}

	// Simulate process loss after journaling an update and stopping the server.
	// The updater must recover via Docker from inside its own container.
	rawState, err := fixtureCompose("exec", "-T", "server-updater", "/app/p2pstream-server-updater", "status")
	if err != nil {
		t.Fatal(err)
	}
	var s state
	if err = json.Unmarshal([]byte(rawState), &s); err != nil {
		t.Fatal(err)
	}
	if _, err = fixtureCompose("stop", "server-updater", "p2pstream"); err != nil {
		t.Fatal(err)
	}
	// Optional pair of release images: both servers must start, but the
	// second image's updater must fail to start. Seed offline restore points
	// to exercise the real activation path without publishing test releases.
	var fixtures []deployment
	for _, key := range []string{"P2PSTREAM_UPDATER_NEXT_IMAGE", "P2PSTREAM_UPDATER_BROKEN_IMAGE"} {
		ref := os.Getenv(key)
		if ref == "" {
			break
		}
		raw, err := docker("image", "inspect", "-f", `{{index .RepoDigests 0}} {{index .Config.Labels "org.opencontainers.image.version"}}`, ref)
		if err != nil {
			t.Fatal(err)
		}
		fields := strings.Fields(raw)
		if len(fields) != 2 || !strings.HasPrefix(fields[0], registry+"@sha256:") {
			t.Fatal("expected a release digest")
		}
		d := deployment{Image: fields[0], Version: fields[1], Volume: "p2pstream-update-" + uuid.NewString(), Saved: stamp()}
		if err = s.Active.clone(d.Volume); err != nil {
			t.Fatal(err)
		}
		tracked[d.Volume] = true
		fixtures = append(fixtures, d)
	}
	s.Policy.TimeoutSeconds = 15
	s.Backups = fixtures
	s.Pending = &deployment{Version: "v9.9.9", Volume: "p2pstream-update-" + uuid.NewString()}
	if err = s.save(); err != nil {
		t.Fatal(err)
	}
	if _, err = fixtureCompose("start", "server-updater"); err != nil {
		t.Fatal(err)
	}
	for limit := time.Now().Add(25 * time.Second); time.Now().Before(limit); time.Sleep(time.Second) {
		data, err := fixtureCompose("exec", "-T", "server-updater", "/app/p2pstream-server-updater", "status")
		var current state
		if err == nil && json.Unmarshal([]byte(data), &current) == nil && current.Pending == nil && current.Quarantined == "" {
			if err = s.Active.verifyRunning(); err != nil {
				t.Fatal(err)
			}
			s = current
			break
		}
	}
	if s.Pending != nil {
		t.Fatal("sidecar did not recover an interrupted update")
	}
	if len(fixtures) > 0 {
		addr, err = fixtureCompose("port", "p2pstream", "8081")
		if err != nil {
			t.Fatal(err)
		}
		// Check both fields omitted by Compose hashes and a change to the
		// updater itself, including when host and container use different CLIs.
		for i, drift := range []string{
			strings.Replace(config, "\n  updater-control:\n", "\n  updater-control:\n    name: "+project+"-other\n", 1),
			strings.Replace(config, "scale: ${P2PSTREAM_UPDATER_REPLICAS:-1}", "scale: 0", 1),
			strings.Replace(config, "HOME: /tmp", "HOME: /other", 1),
		} {
			id, err := fixtureCompose("ps", "-q", "p2pstream")
			if err != nil || id == "" {
				t.Fatal("missing server before drift check", err)
			}
			started, err := docker("inspect", "-f", "{{.State.StartedAt}}", id)
			if err != nil || started == "" {
				t.Fatal("cannot read server start time", err)
			}
			if err = os.WriteFile("compose.yaml", []byte(drift), 0600); err != nil {
				t.Fatal(err)
			}
			v := status()
			rpc("ServerUpdates", map[string]any{"action": "restore", "target": fixtures[0].Saved, "revision": v["revision"]})
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(time.Second) {
				v = status()
				if v["busy"] != true {
					break
				}
			}
			reason, _ := v["lastError"].(string)
			if !strings.Contains(reason, []string{"control volume changed", "one server and one updater", "Updater settings differ"}[i]) || v["busy"] == true {
				t.Fatal("unexpected drift check result", v)
			}
			if err = os.WriteFile("compose.yaml", []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			after, _ := fixtureCompose("ps", "-q", "p2pstream")
			current, err := docker("inspect", "-f", "{{.State.StartedAt}}", after)
			if err != nil || id != after || started != current {
				t.Fatal("server changed during drift check", err)
			}
			s.Revision++
		}
	}
	for i, d := range fixtures {
		addr, err = fixtureCompose("port", "p2pstream", "8081")
		if err != nil {
			t.Fatal(err)
		}
		before := status()
		rpc("ServerUpdates", map[string]any{"action": "restore", "target": d.Saved, "revision": before["revision"]})
		for limit := time.Now().Add(60 * time.Second); time.Now().Before(limit); time.Sleep(time.Second) {
			data, err := fixtureCompose("exec", "-T", "server-updater", "/app/p2pstream-server-updater", "status")
			var current state
			if err != nil || json.Unmarshal([]byte(data), &current) != nil {
				continue
			}
			if current.Pending != nil {
				tracked[current.Pending.Volume] = true
			}
			if !isOriginal(current.Active.Volume) {
				tracked[current.Active.Volume] = true
			}
			if current.Handoff == nil && current.Pending == nil && current.Revision > s.Revision {
				s = current
				break
			}
		}
		if s.Active.Image != d.Image || s.Active.UpdaterImage != fixtures[0].Image || (s.UpdaterWarning != "") != (i == 1) {
			t.Fatalf("unexpected handoff result: %+v %s", s.Active, s.Status)
		}
		addr, err = fixtureCompose("port", "p2pstream", "8081")
		if err != nil {
			t.Fatal(err)
		}
		view := status()
		if view["updaterVersion"] != fixtures[0].Version || view["current"] != d.Version || view["busy"] == true || view["policy"].(map[string]any)["timezone"] != "Europe/Helsinki" {
			t.Fatal(view)
		}
		if err := s.Active.verifyRunning(); err != nil {
			t.Fatal(err)
		}
		waitHelperRemoved(t, project)
		if i == 1 {
			if view["updaterWarning"] == nil {
				t.Fatal("missing recovery warning")
			}
			serverID, err := fixtureCompose("ps", "-q", "p2pstream")
			if err != nil || serverID == "" {
				t.Fatal("server unavailable")
			}
			rpc("ServerUpdates", map[string]any{"action": "retry-updater", "target": d.Version, "revision": view["revision"]})
			interruptReplacement(t, project, d.Image, fixtures[0].Image)
			waitHelperRemoved(t, project)
			after, err := fixtureCompose("ps", "-q", "p2pstream")
			if err != nil || after != serverID {
				t.Fatal("helper restarted the server")
			}
			recovered := status()
			if warning, _ := recovered["updaterWarning"].(string); !strings.Contains(warning, "interrupted") || recovered["updaterVersion"] != fixtures[0].Version || recovered["revision"] == view["revision"] || recovered["busy"] == true {
				t.Fatal(recovered)
			}
		}
	}
	if len(fixtures) > 0 {
		// Interrupt an activation with a damaged previous database. Rollback
		// must finish and keep the private restore socket available.
		if !tracked[s.Active.Volume] || !strings.HasPrefix(s.Active.Volume, "p2pstream-update-") || s.Backups[0].DatabaseIdentity == "" {
			t.Fatal("expected isolated candidate and verified recovery point")
		}
		raw, err := fixtureCompose("exec", "-T", "server-updater", "/app/p2pstream-server-updater", "status")
		if err != nil {
			t.Fatal(err)
		}
		var interrupted state
		if err = json.Unmarshal([]byte(raw), &interrupted); err != nil || interrupted.Active != s.Active || interrupted.Handoff != nil {
			t.Fatal("unexpected state before emergency restore", err)
		}
		if _, err = fixtureCompose("stop", "server-updater", "p2pstream"); err != nil {
			t.Fatal(err)
		}
		if _, err = docker("run", "--rm", "--network", "none", "--user", "0", "--mount", "source="+s.Active.Volume+",target=/data", "--entrypoint", "/bin/sh", image, "-ec", "test -s /data/p2pstream.db && echo invalid >/data/p2pstream.db"); err != nil {
			t.Fatal(err)
		}
		interrupted.Pending = &deployment{Version: "v9.9.9", Volume: "p2pstream-update-" + uuid.NewString()}
		interrupted.Policy.Enabled = true
		interrupted.Policy.Retain = 1
		interrupted.Repair = &handoff{Previous: deployment{Image: interrupted.Active.UpdaterImage}}
		if err = interrupted.save(); err != nil {
			t.Fatal(err)
		}
		if _, err = fixtureCompose("start", "server-updater"); err != nil {
			t.Fatal(err)
		}
		var degraded bool
		for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(time.Second) {
			data, err := fixtureCompose("exec", "-T", "server-updater", "/app/p2pstream-server-updater", "status")
			var current state
			if err == nil && json.Unmarshal([]byte(data), &current) == nil && current.RecoveryRequired && current.Pending == nil && !current.Policy.Enabled {
				degraded = true
				break
			}
		}
		if !degraded {
			t.Fatal("updater did not finish unhealthy rollback")
		}
		if _, err = fixtureCompose("stop", "p2pstream"); err != nil {
			t.Fatal(err)
		}
		target := s.Backups[0]
		if _, err = fixtureCompose("exec", "-T", "server-updater", "/app/p2pstream-server-updater", "restore", target.Saved); err == nil {
			t.Fatal("unconfirmed restore")
		}
		result, err := fixtureCompose("exec", "-T", "server-updater", "/app/p2pstream-server-updater", "restore", target.Saved, "--confirm")
		if err != nil || !strings.Contains(result, "Restored") {
			t.Fatal(result, err)
		}
		raw, err = fixtureCompose("exec", "-T", "server-updater", "/app/p2pstream-server-updater", "status")
		if err != nil {
			t.Fatal(err)
		}
		var disk state
		if err = json.Unmarshal([]byte(raw), &disk); err != nil {
			t.Fatal(err)
		}
		tracked[disk.Active.Volume] = true
		if disk.Active.Image != target.Image || disk.Active.Volume == target.Volume || len(disk.Backups) == 0 || disk.Backups[0].Volume != target.Volume || disk.Repair != nil || disk.Policy.Enabled || disk.RecoveryRequired || disk.Handoff != nil {
			t.Fatal(disk)
		}
		if _, err = disk.verifyBackup(target); err != nil {
			t.Fatal("lost the verified recovery point", err)
		}
		if _, err = docker("volume", "inspect", s.Active.Volume); err != nil {
			t.Fatal("deleted damaged volume", err)
		}
		if err = disk.Active.healthy(15, false); err != nil {
			t.Fatal(err)
		}
	}
}

func projectHelper(t *testing.T, project string) string {
	t.Helper()
	id, err := docker("ps", "-aq", "--filter", "label="+helperLabel+project)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func waitHelperRemoved(t *testing.T, project string) {
	t.Helper()
	for limit := time.Now().Add(25 * time.Second); time.Now().Before(limit); time.Sleep(time.Second) {
		if projectHelper(t, project) == "" {
			return
		}
	}
	t.Fatal("temporary replacement helper still exists")
}

func interruptReplacement(t *testing.T, project, broken, working string) {
	t.Helper()
	for limit := time.Now().Add(15 * time.Second); time.Now().Before(limit); time.Sleep(500 * time.Millisecond) {
		helper := projectHelper(t, project)
		if helper == "" {
			continue
		}
		id, err := fixtureCompose("ps", "-a", "-q", "server-updater")
		if err != nil || id == "" {
			continue
		}
		image, err := docker("inspect", "-f", "{{.Config.Image}}", id)
		if err != nil || image != broken {
			continue
		}
		// Freeze the sole journal writer before inspecting the checkpoint.
		// Its ordinary rollback must still be pending when we restart it.
		if _, err := docker("pause", helper); err != nil {
			t.Fatal(err)
		}
		resumed := false
		defer func() {
			if !resumed {
				docker("unpause", helper)
			}
		}()
		raw, err := docker("run", "--rm", "--network", "none", "--pull", "never", "--user", "0", "--volumes-from", helper+":ro", "--workdir", "/deployment", "--entrypoint", "/app/p2pstream-server-updater", working, "status")
		var disk state
		if err != nil || json.Unmarshal([]byte(raw), &disk) != nil || disk.Handoff == nil || !disk.Handoff.Attempted || disk.Handoff.Restores != 0 || disk.Active.Image != broken {
			t.Fatal("replacement was no longer awaiting readiness", err)
		}
		if _, err := docker("restart", "-t", "0", helper); err != nil {
			t.Fatal(err)
		}
		resumed = true
		return
	}
	t.Fatal("did not observe updater replacement")
}

// Simulate the original split-volume failure independently of preflight.
// The candidate sees an empty control mount even though the updater has a hold.
func TestCandidateRejectsWritesOnWrongControlVolume(t *testing.T) {
	image := os.Getenv("P2PSTREAM_UPDATER_TEST_IMAGE")
	if image == "" {
		t.Skip("requires a local release fixture")
	}
	name := "gate-" + uuid.NewString()
	control := t.TempDir()
	if err := os.Chmod(control, 0755); err != nil {
		t.Fatal(err)
	}
	transaction := uuid.NewString()
	setupToken := uuid.NewString()
	_, err := docker("run", "--pull", "never", "--name", name, "-d", "--read-only", "--tmpfs", "/tmp",
		"-p", "127.0.0.1::8081", "--mount", "type=bind,source="+control+",target="+controlTarget+",readonly",
		"-e", "P2PSTREAM_UPDATE_TRANSACTION="+transaction, "-e", "MANAGEMENT_SETUP_TOKEN="+setupToken, image)
	if err != nil {
		t.Fatal(err)
	}
	defer docker("rm", "-fv", name)
	address, err := docker("port", name, "8081")
	if err != nil || !strings.HasPrefix(address, "127.0.0.1:") {
		t.Fatal("missing loopback port", err)
	}
	client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	body, err := json.Marshal(map[string]string{"username": "fixture", "password": uuid.NewString(), "setupToken": setupToken})
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		id, want string
		code     int
	}{{"", "held", 503}, {"previous", "held", 503}, {transaction, "ready", 200}} {
		if step.id != "" {
			if err = os.WriteFile(control+"/committed", []byte(step.id), 0644); err != nil {
				t.Fatal(err)
			}
			time.Sleep(500 * time.Millisecond)
		}
		var result string
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(time.Second) {
			result, err = docker("exec", name, "/app/p2pstream", "server-health")
			if err == nil && result == step.want {
				break
			}
		}
		if result != step.want {
			t.Fatalf("expected %s, got %s (%v)", step.want, result, err)
		}
		resp, err := client.Post("https://"+address+"/p2pstream.v1.AgentManagementService/SetupAdmin", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != step.code {
			t.Fatalf("SetupAdmin returned %d, want %d", resp.StatusCode, step.code)
		}
	}
}
