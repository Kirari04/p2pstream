//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"p2pstream/internal/releaseversion"
)

const (
	dir      = ".server-updates"
	override = "compose.override.yaml"
	original = "p2pstream-data"
)

var socketDir = "/run/p2pstream-updates"

type deployment struct {
	DatabaseIdentity                  string `json:",omitempty"`
	Image, Version, Volume, Reference string
	Saved, UpdaterImage, Transaction  string
}

// A zero deadline is for ordinary operations such as copying a data volume.
func remaining(deadline time.Time) time.Duration {
	if deadline.IsZero() {
		return 15 * time.Minute
	}
	return time.Until(deadline)
}

func readinessDeadline(seconds uint32) time.Time {
	return time.Now().Add(time.Duration(seconds) * time.Second)
}

func docker(args ...string) (string, error) {
	return dockerTimeout(15*time.Minute, args...)
}

func dockerTimeout(timeout time.Duration, args ...string) (string, error) {
	if timeout <= 0 {
		return "", context.DeadlineExceeded
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	// Compose runs as a CLI plugin. Cancel the plugin with its parent so a
	// timed-out replacement cannot continue alongside rollback.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	data, err := cmd.Output()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			log.Printf("docker %s: %s", args[0], e.Stderr)
		}
		return "", fmt.Errorf("docker %s failed (see server-updater logs)", args[0])
	}
	return strings.TrimSpace(string(data)), nil
}

func compose(args ...string) (string, error) {
	return composeTimeout(15*time.Minute, args...)
}

