//go:build linux

package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

var errInvalidData = errors.New("missing, corrupt or unrecognized database, database key or agent credentials")
var errInvalidTLS = errors.New("management TLS certificate or key validation failed")
var errIdentityChanged = errors.New("candidate database or management TLS identity changed during copy or startup")

// Always use the working updater's tools, including when restoring an older server.
func (s *state) databaseIdentity(volume string) (string, error) {
	image := s.running.Image
	if image == "" {
		image = s.Active.Image
	}
	if _, err := docker("volume", "inspect", volume); err != nil {
		return "", err
	}
	// Run as the server user so key ownership and permissions are checked too.
	id, err := docker("run", "--rm", "--pull", "never", "--network", "none", "--read-only",
		"--mount", "source="+volume+",target=/data,readonly,volume-nocopy", "--entrypoint", "/app/p2pstream", image, "server-check-data", "--diagnose", "--with-tls")
	if err != nil {
		return "", err
	}
	if id == "invalid" {
		return "", fmt.Errorf("%w in %s", errInvalidData, volume)
	}
	if id == "invalid-tls" {
		return "", fmt.Errorf("%w in %s", errInvalidTLS, volume)
	}
	db, trust, _ := strings.Cut(id, ":")
	for _, part := range []string{db, trust} {
		digest, decodeErr := hex.DecodeString(part)
		if decodeErr != nil || len(digest) != 32 {
			return "", errors.New("unexpected server data checker response")
		}
	}
	return id, nil
}

func invalidSource(err error) bool {
	return errors.Is(err, errInvalidData) || errors.Is(err, errInvalidTLS)
}

func (s *state) verifyBackup(d deployment) (string, error) {
	actual, err := s.databaseIdentity(d.Volume)
	if err != nil {
		return "", err
	}
	expected := d.DatabaseIdentity
	if expected == "" {
		// Older journals have no fingerprint. Require corroboration by the
		// active database before accepting an unverified legacy volume.
		active, err := s.databaseIdentity(s.Active.Volume)
		if err != nil {
			return "", errors.New("cannot establish the identity of this legacy recovery point")
		}
		expected, _, _ = strings.Cut(active, ":")
	}
	// Older recovery points stored just the SQLite digest. Still check their
	// key pairs and carry the observed trust through candidate verification.
	db, _, _ := strings.Cut(actual, ":")
	if expected != actual && expected != db {
		return "", errors.New("database or management TLS identity does not match the saved recovery point")
	}
	return actual, nil
}
