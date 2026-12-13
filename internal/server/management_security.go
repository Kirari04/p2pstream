package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Only direct loopback setup may omit the out-of-band token. A fresh
// process replaces any unconsumed token from the previous setup window.
func (a *App) prepareSetupToken() error {
	cfg := a.Config
	// Keep the setup credential supplied by existing Compose deployments.
	if cfg.ManagementSetupToken != "" {
		a.setupTokenHash = hashSessionToken(cfg.ManagementSetupToken)
		return nil
	}
	if (cfg.ManagementBindAddress == "" || net.ParseIP(cfg.ManagementBindAddress).IsLoopback()) && cfg.ManagementTrustedProxyCIDRs == "" && cfg.ManagementPublicURL == "" {
		return nil
	}
	count, err := a.DB.CountUsers(context.Background())
	if err != nil || count != 0 {
		return err
	}
	if cfg.ConfigDir == "" {
		return errors.New("network setup requires a configuration directory")
	}
	token, hash, err := newSessionToken()
	if err != nil {
		return err
	}
	dest := filepath.Join(cfg.ConfigDir, "setup-token")
	f, err := os.CreateTemp(cfg.ConfigDir, ".setup-token-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(token + "\n")
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), dest); err != nil {
		return err
	}
	a.setupTokenHash = hash
	a.setupTokenPath = dest
	return nil
}

func (a *App) setupAuthorized(peer string, h http.Header, token string) bool {
	if a.setupTokenHash != "" {
		if token == "" {
			token = h.Get("X-P2PStream-Setup-Token")
		}
		return subtle.ConstantTimeCompare([]byte(hashSessionToken(strings.TrimSpace(token))), []byte(a.setupTokenHash)) == 1
	}
	host, _, err := net.SplitHostPort(peer)
	return err == nil && net.ParseIP(host).IsLoopback() && h.Get("Forwarded") == "" && h.Get("X-Forwarded-For") == "" && h.Get("X-Real-IP") == ""
}

func (a *App) managementSecurityHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		if r.TLS != nil || a.secureCookies() {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		if r.Method == http.MethodPost || sessionTokenFromHeader(r.Header) != "" {
			site := r.Header.Get("Sec-Fetch-Site")
			if len(r.Header.Values("Sec-Fetch-Site")) > 1 || (site != "" && site != "same-origin" && site != "none") {
				http.Error(w, "cross-origin request denied", http.StatusForbidden)
				return
			}
			if origins := r.Header.Values("Origin"); len(origins) > 0 {
				u, err := url.Parse(origins[0])
				if len(origins) != 1 || err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || !strings.EqualFold(u.Host, r.Host) || (u.Scheme != "https" && (u.Scheme != "http" || r.TLS != nil || a.secureCookies())) {
					http.Error(w, "invalid origin", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
