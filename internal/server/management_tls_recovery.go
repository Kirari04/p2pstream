package server

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ManagementTLSIdentity verifies the standard Compose installation without
// creating or renewing files. Pin the trust roots, not the renewable leaf.
func ManagementTLSIdentity(dataDir string) (string, error) {
	dir := filepath.Join(dataDir, "certs", managementCertDirName)
	ca, err := tls.LoadX509KeyPair(filepath.Join(dir, managementCACertFileName), filepath.Join(dir, managementCAKeyFileName))
	if err != nil {
		return "", fmt.Errorf("load management CA and signing key: %w", err)
	}
	root, err := x509.ParseCertificate(ca.Certificate[0])
	if err != nil || !root.IsCA {
		return "", errors.New("invalid management CA")
	}
	certFile := filepath.Join(dir, managementCertFileName)
	keyFile := filepath.Join(dir, managementKeyFileName)
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return "", fmt.Errorf("load management certificate and key: %w", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || leaf.CheckSignatureFrom(root) != nil {
		return "", errors.New("management certificate does not match the CA")
	}
	hash := sha256.New()
	hash.Write(root.Raw)
	// Keep the original root in the recovery fingerprint even after rotation.
	// Only the active chain needs to be within its validity period.
	originalIdentity := func() (string, error) {
		now := time.Now()
		if now.Before(root.NotBefore) || now.After(root.NotAfter) {
			return "", errors.New("invalid or expired management CA")
		}
		return fmt.Sprintf("%x", hash.Sum(nil)), nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "rotation", managementTLSRotationStateFile))
	if os.IsNotExist(err) {
		return originalIdentity()
	}
	if err != nil {
		return "", err
	}
	var state managementTLSRotationDiskState
	if err := json.Unmarshal(raw, &state); err != nil {
		return "", err
	}
	if err := validateManagementTLSRotationState(state); err != nil {
		return "", err
	}
	// A cancelled or rolled-back rotation can point at the original files
	// while still publishing a persisted trust bundle to agents.
	bundle, err := validateManagementCABundle(state.ActiveCAPEM)
	if err != nil {
		return "", err
	}
	original := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root.Raw})
	rotated := state.ActiveCertFile != certFile || state.ActiveKeyFile != keyFile || bundle != string(original)
	if rotated {
		if _, err := tls.LoadX509KeyPair(state.ActiveCertFile, state.ActiveKeyFile); err != nil {
			return "", err
		}
		if err := verifyManagementCertificateFile(state.ActiveCertFile, bundle, ""); err != nil {
			return "", err
		}
		hash.Write([]byte(bundle))
	}
	for _, files := range [][2]string{{state.StagedCertFile, state.StagedKeyFile}, {state.PreviousCertFile, state.PreviousKeyFile}} {
		if files[0] != "" || files[1] != "" {
			if _, err := tls.LoadX509KeyPair(files[0], files[1]); err != nil {
				return "", err
			}
		}
	}
	if !rotated {
		return originalIdentity()
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}
