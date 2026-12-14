# p2pstream Docs Audit

## December 14, 2026 review

The reference revision for this review is `dev` at `e1e9f3824b31ab6535b7f82e445d4c991d02f6aa`. This pass covers installation, setup-token handling, recovery, sites and destination policies, request retention, agent updates, and contributor workflows. Use the current guides for procedures. The earlier reviews below describe previous releases.

## May 16, 2026 baseline

Management UI follow-up: 2026-07-12

Source of truth: current repo code, tests, proto, Compose, scripts, and management UI. Generated VitePress output, cache, and `node_modules` are not source truth.

## Management UI Redesign Follow-Up

The follow-up reviewed all 47 tracked user-facing Markdown pages against the redesigned management navigation, current Vue views and editors, and the regenerated screenshot set. It covered the Observe/Configure/System sidebar groups, Monitor Traffic and Diagnostics, Proxy Routes and Listeners, Agents Fleet and Activity, each Traffic Policy tab, Templates, TLS, Environments, and API Tokens.

The pass updates task paths, button and field labels, table and drawer descriptions, screenshot alternative text and captions, and troubleshooting links. Runtime and API behavior remains documented even when a control is not currently visible in the management UI.

One UI/runtime discrepancy remains visible and is called out accurately in the user-facing docs:

- The route drawer preserves but does not render controls for upstream headers, upstream basic authentication, target health checks, agent-specific load balancing, or static response headers and template bodies. Those capabilities remain available through the management API.

The follow-up also makes the complete certificate fingerprint visible in the trust confirmation and locks response-template kind after creation, matching the server-side trust and immutability rules.

Follow-up validation:

- VitePress built all 46 published content pages and generated `llms.txt`, `llms-full.txt`, and the sitemap.
- All 113 static relative image references resolve, and the 36-entry screenshot catalog contains 36 unique existing assets.
- The two corrected UI screenshots were regenerated with the bounded Playwright documentation workflow.
- All 166 management UI unit tests, Vue type checking, and the production UI build passed.
- `git diff --check` and the stale management-copy sweep passed.

## Baseline

| Check | Result |
| --- | --- |
| Source Markdown inventory | 42 source Markdown files under `docs/` excluding `.vitepress` and `node_modules`. |
| Docs engine | VitePress configured in `docs/.vitepress/config.mts`. |
| Theme | Custom VitePress theme in `docs/.vitepress/theme/custom.css` and `index.ts`. |
| Baseline build | `bun run docs:build` passed before implementation. |

## Page Notes

