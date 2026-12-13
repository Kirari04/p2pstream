package cmd

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"p2pstream/internal/buildinfo"
	"p2pstream/internal/config"
	"p2pstream/internal/server"
)

func TestServerHealthVerifiesManagementTLS(t *testing.T) {
	const publicURL = "https://management.example.test:8081"
	newSite := func() (*config.Config, *tls.Config) {
		t.Helper()
		cfg := &config.Config{ConfigDir: t.TempDir(), ManagementPublicURL: publicURL}
		site, _, err := server.NewManagementTLSConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		return cfg, site
	}
	cfg, site := newSite()
	otherCfg, other := newSite()
	// A provided rotation leaf may cover only the advertised DNS name.
	dir := filepath.Join(otherCfg.ConfigDir, "certs", "management")
	ca, err := tls.LoadX509KeyPair(filepath.Join(dir, "ca.crt.pem"), filepath.Join(dir, "ca.key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(other.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	leaf.IPAddresses = nil
	leaf.DNSNames = []string{"management.example.test"}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca.Leaf, leaf.PublicKey, ca.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	certFile, keyFile := filepath.Join(dir, "server.crt.pem"), filepath.Join(dir, "server.key.pem")
	if err = os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	other.Certificates[0], err = tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name  string
		site  *tls.Config
		url   string
		valid bool
	}{
		{"trusted", site, publicURL, true},
		{"default loopback", site, "", true},
		{"blank URL", site, " ", true},
		{"invalid URL", site, "invalid", false},
		{"untrusted", other, publicURL, false},
		{"wrong hostname", site, "https://different.example.test", false},
		{"rotated", other, publicURL, true},
		{"rotated without hostname", other, "", false},
		{"retired", site, publicURL, false},
		{"invalid state", site, publicURL, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CONFIG_DIR", cfg.ConfigDir)
			t.Setenv("MANAGEMENT_PUBLIC_URL", tc.url)
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Server-Version", buildinfo.Version)
				w.WriteHeader(http.StatusNoContent)
			}))
			switch tc.name {
			case "rotated", "rotated without hostname", "retired", "invalid state":
				dir := filepath.Join(cfg.ConfigDir, "certs", "management", "rotation")
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				payload, err := json.Marshal(map[string]any{
					"phase": "idle", "active_generation": 2, "trust_managed": false,
					"active_ca_pem": otherCfg.ManagementCAPEM, "active_cert_file": certFile, "active_key_file": keyFile,
				})
				if err != nil {
					t.Fatal(err)
				}
				if tc.name == "invalid state" {
					payload = []byte("{")
				}
				path := filepath.Join(dir, "rotation-state.json")
				if err := os.WriteFile(path, payload, 0600); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Remove(path) })
			}
			srv.TLS = tc.site.Clone()
			srv.StartTLS()
			defer srv.Close()
			res, err := probeManagement(&http.Client{}, srv.URL)
			if res != nil {
				res.Body.Close()
			}
			if (err == nil) != tc.valid {
				t.Fatalf("expected valid=%v, got %v", tc.valid, err)
			}
		})
	}
}