func composeTimeout(timeout time.Duration, args ...string) (string, error) {
	files := []string{"compose", "-f", "compose.yaml"}
	if _, err := os.Stat(frozenBase); err == nil {
		files = []string{"compose", "--project-directory", ".", "--env-file", frozenEnv, "-f", frozenBase}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if _, err := os.Stat(override); err == nil {
		files = append(files, "-f", override)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	return dockerTimeout(timeout, append(files, args...)...)
}

func (d deployment) config() []byte {
	gate := ""
	if d.Transaction != "" {
		gate = fmt.Sprintf("    environment:\n      P2PSTREAM_UPDATE_TRANSACTION: %q\n", d.Transaction)
	}
	updater := ""
	if d.UpdaterImage != "" {
		updater = fmt.Sprintf("  server-updater:\n    image: %q\n", d.UpdaterImage)
	}
	return fmt.Appendf(nil, `# Managed by p2pstream-server-updater
services:
  p2pstream:
    image: "%s"
%s    volumes:
      - updater-data:/data
%svolumes:
  updater-data:
    external: true
    name: "%s"
`, d.Image, gate, updater, d.Volume)
}

func (d deployment) up() error {
	if _, err := docker("volume", "inspect", d.Volume); err != nil {
		return err
	}
	if err := write(override, d.config()); err != nil {
		return err
	}
	return d.startService()
}

func probe(timeout time.Duration, host string) (string, error) {
	args := []string{"exec", "-T", "p2pstream", "/app/p2pstream", "server-health"}
	if host != "" {
		args = append(args, host)
	}
	return composeTimeout(min(timeout, 5*time.Second), args...)
}

func (d deployment) verifyRunning() error { return d.verifyServer(false) }

func serverID(offline bool) (string, error) {
	return serverIDBefore(offline, time.Time{})
}

func serverIDBefore(offline bool, deadline time.Time) (string, error) {
	flag := "-q"
	if offline {
		flag = "-aq"
	}
	return composeTimeout(remaining(deadline), "ps", flag, "p2pstream")
}

func (d deployment) verifyServer(offline bool) error {
	_, err := d.verifiedServerID(offline, time.Time{})
	return err
}

var errDeploymentMismatch = errors.New("running image, volume or update transaction changed. Check the deployment on the host")
var errOverrideChanged = errors.New("Compose override changed; check deployment on host")

func (d deployment) verifiedServerID(offline bool, deadline time.Time) (string, error) {
	raw, err := os.ReadFile(override)
	// A fresh installation keeps the original channel tag until its first update.
	if !(os.IsNotExist(err) && isOriginal(d.Volume)) && (err != nil || string(raw) != string(d.config())) {
		return "", errOverrideChanged
	}
	id, err := serverIDBefore(offline, deadline)
	if err != nil || id == "" || strings.Contains(id, "\n") {
		return "", errors.New("expected one Compose server container")
	}
	expected, err := dockerTimeout(remaining(deadline), "image", "inspect", "-f", `{{.Id}}`, d.Image)
	if err != nil {
		return "", err
	}
	actual, err := dockerTimeout(remaining(deadline), "inspect", "-f", `{{.Image}} {{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}{{range .Config.Env}}{{if eq (index (split . "=") 0) "P2PSTREAM_UPDATE_TRANSACTION"}} {{.}}{{end}}{{end}}`, id)
	want := expected + " " + d.Volume
	if d.Transaction != "" {
		want += " P2PSTREAM_UPDATE_TRANSACTION=" + d.Transaction
	}
	if err != nil {
		return "", err
	}
	if actual != want {
		return "", errDeploymentMismatch
	}
	return id, nil
}

var readinessFailure = errors.New("server failed readiness checks")

func (d deployment) healthy(timeout uint32, held bool) error {
	return d.healthCheck(timeout, held, "")
}

func (d deployment) healthCheck(timeout uint32, held bool, host string) error {
	return d.healthCheckBefore(readinessDeadline(timeout), held, host)
}

func (d deployment) healthCheckBefore(end time.Time, held bool, host string) error {
	if _, err := d.verifiedServerID(false, end); err != nil {
		return err
	}
	want := "ready"
	if held {
		want = "held"
	}
	successes := 0
	for ; time.Now().Before(end); time.Sleep(min(time.Second, time.Until(end))) {
		if result, err := probe(time.Until(end), host); err == nil && (result == want || !held && result == "busy") {
			successes++
			if successes == 3 && time.Now().Before(end) {
				return nil
			}
		} else {
			successes = 0
		}
	}
	return readinessFailure
}

func (d deployment) checkImage() error { return d.checkImageBefore(time.Time{}) }
func (d deployment) checkImageBefore(deadline time.Time) error {
	version, err := dockerTimeout(remaining(deadline), "image", "inspect", "-f", `{{index .Config.Labels "org.opencontainers.image.version"}}`, d.Image)
	if err != nil || version != d.Version {
		return errors.New("local image missing or version mismatch")
	}
	return nil
}

// Only switch between updater builds that agree on the journal they write.
// Both the helper and its rollback target must still be able to read it.
func (d deployment) checkSchema() error { return d.checkSchemaBefore(time.Time{}) }
func (d deployment) checkSchemaBefore(deadline time.Time) error {
	schema, err := dockerTimeout(remaining(deadline), "image", "inspect", "-f", `{{index .Config.Labels "io.p2pstream.updater.schema"}}`, d.Image)
	if err != nil || schema != strconv.Itoa(journalSchema) {
		return errors.New("incompatible updater journal format in " + d.Version)
	}
	return nil
}

func (d deployment) preflight(reportDisk *string) error {
	if _, err := docker("volume", "inspect", d.Volume); err != nil {
		return err
	}
	report, err := docker("run", "--rm", "--network", "none", "--read-only", "--user", "0", "--mount", "source="+d.Volume+",target=/data,readonly", "--entrypoint", "/bin/sh", d.Image, "-ec", "du -sk /data && df -Pk /data")
	if err != nil {
		return err
	}
	lines := strings.Split(report, "\n")
	if len(lines) < 3 || len(strings.Fields(lines[0])) < 1 || len(strings.Fields(lines[len(lines)-1])) < 4 {
		return errors.New("cannot determine available disk space")
	}
	used, e1 := strconv.ParseUint(strings.Fields(lines[0])[0], 10, 64)
	free, e2 := strconv.ParseUint(strings.Fields(lines[len(lines)-1])[3], 10, 64)
	if e1 != nil || e2 != nil {
		return errors.New("cannot read volume usage")
	}
	*reportDisk = fmt.Sprintf("%d MiB free · %d MiB required", free/1024, (used+1023)/1024+256)
	if free < used+256*1024 {
		return errors.New("need space for a data copy plus 256 MiB")
	}
	return nil
}

func (d deployment) clone(dest string) error {
	if _, err := docker("volume", "inspect", d.Volume); err != nil {
		return err
	}
	if _, err := docker("volume", "create", "--label", "p2pstream.server-updater=true", dest); err != nil {
		return err
	}
	_, err := docker("run", "--rm", "--network", "none", "--user", "0", "--read-only", "--mount", "source="+d.Volume+",target=/data,readonly", "--mount", "source="+dest+",target=/copy", "--entrypoint", "/bin/cp", d.Image, "-a", "/data/.", "/copy/")
	return err
}

func isOriginal(name string) bool {
	return name == original || name == os.Getenv("COMPOSE_PROJECT_NAME")+"_"+original
}

func removeClone(name string) error {
	if isOriginal(name) {
		return nil
	}
	if !strings.HasPrefix(name, "p2pstream-update-") {
		return errors.New("unmanaged volume")
	}
	owned, err := docker("volume", "inspect", "-f", `{{index .Labels "p2pstream.server-updater"}}`, name)
	if err != nil || owned != "true" {
		return errors.New("cannot verify backup volume ownership")
	}
	_, err = docker("volume", "rm", name)
	return err
}

// Bootstrap reads the existing service without stopping it or rewriting
// its Compose configuration. Only a managed activation creates an override.
func bootstrap() error {
	for _, path := range []string{override, "compose.override.yml", "docker-compose.override.yml", "docker-compose.override.yaml"} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return fmt.Errorf("cannot initialize with an existing %s", path)
		}
	}
	d, err := discover(false)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	p := defaults()
	p.Channel = d.channel()
	if d.exactReference() {
		p.Pin = d.Version
	}
	s := state{Active: d, Policy: p, FollowComposeChannel: true, Revision: 1, Status: "Automatic updates off"}
	return s.save()
}

