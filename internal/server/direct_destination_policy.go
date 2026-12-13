package server

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"

	p2pstreamv1 "p2pstream/gen/proto/p2pstream/v1"
)

// Go may return the first dial error even if other candidates failed for
// different reasons. This error describes only the address in net.OpError.
var errDestinationPolicyDenied = errors.New("destination policy blocked this address")

const (
	destinationPolicyErrorKind = "destination_policy_denied"
	maxDestinationNetworks     = 256
)

// The empty database value and zero configuration retain the original transport.
type directDestinationPolicy struct {
	key        string
	publicOnly bool
	networks   []netip.Prefix
}

func validateDestinationPolicy(input *p2pstreamv1.DirectDestinationPolicy, direct bool, existing string) (string, error) {
	if input == nil {
		// Older clients cannot send this field. Retain protection on existing destinations.
		if direct {
			return existing, nil
		}
		return "", nil
	}
	policy, err := compileDestinationPolicy(input, direct)
	if err != nil {
		return "", connect.NewError(connect.CodeInvalidArgument, err)
	}
	return policy.key, nil
}

func destinationPolicyToProto(raw string) *p2pstreamv1.DirectDestinationPolicy {
	if raw == "" {
		return nil
	}
	var policy p2pstreamv1.DirectDestinationPolicy
	if err := protojson.Unmarshal([]byte(raw), &policy); err != nil {
		return nil
	}
	return &policy
}

func loadDestinationPolicy(raw string, direct bool) (directDestinationPolicy, error) {
	if raw == "" {
		return directDestinationPolicy{}, nil
	}
	input := destinationPolicyToProto(raw)
	if input == nil {
		return directDestinationPolicy{}, errors.New("invalid stored destination policy")
	}
	return compileDestinationPolicy(input, direct)
}

func compileDestinationPolicy(input *p2pstreamv1.DirectDestinationPolicy, direct bool) (directDestinationPolicy, error) {
	var policy directDestinationPolicy
	if !direct {
		return policy, errors.New("destination policy requires a direct proxy target or forward-auth provider")
	}
	switch input.Mode {
	case p2pstreamv1.DirectDestinationPolicy_MODE_UNRESTRICTED, p2pstreamv1.DirectDestinationPolicy_MODE_PUBLIC_ONLY:
		if len(input.AllowedNetworks) != 0 {
			return policy, errors.New("allowed networks require allowlist mode")
		}
		if input.Mode == p2pstreamv1.DirectDestinationPolicy_MODE_UNRESTRICTED {
			return policy, nil
		}
		policy.publicOnly = true
	case p2pstreamv1.DirectDestinationPolicy_MODE_ALLOWLIST:
		if len(input.AllowedNetworks) == 0 {
			return policy, errors.New("destination allowlist requires at least one IP address or CIDR")
		}
		if len(input.AllowedNetworks) > maxDestinationNetworks {
			return policy, fmt.Errorf("destination allowlist accepts at most %d entries", maxDestinationNetworks)
		}
		for i, value := range input.AllowedNetworks {
			prefix, err := parseProviderAddressOrPrefix(strings.TrimSpace(value))
			if err != nil || (prefix.Addr().Is4In6() && prefix.Bits() < 96) {
				return policy, fmt.Errorf("destination allowlist entry %d must be an IP address or CIDR", i+1)
			}
			if prefix.Addr().Is4In6() {
				prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
			}
			policy.networks = append(policy.networks, prefix)
		}
		policy.networks = deduplicatePrefixes(policy.networks)
	default:
		return policy, errors.New("invalid destination policy mode")
	}
	// Persist the same masked, sorted prefixes we enforce. Equivalent lists
	// share a transport identity without rewriting the caller's message.
	canonical := &p2pstreamv1.DirectDestinationPolicy{Mode: input.Mode}
	for _, prefix := range policy.networks {
		canonical.AllowedNetworks = append(canonical.AllowedNetworks, prefix.String())
	}
	payload, err := protojson.Marshal(canonical)
	if err != nil {
		return directDestinationPolicy{}, err
	}
	policy.key = string(payload)
	return policy, nil
}

var (
	globalIPv6        = netip.MustParsePrefix("2000::/3")
	documentationIPv6 = []netip.Prefix{netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("3fff::/20")}
)

func (p directDestinationPolicy) permits(addr netip.Addr) bool {
	if !p.publicOnly && len(p.networks) == 0 {
		return true
	}
	// An IP prefix cannot authorize a particular interface. Check before
	// unmapping, which can discard the zone of an IPv4-mapped address.
	if addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	if p.publicOnly {
		// In addition to the shared special-use filter, exclude unallocated
		// IPv6 space and the IPv6 documentation ranges.
		if addr.Is6() && (!globalIPv6.Contains(addr) || prefixesContain(documentationIPv6, addr)) {
			return false
		}
		return isPublicGeoIPAddress(addr)
	}
	return prefixesContain(p.networks, addr)
}

func (p directDestinationPolicy) dialer() *net.Dialer {
	// Control runs for each numeric candidate immediately before connect. The
	// dialer keeps DNS rotation, address-family racing and fallback, while HTTP
	// and TLS still see the configured hostname.
	return &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			endpoint, err := netip.ParseAddrPort(address)
			if err != nil || !p.permits(endpoint.Addr()) {
				return errDestinationPolicyDenied
			}
			return nil
		},
	}
}

func (p directDestinationPolicy) apply(transport *http.Transport) {
	if !p.publicOnly && len(p.networks) == 0 {
		return
	}
	// A proxy could resolve the hostname independently, bypassing our check.
	transport.Proxy = nil
	transport.DialTLS, transport.DialTLSContext = nil, nil
	transport.DialContext = p.dialer().DialContext
}
