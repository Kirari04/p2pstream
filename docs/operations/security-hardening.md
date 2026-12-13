# Security Hardening

Restrict management access, protect persistent state, and scope public controls so the deployment is safer to operate.

## Use This When

Use this before exposing management beyond a private network, after adding agents, before publishing production hostnames, and during periodic self-hosting reviews.

## Prerequisites

- p2pstream is running with persistent `CONFIG_DIR`, `/data` in Compose.
- You know whether management must be reachable by remote agents, remote admins, or both.
- You have a backup path for the persistent data directory.

## Steps

1. Harden management access:

   - Keep management HTTPS enabled.
   - Keep `MANAGEMENT_BIND_ADDRESS=0.0.0.0` when agents or admins connect from other hosts.
   - For a native process, set `MANAGEMENT_BIND_ADDRESS=127.0.0.1` when a reverse proxy or SSH tunnel on the same host fronts management. In Compose, keep the container's listener reachable by Docker forwarding; use `P2PSTREAM_MANAGEMENT_PUBLISH_ADDRESS=127.0.0.1` to restrict the published host port. A proxy in a separate container needs a reachable container address, not that container's loopback.
   - Prefer firewall allowlists, VPN, or a private admin network for `8081`.
   - Set `MANAGEMENT_PUBLIC_URL` to the real management URL used by browsers and agents.
   - Restrict management to trusted operators during [first-admin setup](../getting-started/first-login). Protect `MANAGEMENT_SETUP_TOKEN` or the generated `CONFIG_DIR/setup-token` as a credential.
   - If a reverse proxy fronts management, set `MANAGEMENT_TRUSTED_PROXY_CIDRS` only to that proxy's network ranges and choose the header/mode it actually enforces. Leave it empty for direct access; never trust a broad catch-all range.
   - Management TLS or an HTTPS `MANAGEMENT_PUBLIC_URL` automatically marks session cookies Secure. `ENV=production` and `MANAGEMENT_COOKIE_SECURE=true` also enforce this flag.
   - For API-only management, set `MANAGEMENT_UI_DISABLED=true`; the ConnectRPC API and agent Yamux tunnel stay available.

2. Protect `/data`:

   - Back up the full `CONFIG_DIR` and any external SQLite files, including the matching `.key` file. Keep a separate protected copy of the key.
   - Restrict host, volume, and backup access to trusted administrators.
   - Treat database write access as administrative access, because the local CLI can reset management credentials.
   - Protect database backups as secrets. The matching database and key allow recovery of encrypted credentials.

3. Harden agents:

   - Store generated agent tokens as secrets.
   - Rotate tokens if a host or setup snippet leaks.
   - Disable or delete unused agents.
   - Use agent mTLS with `MANAGEMENT_TLS_CLIENT_CA_FILE` when token-only auth is not enough.
   - Keep `AGENT_ALLOW_INSECURE_MANAGEMENT` unset except for isolated development.
   - Set `AGENT_ALLOW_TARGETS` or repeated `--allow-target` flags for every required non-loopback destination. With no policy, the agent permits loopback only; use `AGENT_ALLOW_ANY_TARGET=true` only for intentionally unrestricted agents.

4. Harden public TLS and upstreams:

   - Use ACME or trusted manual certificates for public hostnames.
   - Avoid relying on fallback self-signed public HTTPS certificates.
   - Leave target and forward-auth `tls_skip_verify` off. It disables certificate-chain, hostname, and expiry checks; a network attacker can impersonate an upstream or an authentication provider. A private network alone does not authenticate the endpoint.
   - Back up `/data/certs/management` so agents can continue trusting the same management CA after restore.
   - Before trusting a remote environment's discovered certificate, compare its full SHA-256 fingerprint with the remote server over an independently trusted channel.

