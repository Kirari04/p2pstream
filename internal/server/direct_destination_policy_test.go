package server

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/dns/dnsmessage"
	"google.golang.org/protobuf/proto"

	v1 "p2pstream/gen/proto/p2pstream/v1"
	"p2pstream/internal/db"
)

func TestDestinationPolicyValidationAndAddresses(t *testing.T) {
	public := &v1.DirectDestinationPolicy{Mode: v1.DirectDestinationPolicy_MODE_PUBLIC_ONLY}
	allowed := &v1.DirectDestinationPolicy{Mode: v1.DirectDestinationPolicy_MODE_ALLOWLIST,
		AllowedNetworks: []string{"10.12.0.0/16", "fd00::1", "::ffff:192.168.0.0/112", "2001:db8:1::/48"}}
	for _, tc := range []struct {
		input   *v1.DirectDestinationPolicy
		yes, no []string
	}{
		{&v1.DirectDestinationPolicy{Mode: v1.DirectDestinationPolicy_MODE_UNRESTRICTED},
			[]string{"127.0.0.1", "::1", "10.0.0.1", "fd00::1", "1.1.1.1"}, nil},
		{public, []string{"1.1.1.1", "2606:4700:4700::1111"}, []string{
			"0.0.0.0", "127.0.0.1", "10.0.0.1", "172.16.0.2", "192.168.0.1", "100.64.0.1",
			"169.254.169.254", "224.0.0.1", "::", "::1", "fc00::1", "fe80::1", "ff02::1",
			"::ffff:127.0.0.1", "::ffff:10.0.0.1", "64:ff9b::a00:1", "2001:db8::1", "3fff::1",
		}},
		{allowed, []string{"10.12.3.4", "::ffff:10.12.0.1", "192.168.1.1", "fd00::1", "2001:db8:1::2"},
			[]string{"10.13.0.1", "fd00::2", "2001:db8:2::1", "1.1.1.1", "127.0.0.1"}},
	} {
		p, err := compileDestinationPolicy(tc.input, true)
		if err != nil {
			t.Fatal(err)
		}
		for want, addresses := range map[bool][]string{true: tc.yes, false: tc.no} {
			for _, address := range addresses {
				if p.permits(netip.MustParseAddr(address)) != want {
					t.Errorf("%s permits(%s) want %v", tc.input.Mode, address, want)
				}
			}
		}
	}
	for _, input := range []*v1.DirectDestinationPolicy{
		{}, {Mode: 99}, {Mode: public.Mode, AllowedNetworks: []string{"10.0.0.1"}},
		{Mode: allowed.Mode}, {Mode: allowed.Mode, AllowedNetworks: []string{"::1", "bad"}},
		{Mode: allowed.Mode, AllowedNetworks: []string{"10.0.0.1/33"}},
		{Mode: allowed.Mode, AllowedNetworks: []string{"fe80::1%eth0"}},
		{Mode: allowed.Mode, AllowedNetworks: []string{"::ffff:10.0.0.1/64"}},
	} {
		if _, err := validateDestinationPolicy(input, true, ""); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("accepted invalid policy %v: %v", input, err)
		}
	}
	if _, err := validateDestinationPolicy(public, false, ""); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("policy accepted on non-direct destination: %v", err)
	}
	for _, raw := range []string{"bad", "{}", `{"mode":"MODE_ALLOWLIST"}`} {
		if _, err := loadDestinationPolicy(raw, true); err == nil {
			t.Errorf("accepted corrupt stored policy %q", raw)
		}
	}
}

