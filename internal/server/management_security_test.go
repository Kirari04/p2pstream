package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	v1 "p2pstream/gen/proto/p2pstream/v1"
	"p2pstream/internal/config"
)

func TestNetworkSetupRequiresServerToken(t *testing.T) {
	dir := t.TempDir()
	app := NewApp(&config.Config{ConfigDir: dir, ManagementBindAddress: "0.0.0.0"}, newServerTestDB(t))
	name := filepath.Join(dir, "setup-token")
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(name); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("setup token is not private")
	}
	req := connect.NewRequest(&v1.SetupAdminRequest{Username: "admin", Password: "test-admin-password"})
	ctx := context.Background()
	if _, err := app.SetupAdmin(ctx, req); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("missing token: %v", err)
	}
	req.Header().Set("X-P2PStream-Setup-Token", strings.TrimSpace(string(data)))
	req.Msg.Password = strings.Repeat("ü", 37)
	if _, err := app.SetupAdmin(ctx, req); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("oversized password: %v", err)
	}
	req.Msg.Password = "test-admin-password"
	if _, err := app.SetupAdmin(ctx, req); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Error("setup token survived setup")
	}
	if _, err := app.SetupAdmin(ctx, req); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("replayed setup token: %v", err)
	}
}

func TestStableSetupTokenSurvivesUpgrade(t *testing.T) {
	dir := t.TempDir()
	database := newServerTestDB(t)
	cfg := &config.Config{ConfigDir: dir, ManagementBindAddress: "0.0.0.0", ManagementSetupToken: strings.Repeat("a", 48)}
	app := NewApp(cfg, database)
	req := connect.NewRequest(&v1.SetupAdminRequest{Username: "admin", Password: "test-admin-password", SetupToken: cfg.ManagementSetupToken})
	if _, err := app.SetupAdmin(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	cfg.ManagementSetupToken = ""
	restarted := NewApp(cfg, database)
	if restarted.setupTokenHash != "" {
		t.Fatal("setup enabled despite existing administrator")
	}
	if _, err := os.Stat(filepath.Join(dir, "setup-token")); !os.IsNotExist(err) {
		t.Fatal("issued unnecessary setup credential")
	}
}

func TestManagementOriginAndLoginIdentity(t *testing.T) {
	app := NewApp(nil, nil)
	h := app.managementSecurityHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, tc := range []struct {
		origin, site string
		want         int
	}{
		{"https://example.test", "same-origin", 204}, {"http://example.test", "same-origin", 403}, {"https://example.test", "same-site", 403}, {"https://other.test", "cross-site", 403},
	} {
		r := httptest.NewRequest("POST", "https://example.test/rpc", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Sec-Fetch-Site", tc.site)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want || w.Header().Get("Strict-Transport-Security") == "" || w.Header().Get("X-Frame-Options") != "DENY" {
			t.Errorf("origin %v: %d %v", tc, w.Code, w.Header())
		}
	}
	if loginThrottlePeer("[2001:db8:0:1::1]:80") != loginThrottlePeer("2001:db8:0:1::2") || loginThrottlePeer("2001:db8:0:1::1") == loginThrottlePeer("2001:db8:0:2::1") {
		t.Fatal("wrong IPv6 throttle prefix")
	}
}

func TestViewerTokenAndDisable(t *testing.T) {
	app := NewApp(nil, newServerTestDB(t))
	header := createTestAdminSession(t, app)
	ctx := context.Background()
	req := connect.NewRequest(&v1.CreateManagementAccessTokenRequest{Name: "reader", Enabled: true, ReadOnly: true})
	req.Header().Set("Cookie", header.Get("Cookie"))
	created, err := app.CreateManagementAccessToken(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{"Authorization": {"Bearer " + created.Msg.Token}}
	if user, err := app.requireUser(ctx, h); err != nil || user.Role != v1.UserRole_USER_ROLE_VIEWER {
		t.Fatalf("viewer: %v %v", user, err)
	}
	if _, err := app.requireAdmin(ctx, h); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("admin permission: %v", err)
	}
	logout := connect.NewRequest(&v1.LogoutRequest{})
	logout.Header().Set("Authorization", h.Get("Authorization"))
	if _, err := app.Logout(ctx, logout); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("bearer logout: %v", err)
	}
	toggle := connect.NewRequest(&v1.SetManagementAccessTokenEnabledRequest{Id: created.Msg.AccessToken.Id})
	toggle.Header().Set("Cookie", header.Get("Cookie"))
	if _, err := app.SetManagementAccessTokenEnabled(ctx, toggle); err != nil {
		t.Fatal(err)
	}
	if _, err := app.requireUser(ctx, h); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("disabled credential: %v", err)
	}
}

func TestDisablingAgentRevokesTunnel(t *testing.T) {
	database := newAgentRegistryTestDB(t)
	app := NewApp(nil, database)
	header := createTestAdminSession(t, app)
	agent := createAgentRegistryTestAgent(t, database, "agent-disable", "Disable", "test-token")
	conn := agentRegistryTestConn(agent)
	if err := app.AgentHub.connect(conn); err != nil {
		t.Fatal(err)
	}
	req := connect.NewRequest(&v1.UpdateAgentRequest{Id: agent.ID, Name: agent.Name, Enabled: false})
	req.Header().Set("Cookie", header.Get("Cookie"))
	if _, err := app.UpdateAgent(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	assertAgentDoneClosed(t, conn)
	if app.AgentHub.connectedByID(agent.ID) != nil {
		t.Fatal("disabled tunnel still present")
	}
}

func TestRemoteEnvironmentOriginBoundaries(t *testing.T) {
	if _, err := validateEnvironmentManagementURL("https://user:pass@remote.test"); err == nil {
		t.Fatal("accepted userinfo")
	}
	dst := http.Header{}
	copyEnvironmentProxyHeader(dst, http.Header{"Content-Type": {"application/proto"}, "Access-Control-Allow-Origin": {"*"}, "Link": {"untrusted"}, "Strict-Transport-Security": {"max-age=0"}, "Reporting-Endpoints": {"untrusted"}})
	if len(dst) != 1 || dst.Get("Content-Type") != "application/proto" {
		t.Fatalf("remote headers %v", dst)
	}
	app := NewApp(nil, newServerTestDB(t))
	header := createTestAdminSession(t, app)
	ctx := context.Background()
	req := connect.NewRequest(&v1.CreateEnvironmentRequest{Name: "remote", ManagementUrl: "https://first.test", AccessToken: "p2pat_original", Enabled: true})
	req.Header().Set("Cookie", header.Get("Cookie"))
	created, err := app.CreateEnvironment(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	update := connect.NewRequest(&v1.UpdateEnvironmentRequest{Id: created.Msg.Environment.Id, Name: "remote", ManagementUrl: "https://second.test", Enabled: true})
	update.Header().Set("Cookie", header.Get("Cookie"))
	if _, err := app.UpdateEnvironment(ctx, update); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("carried token to new origin: %v", err)
	}
}