func discover(offline bool) (deployment, error) {
	var d deployment
	id, err := serverID(offline)
	if err != nil || id == "" {
		return d, errors.New("waiting for the Compose server")
	}
	raw, err := docker("inspect", id)
	if err != nil {
		return d, err
	}
	var rows []struct {
		Image  string
		Config struct {
			Image  string
			Env    []string
			Labels map[string]string
		}
		Mounts []struct {
			Type, Destination, Name string
			RW                      bool
		}
	}
	if err = json.Unmarshal([]byte(raw), &rows); err != nil || len(rows) != 1 {
		return d, errors.New("cannot inspect server")
	}
	c := rows[0]
	project := os.Getenv("COMPOSE_PROJECT_NAME")
	if project == "" || c.Config.Labels["com.docker.compose.project"] != project || c.Config.Labels["com.docker.compose.service"] != "p2pstream" {
		return d, errors.New("unexpected Compose project or service")
	}
	var control bool
	for _, m := range c.Mounts {
		switch {
		case m.Type == "volume" && m.Destination == "/data" && m.RW:
			d.Volume = m.Name
		case m.Type == "volume" && m.Destination == "/run/p2pstream-updates" && !m.RW:
			control = m.Name == project+"_updater-control"
		}
	}
	if len(c.Mounts) != 2 || !isOriginal(d.Volume) || !control {
		return d, errors.New("requires standard server data and control volumes")
	}
	for _, v := range c.Config.Env {
		if strings.HasPrefix(v, "DATABASE_URL=") || strings.HasPrefix(v, "CONFIG_DIR=") && v != "CONFIG_DIR=/data" {
			return d, errors.New("external database or configuration unsupported")
		}
	}
	d.Reference = c.Config.Image
	d.Version = c.Config.Labels["org.opencontainers.image.version"]
	digests, err := docker("image", "inspect", "-f", `{{range .RepoDigests}}{{println .}}{{end}}`, c.Image)
	if err != nil {
		return d, err
	}
	for _, digest := range strings.Fields(digests) {
		if strings.HasPrefix(digest, registry+"@sha256:") {
			d.Image = digest
			break
		}
	}
	if d.Image == "" || !releaseversion.Valid(d.Version) {
		return d, errors.New("requires a released GHCR image")
	}
	return d, nil
}

func write(path string, data []byte) error {
	return publish(path, data, true)
}

func publish(path string, data []byte, replace bool) error {
	parent := filepath.Dir(path)
	f, err := os.CreateTemp(parent, ".write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	// Deployment metadata and the transaction ID are public to the server.
	// The host Compose client must be able to read it as the deployment owner.
	if path == override || path == recoveryConfig || path == socketDir+"/committed" || path == socketDir+"/hold" {
		if err = f.Chmod(0644); err != nil {
			f.Close()
			return err
		}
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if replace {
		err = os.Rename(f.Name(), path)
	} else {
		// Never overwrite a file created concurrently by an operator.
		err = os.Link(f.Name(), path)
	}
	if err != nil {
		return err
	}
	return syncDir(parent)
}

func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