func TestDestinationPolicyCanonicalAllowlist(t *testing.T) {
	input := &v1.DirectDestinationPolicy{
		Mode: v1.DirectDestinationPolicy_MODE_ALLOWLIST,
		AllowedNetworks: []string{
			" fd00:0::a/64 ", "::ffff:192.168.9.9/112", "10.1.2.3", "::1",
			"192.168.0.0/16", "10.1.2.3/32",
		},
	}
	original := proto.Clone(input)
	raw, err := validateDestinationPolicy(input, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(input, original) {
		t.Fatalf("validation mutated input: %v", input)
	}
	want := []string{"10.1.2.3/32", "192.168.0.0/16", "::1/128", "fd00::/64"}
	if got := destinationPolicyToProto(raw).GetAllowedNetworks(); !slices.Equal(got, want) {
		t.Fatalf("stored networks = %v, want %v", got, want)
	}
	reloaded, err := loadDestinationPolicy(raw, true)
	if err != nil || reloaded.key != raw {
		t.Fatalf("canonical policy changed on reload: %q, %v", reloaded.key, err)
	}
}

func TestDestinationPolicyAllowlistLimit(t *testing.T) {
	input := &v1.DirectDestinationPolicy{Mode: v1.DirectDestinationPolicy_MODE_ALLOWLIST}
	for i := range 256 {
		input.AllowedNetworks = append(input.AllowedNetworks, netip.AddrFrom4([4]byte{10, 0, 0, byte(i)}).String())
	}
	if _, err := validateDestinationPolicy(input, true, ""); err != nil {
		t.Fatalf("256 addresses rejected: %v", err)
	}
	// Count submitted entries before deduplication.
	input.AllowedNetworks = append(input.AllowedNetworks, input.AllowedNetworks[0])
	if _, err := validateDestinationPolicy(input, true, ""); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("257 entries: %v", err)
	}
}

