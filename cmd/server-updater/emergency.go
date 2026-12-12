//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// This socket lives on the updater's private tmpfs. The shared dashboard
// socket must never accept a request to bypass live server checks.
const recoverySocket = "/tmp/p2pstream-recovery.sock"

func (c *controller) listenRecovery() (net.Listener, error) {
	if err := os.Remove(recoverySocket); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	listener, err := net.Listen("unix", recoverySocket)
	if err != nil {
		return nil, err
	}
	if err = os.Chmod(recoverySocket, 0600); err != nil {
		listener.Close()
		return nil, err
	}
	srv := http.Server{Handler: http.HandlerFunc(c.restoreOffline), ReadTimeout: 5 * time.Second, MaxHeaderBytes: 4096}
	go srv.Serve(listener)
	return listener, nil
}

func (c *controller) restoreOffline(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64))
	target := string(raw)
	if r.Method != "POST" || r.URL.Path != "/restore" || err != nil || target == "" {
		http.Error(w, "invalid restore request", 400)
		return
	}
	c.mu.Lock()
	if c.waiting || c.view.Busy {
		c.mu.Unlock()
		http.Error(w, "updater is busy", 409)
		return
	}
	c.view.Busy = true
	c.view.Status = "Preparing emergency restore"
	c.mu.Unlock()
	result := c.runWorker("restore", target, true)
	if result.LastError != "" {
		http.Error(w, result.Status, 409)
		return
	}
	fmt.Fprintln(w, result.Status)
}

// Only the confirmed, private restore path can bypass an unresolved repair.
// Recheck the journal and the project's helper after taking the worker slot.
func (s *state) checkEmergencyRestore() error {
	if s.Pending != nil || s.Handoff != nil || s.CommitPhase != "" {
		return errors.New("wait for updater recovery to finish")
	}
	project := os.Getenv("COMPOSE_PROJECT_NAME")
	if project == "" {
		return errors.New("cannot establish the Compose project")
	}
	helpers, err := dockerTimeout(10*time.Second, "ps", "-q", "--filter", "label="+helperLabel+project)
	if err != nil || helpers != "" {
		return errors.New("cannot confirm that the updater replacement helper is offline")
	}
	return nil
}

func requestRestore(target string) error {
	client := http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", recoverySocket)
	}}}
	res, err := client.Post("http://localhost/restore", "text/plain", strings.NewReader(target))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return errors.New(strings.TrimSpace(string(data)))
	}
	fmt.Print(string(data))
	return nil
}