5. Scope WAF, rate-limit, shaper, and cache rules by host/path/method so broad policies do not catch unrelated traffic. Manage each policy type from its own tab under **Traffic Policy**.
6. Under **Traffic Policy → WAF → Trusted Proxies**, leave trusted-proxy sources disabled unless that source actually connects to the public listener. When enabling one, firewall the origin to the provider's published ranges for a preset or to the administrator-configured peer CIDRs for a custom proxy, so clients cannot bypass the trusted hop.
7. In the same section, prefer a dedicated single-IP header for custom proxies when the last trusted proxy overwrites it. Use chain parsing only when every trusted hop and its CIDRs are understood.
8. For geo allow-only rules, keep unknown-country handling on **Apply rule** unless an intentional fail-open path is required.

## Destination and hostname trust

Direct proxy targets and forward-auth providers default to **Unrestricted**.
This allows public, private, and loopback addresses and follows DNS changes.
To limit a destination, edit its **Destination policy**.

- **Public IP addresses only** excludes private, loopback, link-local, and other special-use addresses.
- **Allow specific IPs and networks** accepts up to 256 IPv4 or IPv6 addresses or CIDR ranges, one per line. Saving sorts the prefixes and removes duplicates. For example, `10.20.5.7/16` allows the entire `10.20.0.0/16` network. Enter `10.20.5.7` to allow just that host. Single addresses appear as `/32` or `/128`.

Both restrictions apply to each new connection, including direct health checks.
The server bypasses environment proxies and tries permitted DNS answers while
keeping the configured hostname for TLS verification. Existing connections can
be reused within the same policy. Both restrictions block IPv6 addresses with
a zone identifier such as `fe80::1%eth0`. IP prefixes cannot identify the
network interface to authorize.

If every address is blocked, diagnostics report `destination_policy_denied`.
When DNS returns both allowed and blocked addresses and all attempts fail,
the dialer can report the first error. A denial identifies a blocked address.
Check the reachability of allowed addresses as well.

Downgrading to database schema 21 removes saved destination policies.
Reapplying the migration leaves those destinations unrestricted until you
configure the policies again.

Administrators can change these settings. Use network egress controls to
constrain the server itself and keep agent destination allowlists narrow.

The proxy removes incoming forwarding headers and regenerates them from the
request and trusted connection context. `X-Forwarded-Host` still represents a
client-selected hostname. Origins must validate accepted hostnames and trust
forwarding headers only from p2pstream. Configure explicit Site hostnames and
review any remaining standalone catch-all routes during migration; creating one
Site does not remove the other routes on a legacy listener.

An unknown TLS SNI can receive a self-signed fallback certificate. That certificate
does not grant access to a route and is not trusted by ordinary clients. Provision
certificates for the intended names and enforce routing and access policy
independently of certificate selection.

## Verification

Review:

- `/data` is persistent and backed up.
- Management is HTTPS.
- Management exposure is intentional and firewall/VPN rules match that decision.
- `MANAGEMENT_PUBLIC_URL` is correct.
- Unused listeners and agents are disabled or deleted.
- Every agent that needs non-loopback access has an explicit destination allowlist, or a documented reason for `AGENT_ALLOW_ANY_TARGET=true`.
- Tracing is disabled after troubleshooting.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Browser UI returns `404` | `MANAGEMENT_UI_DISABLED=true` intentionally disables only the browser UI. |
| Agents fail after restore | Restore the old management CA or update agent CA material. |
| Everyone hits one rate-limit bucket | A front proxy may hide client IPs; place p2pstream at the edge, use `REMOTE_IP` when possible, or use only trusted application headers. Do not key on client-supplied forwarding headers. |
| WAF does not stop network saturation | WAF is HTTP-layer only; use upstream DDoS/network protection. |
| Client-IP headers are spoofed | p2pstream ignores them unless the network peer matches an explicitly trusted source; do not trust broad or catch-all CIDRs. |
| GeoIP is inaccurate | Country data is approximate. Use it as a traffic policy signal, not identity or proof of physical presence. |

## Next Steps

- [Backup and restore](./backup-restore)
- [Management TLS reference](../reference/management-tls)
- [WAF reference](../reference/waf)
