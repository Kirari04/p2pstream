# Database Reference

p2pstream stores server state in SQLite. Set `DATABASE_URL` to override the default SQLite data source.

## Exact Fields And Defaults

When `DATABASE_URL` is unset, the database path is:

```text
${CONFIG_DIR}/p2pstream.db
```

Docker sets:

```text
CONFIG_DIR=/data
```

So the default Compose database path is:

```text
/data/p2pstream.db
```

The default SQLite connection uses WAL journal mode, synchronous normal, a `10000` ms busy timeout, immediate transactions, foreign keys, and private cache.

## Credential encryption

On first open, p2pstream generates a private 32-byte key alongside the database and encrypts existing environment tokens, upstream credentials and request header values, DNS tokens, CAPTCHA secrets, the WAF signing secret, and the MaxMind license key. The key path is the SQLite filename with `.key` appended. Keep its mode at `0600`. Use a private `0700` directory for a custom database path.

Store the matching key securely with a separate backup. A database copy alone cannot recover those secrets. A full volume archive includes the key and must be protected as carefully as plaintext credentials. Use the pre-upgrade backup if rolling back to a version without encryption.

## Validation Rules

- Stop writers before copying the database and any `-wal` and `-shm` files present. Keep the matching `.key` file in a secure backup.
- Do not edit the database by hand while the server is running.
- p2pstream prepares `CONFIG_DIR` and its certificate directory with `0700` permissions even when `DATABASE_URL` is set.

## Runtime Effects

Conceptual table groups:

| Area | Tables |
| --- | --- |
| Auth | `users`, `sessions`, `management_access_tokens` |
| Agents | `agents`, `connections`, `agent_stats` |
| Agent updates | `agent_update_campaigns`, `agent_update_assignments`, `agent_update_events`, `agent_update_management_authority`, `agent_updater_enrollment_tokens`, `agent_updater_identities` |
| Management TLS | `management_agent_trust_reports` |
| Environments | `environments` |
| Public proxy | `public_listeners`, `public_sites`, `public_site_hosts`, `public_site_listener_bindings`, `public_routes`, `public_route_targets`, `public_agent_labels`, `public_response_templates` |
| Target headers | `public_route_target_upstream_headers`, `public_route_target_response_headers` |
| TLS | `public_tls_certificates`, `public_tls_dns_credentials` |
| Controls | `public_access_providers`, `public_access_policies`, `public_access_users`, `public_access_sessions`, `public_retry_rules`, `public_rate_limit_rules`, `public_waf_captcha_providers`, `public_waf_rules`, `public_waf_settings`, `public_geo_ip_settings`, `public_trusted_proxy_sources`, `public_traffic_shaper_rules`, `public_cache_settings`, `public_cache_rules`, `public_cache_entries` |
| Observability | `proxy_request_events`, `proxy_request_rollup_minutes`, `proxy_request_status_rollup_minutes`, `proxy_request_tuple_rollup_minutes`, `proxy_retry_rollup_minutes`, `agent_stat_rollup_minutes` |

Existing databases must have valid Goose migration history. Fresh databases are
initialized automatically. Startup requires supported configuration and completed
observability backfills; it does not convert unsupported persisted layouts.
Keep a full backup and its matching image before changing versions; see
[Upgrades](../operations/upgrades).

The database is stored under `CONFIG_DIR` unless `DATABASE_URL` names an explicit
location. A working-directory database is not copied automatically. Stop the
server before moving it together with its SQLite sidecar files and matching encryption key. If you rename the database, rename its key to match.

`public_waf_settings` stores the cookie signing secret used for WAF pass, admission, and queue cookies. GeoIP settings store the redacted-at-API MaxMind download credentials and database refresh state; trusted-proxy rows store explicit provider/custom trust plus the last valid managed CIDR snapshot. `public_retry_rules` stores opt-in method, failure-boundary, replay, route/target filter, and match configuration. `proxy_request_events` includes WAF, cache, retry, route, route target, agent, byte, status, and duration fields. `agent_stats` includes reported agent CPU percentage for dashboard summaries and automatic WAF activation.

## Examples

Examples of files in a default data directory, including the managed update authority key when present. Follow [Backup and restore](../operations/backup-restore) for the full procedure.

```text
p2pstream.db
p2pstream.db.key
p2pstream.db-wal
p2pstream.db-shm
certs/
geoip/
agent-update-management-authority.json
```

Explicit SQLite URL for local recovery commands:

```bash
p2pstream users reset-password admin \
  --database-url 'file:/var/lib/p2pstream/p2pstream.db?mode=rwc'
```

## Related Tasks

- [Backup and restore](../operations/backup-restore)
- [First login](../getting-started/first-login)
- [Configuration reference](./configuration)