| Page | Source files checked | Claims verified | Claims changed | Claims removed | Missing user questions | Follow-up screenshots |
| --- | --- | --- | --- | --- | --- | --- |
| `docs/index.md` | `compose.yaml`, `README.md`, `web/management/src/App.vue`, docs assets | Selfhoster audience, management tabs, persisted `/data`, task path | Reworked as outcome-first launch page | Generic capability-heavy home | None | Verify home layout desktop/mobile |
| `docs/getting-started/quickstart.md` | `.env.example`, `compose.yaml`, `internal/server/public_config.go`, `public_listener_test.go`, `internal/config/config.go` | Seeded listeners/backends/routes/TLS, Compose ports, auto management TLS | Added prerequisites, verification, troubleshooting | Repeated prose folded into task flow | None | None |
| `docs/getting-started/docker-compose.md` | `compose.yaml`, `.env.example`, `Dockerfile`, `internal/config/config.go` | Environment defaults, `/data` volume, host-vs-container ports | Clarified host port overrides and API-only UI | Duplicate quickstart detail | None | None |
| `docs/getting-started/first-login.md` | `internal/server/auth.go`, `internal/authutil/authutil.go`, `management_auth_test.go`, `web/management/src/App.vue` | 5 minute setup window, username/password/session/cookie rules, UI tab names | Added precise recovery and cookie behavior | Overbroad cookie-secure wording | None | Existing management screenshot should be refreshed when UI changes |
| `docs/getting-started/binary.md` | `cmd/server.go`, `cmd/agent.go`, `Dockerfile`, release naming in `scripts/install-agent.sh` | Binary commands, config loading, agent flags | Framed binary install as advanced path | None | None | None |
| `docs/guides/publish-a-service.md` | `proto/p2pstream/v1/management.proto`, `internal/server/public_config.go`, `internal/server/public_routing.go`, `web/management/src/views/ProxyConfig.vue`, `web/management/src/views/TlsConfig.vue` | Backend/listener/route/TLS fields and UI tab names | Added prerequisites, verification, failure mapping | Duplicate screenshots reduced | None | Existing proxy/TLS screenshot should be refreshed when UI changes |
| `docs/guides/expose-a-home-lab-app.md` | `cmd/agent.go`, `scripts/install-agent.sh`, `internal/server/agent_hub.go`, `internal/server/public_routing.go`, `web/management/src/views/AgentHealth.vue` | Generated agent ID/token, installer outputs, agent-pool target resolution | Clarified management URL and CA trust | None | None | Existing agent screenshot should be refreshed when UI changes |
| `docs/guides/agent-pool.md` | `internal/server/load_balancer.go`, `internal/server/public_backend_health.go`, `internal/server/public_config.go`, `load_balancer_test.go`, `public_backend_health_test.go` | Load-balancing policies, weights, health checks, timeouts | Added runtime effects and troubleshooting | None | None | None |
| `docs/guides/redirects-and-static-responses.md` | `internal/server/public_routing.go`, `route_redirect_test.go`, `internal/server/public_config.go` | Redirect modes/statuses, static backend behavior, route priority | Added validation and verification | None | None | None |
| `docs/guides/acme-http-tls-alpn.md` | `internal/server/public_acme.go`, `internal/server/public_tls.go`, `internal/server/public_config.go`, `public_acme_test.go` | Public DNS requirements, challenge port requirements, wildcard exclusion | Added explicit prerequisites and troubleshooting | None | None | None |
| `docs/guides/acme-cloudflare-dns.md` | `internal/server/cloudflare_dns.go`, `internal/server/public_acme.go`, `internal/server/public_config.go`, `web/management/src/views/TlsConfig.vue` | Cloudflare credential fields, DNS-01 wildcard use, routing still required | Added validation and apex-host note | None | None | None |
| `docs/guides/rate-limit-a-route.md` | `internal/server/rate_limiter.go`, `proto/p2pstream/v1/management.proto`, `web/management/src/components/editors/PublicRateLimitRuleEditorModal.vue` | Algorithms, defaults, key parts, response behavior | Added keying/troubleshooting structure | None | None | None |
| `docs/guides/shape-bandwidth.md` | `internal/server/public_traffic_shaper.go`, `traffic_shaper_test.go`, `web/management/src/components/editors/PublicTrafficShaperRuleEditorModal.vue` | Byte-rate fields, budget scopes, exempt bytes | Added verification and common symptoms | None | None | None |
| `docs/guides/trace-live-traffic.md` | `internal/server/traffic_tracer.go`, `internal/server/traffic_trace_request.go`, `web/management/src/views/Traffic.vue`, `TrafficFlowDiagram.vue` | Trace levels, cache gateway behavior, request stages | Added prerequisites and operational warning | None | None | Existing traffic-flow screenshot should be refreshed when UI changes |
| `docs/concepts/architecture.md` | `cmd/server.go`, `internal/server/server.go`, `internal/server/public_routing.go`, `internal/server/public_cache.go`, `internal/server/public_waf.go` | Server surfaces, policy order, direct/agent flows | Reframed into concept structure | None | None | Architecture SVG should be updated if runtime surfaces change |
| `docs/concepts/listeners.md` | `internal/server/public_config.go`, `public_listener_test.go`, `proto/p2pstream/v1/management.proto` | HTTP/HTTPS protocols, bind/port defaults, enabled/running distinction | Added mistakes and related links | None | None | None |
| `docs/concepts/routing.md` | `internal/server/public_routing.go`, `internal/server/public_config.go`, `route_backend_routing_test.go`, `route_redirect_test.go` | Match fields, priority, backend pools, fallback, redirect modes | Added route-vs-default backend clarification | None | None | None |
| `docs/concepts/backends.md` | `internal/server/public_config.go`, `internal/server/public_backend_health.go`, `upstream_backend_test.go`, `public_backend_health_test.go` | Backend types, forward modes, health, timeout, cache eligibility | Added no-replay and agent timeout caveat | None | None | None |
| `docs/concepts/agents.md` | `cmd/agent.go`, `scripts/install-agent.sh`, `scripts/uninstall-agent.sh`, `internal/server/agent_registry.go`, `web/management/src/views/AgentHealth.vue` | Agent identity, trust, installer outputs, uninstall boundary | Added mistakes and trust table | None | None | Existing agent screenshot should be refreshed when UI changes |
| `docs/concepts/tls.md` | `internal/config/config.go`, `internal/server/management_tls.go`, `internal/server/public_tls.go`, `internal/server/public_acme.go` | Management TLS modes, public TLS sources, ACME requirements | Added restore/CA warning | None | None | None |
| `docs/concepts/limits-and-shaping.md` | `internal/server/public_waf.go`, `rate_limiter.go`, `public_traffic_shaper.go`, `public_cache.go` | Policy order, match/key behavior, cache after backend selection | Condensed into layer overview | None | None | None |
| `docs/concepts/waf.md` | `internal/server/public_waf*.go`, `public_waf_test.go`, `internal/sysmetrics/cpu_linux.go` | WAF order, actions, captcha providers, waiting room, automatic activation | Added body replay and DDoS boundary warnings | None | None | None |
| `docs/concepts/cache.md` | `internal/server/public_cache.go`, `public_cache_test.go`, `proto/p2pstream/v1/management.proto` | Safe bypasses, TTL, storage, cookie behavior, backend scope | Reframed as concept page | None | None | None |
| `docs/concepts/observability.md` | `internal/server/dashboard.go`, `internal/server/traffic_tracer.go`, `sql/query.sql`, `observability_test.go` | Windows, retention env, event fields, agent stats, trace levels | Added common mistakes | None | None | Overview/Traffic screenshots should be refreshed when UI changes |
| `docs/operations/security-hardening.md` | `internal/config/config.go`, `internal/server/auth.go`, `internal/server/management_tls.go`, `internal/server/public_waf.go`, `scripts/install-agent.sh` | Management exposure, cookie security, data sensitivity, WAF limits | Reworked as hardening checklist | None | None | None |
| `docs/operations/backup-restore.md` | `internal/config/config.go`, `internal/db/connection.go`, `sql/schema.sql`, `README.md` | SQLite WAL files, cert directory, management CA restore risk | Added restore verification and cache priority | None | None | None |
| `docs/operations/upgrades.md` | `compose.yaml`, `Dockerfile`, `README.md`, `upstream_backend_test.go` | Compose upgrade, pinned tags, binary restart, agent timeout compatibility | Added rollback and agent upgrade note | None | None | None |
| `docs/operations/systemd.md` | `cmd/server.go`, `cmd/agent.go`, `scripts/install-agent.sh`, `scripts/uninstall-agent.sh` | Server unit shape, generated agent service, uninstall flags/safety | Added verification/troubleshooting | None | None | None |
| `docs/operations/troubleshooting.md` | `management_auth_test.go`, `internal/server/public_routing.go`, `public_acme_test.go`, `public_cache.go`, `public_waf.go`, `traffic_tracer.go` | Common failure modes and exact fixes | Reorganized by symptom with verification | None | None | None |
| `docs/reference/configuration.md` | `internal/config/config.go`, `cmd/agent.go`, `scripts/install-agent.sh`, `Dockerfile` | Env var names/defaults/validation, truthy booleans | Fixed Secure cookie condition to include management TLS | None | None | None |
| `docs/reference/cli.md` | `cmd/root.go`, `cmd/server.go`, `cmd/users.go`, `cmd/agent.go`, `cmd/users_test.go` | Commands, flags, env mappings, password reset effects | Added validation and runtime effects | None | None | None |
| `docs/reference/docker.md` | `Dockerfile`, `compose.yaml`, `README.md` | Image path, runtime env, ports, non-root runtime, capabilities | Added exact runtime table | None | None | None |
| `docs/reference/ports.md` | `compose.yaml`, `.env.example`, `internal/server/public_config.go`, `internal/config/config.go` | Default ports, Compose mapping, listener port range | Added host-port example | None | None | None |
| `docs/reference/database.md` | `sql/schema.sql`, `internal/db/connection.go`, `internal/config/config.go`, `cmd/users.go` | Default path, SQLite settings, conceptual tables | Added cache tables and recovery example | None | None | None |
| `docs/reference/management-tls.md` | `internal/config/config.go`, `internal/server/management_tls.go`, `management_mtls_test.go` | Modes, file paths, validation, auto names, mTLS vars | Added examples | None | None | None |
| `docs/reference/public-tls-acme.md` | `internal/server/public_tls.go`, `internal/server/public_acme.go`, `internal/server/cloudflare_dns.go`, `public_acme_test.go` | Certificate sources/statuses, ACME validation, renewal timing | Added managed path and examples | None | None | None |
| `docs/reference/routing-rules.md` | `internal/server/public_config.go`, `internal/server/public_routing.go`, `route_backend_pool_test.go`, `route_redirect_test.go` | Required match, priority, redirect validation, fallback behavior | Added exact field/default table | None | None | None |
| `docs/reference/rate-limits.md` | `internal/server/rate_limiter.go`, `proto/p2pstream/v1/management.proto` | Defaults, algorithms, limits, protected headers | Added validation details | None | None | None |
| `docs/reference/traffic-shaping.md` | `internal/server/public_traffic_shaper.go`, `traffic_shaper_test.go`, `proto/p2pstream/v1/management.proto` | Defaults, scopes, non-negative rates, reset behavior | Added exact defaults and example | None | None | None |
| `docs/reference/waf.md` | `internal/server/public_waf*.go`, `public_waf_test.go`, `proto/p2pstream/v1/management.proto` | Reserved paths, defaults, provider behavior, waiting room, auto triggers | Added examples and runtime effects | None | None | None |
| `docs/reference/cache.md` | `internal/server/public_cache.go`, `public_cache_test.go`, `proto/p2pstream/v1/management.proto` | Rule fields/defaults, storage budgets, bypass/store safety, statuses | Added exact field table and examples | None | None | None |
| `docs/reference/screenshots.md` | `docs/assets/*`, `web/management/src/App.vue`, `web/management/src/views/*` | Asset names and UI tab coverage | Added source/update note | None | None | Refresh all screenshots after material UI layout changes |