func TestDestinationPolicyRejectsZonedAddressesOnlyWhenRestricted(t *testing.T) {
	allow, err := compileDestinationPolicy(&v1.DirectDestinationPolicy{
		Mode:            v1.DirectDestinationPolicy_MODE_ALLOWLIST,
		AllowedNetworks: []string{"fe80::/10", "10.0.0.0/8", "2606:4700::/32"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, literal := range []string{"fe80::1%eth0", "::ffff:10.1.2.3%eth0", "2606:4700::1%eth0"} {
		addr := netip.MustParseAddr(literal)
		if !allow.permits(addr.WithZone("")) {
			t.Fatalf("unscoped address should match: %s", literal)
		}
		if allow.permits(addr) || (directDestinationPolicy{publicOnly: true}).permits(addr) {
			t.Fatalf("protected destination accepted %s", literal)
		}
		if !(directDestinationPolicy{}).permits(addr) {
			t.Fatalf("unrestricted destination rejected %s", literal)
		}
	}
}

func TestDestinationPolicyManagementAndConnections(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("X-Auth-Request-User", "operator")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	app := NewApp(nil, newServerTestDB(t))
	defer app.DirectTransports.closeAll()
	defer app.TargetHealth.directTransports.closeAll()
	defer func() { closePublicAccessProviderIdleConnections(app.currentPublicSnapshot()) }()
	ctx := t.Context()
	cookie := createTestAdminSession(t, app).Get("Cookie")
	listener, err := app.DB.CreatePublicListener(ctx, db.CreatePublicListenerParams{Name: "test", Port: 8080, Protocol: publicListenerProtocolHTTP, Enabled: 1})
	if err != nil {
		t.Fatal(err)
	}
	public := &v1.DirectDestinationPolicy{Mode: v1.DirectDestinationPolicy_MODE_PUBLIC_ONLY}
	allow := &v1.DirectDestinationPolicy{Mode: v1.DirectDestinationPolicy_MODE_ALLOWLIST, AllowedNetworks: []string{"127.0.0.1/8", "::1"}}
	canonical := &v1.DirectDestinationPolicy{Mode: allow.Mode, AllowedNetworks: []string{"127.0.0.0/8", "::1/128"}}
	off := &v1.DirectDestinationPolicy{Mode: v1.DirectDestinationPolicy_MODE_UNRESTRICTED}
	routeReq := connect.NewRequest(&v1.CreatePublicRouteRequest{
		ListenerId: listener.ID, PathPrefix: "/", Enabled: true,
		Targets: []*v1.PublicRouteTarget{{Enabled: true, Url: upstream.URL, DestinationPolicy: allow}},
	})
	routeReq.Header().Set("Cookie", cookie)
	created, err := app.CreatePublicRoute(ctx, routeReq)
	if err != nil {
		t.Fatal(err)
	}
	route := created.Msg.Route
	target := route.Targets[0]
	providerReq := connect.NewRequest(&v1.CreatePublicAccessProviderRequest{
		Name: "auth", ProviderType: v1.PublicAccessProviderType_PUBLIC_ACCESS_PROVIDER_TYPE_FORWARD_AUTH,
		Enabled: true, ForwardAuthUrl: upstream.URL, DestinationPolicy: public,
	})
	providerReq.Header().Set("Cookie", cookie)
	result, err := app.CreatePublicAccessProvider(ctx, providerReq)
	if err != nil {
		t.Fatal(err)
	}
	provider := result.Msg.Provider
	if !proto.Equal(target.DestinationPolicy, canonical) || !proto.Equal(provider.DestinationPolicy, public) {
		t.Fatal("create did not return both policies")
	}

	update := func(input, want *v1.DirectDestinationPolicy) {
		t.Helper()
		target.DestinationPolicy = input
		req := connect.NewRequest(&v1.UpdatePublicRouteRequest{
			Id: route.Id, ListenerId: listener.ID, PathPrefix: "/", Enabled: true,
			Targets: []*v1.PublicRouteTarget{target},
		})
		req.Header().Set("Cookie", cookie)
		resp, err := app.UpdatePublicRoute(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		auth := connect.NewRequest(&v1.UpdatePublicAccessProviderRequest{
			Id: provider.Id, Name: provider.Name, Enabled: true, ProviderType: provider.ProviderType,
			ForwardAuthUrl: upstream.URL, DestinationPolicy: input,
		})
		auth.Header().Set("Cookie", cookie)
		updated, err := app.UpdatePublicAccessProvider(ctx, auth)
		if err != nil {
			t.Fatal(err)
		}
		if !proto.Equal(resp.Msg.Route.Targets[0].DestinationPolicy, want) || !proto.Equal(updated.Msg.Provider.DestinationPolicy, want) {
			t.Fatalf("update did not return policy %v", want)
		}
	}
	check := func(blockTarget, blockAuth bool) {
		t.Helper()
		snap := app.currentPublicSnapshot()
		cfg := snap.RouteTargets[target.Id]
		health := publicRouteTargetHealthConfigFromRouteTarget(cfg, nil)
		in := httptest.NewRequest(http.MethodGet, "http://client.test/", nil)
		before := hits.Load()
		wantHits := int32(0)
		rec := httptest.NewRecorder()
		proxyDirectTargetForTest(app, rec, in, cfg)
		wantStatus := http.StatusOK
		if blockTarget {
			wantStatus = http.StatusBadGateway
		} else {
			wantHits += 3
		}
		if rec.Code != wantStatus {
			t.Fatalf("proxy returned %d, want %d", rec.Code, wantStatus)
		}
		for _, attempt := range []publicRouteTargetHealthCheckAttempt{
			app.TargetHealth.runPublicRouteTargetHealthCheck(ctx, health),
			runPublicRouteTargetHealthCheck(ctx, health),
		} {
			denied := errors.Is(attempt.Err, errDestinationPolicyDenied) && attempt.ErrorKind == destinationPolicyErrorKind
			if denied != blockTarget || (!blockTarget && attempt.Err != nil) {
				t.Fatalf("health check: %s %v", attempt.ErrorKind, attempt.Err)
			}
		}
		_, err := checkPublicForwardAuth(ctx, snap.AccessProviders[provider.Id], publicListenerConfig{Protocol: publicListenerProtocolHTTP, Port: 80}, in, snap)
		if blockAuth && !errors.Is(err, errDestinationPolicyDenied) || !blockAuth && err != nil {
			t.Fatalf("forward auth: %v", err)
		}
		if !blockAuth {
			wantHits++
		}
		if got := hits.Load() - before; got != wantHits {
			t.Fatalf("upstream received %d requests, want %d", got, wantHits)
		}
	}
	check(false, true)
	update(allow, canonical)
	check(false, false)
	other := &v1.DirectDestinationPolicy{Mode: allow.Mode, AllowedNetworks: []string{"10.0.0.0/8"}}
	update(other, other)
	check(true, true)
	update(public, public)
	check(true, true)
	update(nil, public) // Old management clients omit the field.
	check(true, true)
	update(off, nil)
	check(false, false)
}

// Use a local DNS server so the real dialer resolves the same name afresh on
// every connection, including mixed answers and an unreachable allowed IP.
func TestDestinationPolicyDNSFailoverAndTLS(t *testing.T) {
	dns, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer dns.Close()
	var answers atomic.Value
	answers.Store([]byte{1})
	go func() {
		var packet [1500]byte
		for {
			n, client, err := dns.ReadFrom(packet[:])
			if err != nil {
				return
			}
			var msg dnsmessage.Message
			if msg.Unpack(packet[:n]) != nil || len(msg.Questions) != 1 {
				continue
			}
			msg.Response = true
			msg.RecursionAvailable = true
			q := msg.Questions[0]
			if q.Type == dnsmessage.TypeA {
				for _, last := range answers.Load().([]byte) {
					msg.Answers = append(msg.Answers, dnsmessage.Resource{
						Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: q.Type},
						Body:   &dnsmessage.AResource{A: [4]byte{127, 0, 0, last}},
					})
				}
			}
			reply, err := msg.Pack()
			if err == nil {
				_, _ = dns.WriteTo(reply, client)
			}
		}
	}()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS.ServerName != "example.com" || !strings.HasPrefix(r.Host, "example.com:") {
			t.Errorf("hostname lost: %q, SNI %q", r.Host, r.TLS.ServerName)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	policy, err := compileDestinationPolicy(&v1.DirectDestinationPolicy{Mode: v1.DirectDestinationPolicy_MODE_ALLOWLIST, AllowedNetworks: []string{"127.0.0.1", "127.0.0.2"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	dialer := policy.dialer()
	dialer.Resolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp4", dns.LocalAddr().String())
	}}
	tr := newDirectPooledHTTPTransport(policy, false, time.Second, 0)
	if tr.Proxy != nil {
		t.Fatal("protected transport delegates resolution to a proxy")
	}
	tr.DialContext = dialer.DialContext
	tr.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.DisableKeepAlives = true
	client := &http.Client{Transport: tr, Timeout: 3 * time.Second}
	get := func(host string) error {
		resp, err := client.Get(strings.Replace(server.URL, "127.0.0.1", host, 1))
		if err == nil {
			resp.Body.Close()
		}
		return err
	}
	if err := get("example.com"); err != nil {
		t.Fatal(err)
	}
	answers.Store([]byte{3})
	if err := get("example.com"); !errors.Is(err, errDestinationPolicyDenied) {
		t.Fatalf("out-of-policy DNS change: %v", err)
	}
	answers.Store([]byte{3, 2, 1})
	if err := get("example.com"); err != nil {
		t.Fatalf("mixed DNS failover: %v", err)
	}
	answers.Store([]byte{1})
	var mismatch x509.HostnameError
	if err := get("wrong.test"); !errors.As(err, &mismatch) {
		t.Fatalf("expected TLS hostname error: %v", err)
	}

	// Fail the allowed candidate locally to check both orders without
	// relying on a particular port being closed or changing the HTTP client.
	unreachable := errors.New("allowed address unreachable")
	for _, tc := range []struct {
		order []byte
		want  error
	}{
		{[]byte{3, 2}, errDestinationPolicyDenied},
		{[]byte{2, 3}, unreachable},
	} {
		answers.Store(tc.order)
		d := policy.dialer()
		d.Resolver = dialer.Resolver
		check := d.Control
		var tried []byte
		d.Control = func(network, address string, conn syscall.RawConn) error {
			tried = append(tried, netip.MustParseAddrPort(address).Addr().As4()[3])
			if err := check(network, address, conn); err != nil {
				return err
			}
			return unreachable
		}
		_, err := d.DialContext(t.Context(), "tcp4", "example.com:443")
		if !slices.Equal(tried, tc.order) || !errors.Is(err, tc.want) {
			t.Fatalf("tried %v, got %v, want %v in order %v", tried, err, tc.want, tc.order)
		}
	}
}
