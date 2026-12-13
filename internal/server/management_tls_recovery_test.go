package server

import (
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"

	"p2pstream/internal/db"
)

func TestManagementTLSIdentity(t *testing.T) {
	cfg := managementTLSTestConfig(t)
	dir := filepath.Join(cfg.CertsDir, managementCertDirName)
	identity := func() string {
		t.Helper()
		id, err := ManagementTLSIdentity(cfg.ConfigDir)
		if err != nil || len(id) != 64 {
			t.Fatal("management trust unavailable", err)
		}
		return id
	}
	if _, err := ManagementTLSIdentity(cfg.ConfigDir); err == nil {
		t.Fatal("accepted missing CA")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("verification generated credentials")
	}
	if _, _, err := NewManagementTLSConfig(cfg); err != nil {
		t.Fatal(err)
	}
	first := identity()
	for _, name := range []string{managementCAKeyFileName, managementKeyFileName, managementCACertFileName, managementCertFileName} {
		path := filepath.Join(dir, name)
		if err := os.Rename(path, path+".lost"); err != nil {
			t.Fatal(err)
		}
		if _, err := ManagementTLSIdentity(cfg.ConfigDir); err == nil {
			t.Fatal("accepted missing", name)
		}
		if err := os.Rename(path+".lost", path); err != nil {
			t.Fatal(err)
		}
	}
	// A renewed leaf should still match, a different CA must not.
	cfg.ManagementPublicURL = "https://new.example.org"
	if _, _, err := NewManagementTLSConfig(cfg); err != nil || identity() != first {
		t.Fatal("leaf renewal changed trust", err)
	}
	if err := os.Rename(dir, dir+".old"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NewManagementTLSConfig(cfg); err != nil || identity() == first {
		t.Fatal("replacement CA not detected", err)
	}
	if err := os.Rename(filepath.Join(dir+".old", managementCAKeyFileName), filepath.Join(dir, managementCAKeyFileName)); err != nil {
		t.Fatal(err)
	}
	if _, err := ManagementTLSIdentity(cfg.ConfigDir); err == nil {
		t.Fatal("accepted mismatched CA key")
	}
}

func TestManagementTLSIdentityFollowsRotation(t *testing.T) {
	cfg := managementTLSTestConfig(t)
	database, err := db.Open(filepath.Join(t.TempDir(), "rotation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	config, enabled, err := NewManagementTLSConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := NewManagementTLSRuntime(cfg, database, config, enabled)
	if err != nil {
		t.Fatal(err)
	}
	original, err := ManagementTLSIdentity(cfg.ConfigDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := runtime.generateAndStage(); err != nil {
		t.Fatal(err)
	}
	if staged, err := ManagementTLSIdentity(cfg.ConfigDir); err != nil || staged != original {
		t.Fatal("staging changed active trust", err)
	}
	broken := runtime.state
	broken.ActiveCAPEM = broken.StagedTargetCAPEM
	payload, err := json.Marshal(broken)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runtime.stateFile, payload, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ManagementTLSIdentity(cfg.ConfigDir); err == nil {
		t.Fatal("accepted a persisted CA that does not verify the original certificate")
	}
	if err := runtime.activate(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if active, err := ManagementTLSIdentity(cfg.ConfigDir); err != nil || active == original {
		t.Fatal("rotation not detected", err)
	}
	if err := runtime.beginRetirement(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := runtime.finalizeRetirement(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	// Reissue the original root with the same signing key and past dates.
	dir := filepath.Join(cfg.CertsDir, managementCertDirName)
	caPath := filepath.Join(dir, managementCACertFileName)
	_, _, ca, key, err := loadOrCreateManagementCA(caPath, filepath.Join(dir, managementCAKeyFileName))
	if err != nil {
		t.Fatal(err)
	}
	ca.NotBefore = time.Now().Add(-48 * time.Hour)
	ca.NotAfter = time.Now().Add(-24 * time.Hour)
	expired, err := x509.CreateCertificate(rand.Reader, ca, ca, ca.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: expired}), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := ManagementTLSIdentity(cfg.ConfigDir); err != nil {
		t.Fatal("retired CA expiry blocked valid active trust", err)
	}
	if err := os.Rename(runtime.stateFile, runtime.stateFile+".bak"); err != nil {
		t.Fatal(err)
	}
	if _, err := ManagementTLSIdentity(cfg.ConfigDir); err == nil {
		t.Fatal("accepted expired active CA")
	}
	if err := os.Rename(runtime.stateFile+".bak", runtime.stateFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(runtime.state.ActiveKeyFile); err != nil {
		t.Fatal(err)
	}
	if _, err := ManagementTLSIdentity(cfg.ConfigDir); err == nil {
		t.Fatal("accepted missing rotated key")
	}
}

func TestManagementTLSIdentityChecksOnlyActiveLeafDates(t *testing.T) {
	cfg := managementTLSTestConfig(t)
	if _, _, err := NewManagementTLSConfig(cfg); err != nil {
		t.Fatal(err)
	}
	want, err := ManagementTLSIdentity(cfg.ConfigDir)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(cfg.CertsDir, managementCertDirName)
	_, _, ca, key, err := loadOrCreateManagementCA(filepath.Join(dir, managementCACertFileName), filepath.Join(dir, managementCAKeyFileName))
	if err != nil {
		t.Fatal(err)
	}
	certFile := filepath.Join(dir, managementCertFileName)
	raw, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(raw)
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	leaf.NotBefore = time.Now().Add(-48 * time.Hour)
	leaf.NotAfter = time.Now().Add(-24 * time.Hour)
	expired, err := x509.CreateCertificate(rand.Reader, leaf, ca, leaf.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: expired}), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = ManagementTLSIdentity(cfg.ConfigDir); err == nil {
		t.Fatal("accepted expired active leaf")
	}
	rot := filepath.Join(dir, "rotation")
	if err = os.MkdirAll(rot, 0700); err != nil {
		t.Fatal(err)
	}
	state := managementTLSRotationDiskState{Phase: "idle", ActiveGeneration: 2, ActiveCAPEM: cfg.ManagementCAPEM,
		ActiveCertFile: filepath.Join(rot, "cert.pem"), ActiveKeyFile: filepath.Join(rot, "key.pem")}
	cert, priv, err := generateManagementServerCertificatePEM(ca, key, []string{"localhost"})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string][]byte{state.ActiveCertFile: cert, state.ActiveKeyFile: priv, filepath.Join(rot, managementTLSRotationStateFile): payload} {
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := ManagementTLSIdentity(cfg.ConfigDir); err != nil || got != want {
		t.Fatal("same-CA rotation changed trust or rejected expired inactive leaf", err)
	}
}
