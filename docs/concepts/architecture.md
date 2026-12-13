# Architecture

<script setup>
import { withBase } from "vitepress";
</script>

p2pstream is one server process with two network surfaces: public listeners for user traffic, and management for operators plus agents.

<div class="architecture-frame">
  <img :src="withBase('/architecture.svg')" alt="p2pstream architecture diagram">
</div>

## What It Is

The server runs the management UI/API, public proxy runtime, SQLite storage, public policy layers, TLS automation, and optional agent forwarding.

| Component | Role |
| --- | --- |
| Management UI/API | Serves the Vue UI, ConnectRPC API, and authenticated agent Yamux tunnel on `MANAGEMENT_PORT`, default `8081`. |
| Public listeners | Bind configured HTTP/HTTPS ports and receive public user traffic. |
| WAF | Applies ordered block, captcha, and waiting-room rules before rate limits and target selection. |
| Access control | Uses a route-assigned local-user or forward-auth provider and optional group policy to protect public resources. |
| Router | Selects a site by listener and hostname, then a route within that site by path prefix and priority. |
| Target executor | Forwards directly, returns static responses, redirects, or sends requests to a label-selected agent. |
| SQLite | Stores users, sessions, agents, public proxy config, TLS metadata, and observability events. |

## When It Matters

Understand the architecture when choosing between direct targets and agent targets, deciding which ports to expose, planning backups, or troubleshooting where a request stopped.

## Runtime Behavior

Public request flow:

1. A client connects to a public listener.
2. p2pstream checks request capacity and globally invalid paths, handles ACME HTTP challenges, validates site authority and HTTPS SNI, then handles reserved WAF endpoints.
3. p2pstream selects the published site by listener and hostname and performs an early route match to enforce path security. Site listener and alias redirects are resolved before normal route execution.
4. WAF rules may block, require captcha, or place the visitor in a waiting room.
5. Matching rate-limit rules charge their budgets until one rejects the request or all allow it.
6. If the early-matched route has an access policy, its provider authenticates the request and its optional group requirements authorize it.
7. A traffic shaper may wrap upload/download body streams.
8. The router selects a target from the matched route, using the site's default route when no path route matches. Requests never fall through from a selected site to another site.
9. After a response capacity check, cache rules can serve eligible unprotected proxy assets. Protected routes bypass shared cache.
10. When an agent target needs an upstream request, the first matching retry rule determines which failures can trigger another attempt.
11. The server forwards directly, forwards through the selected agent with optional alternate-agent attempts, or returns a redirect/static response.
12. [Observability](./observability) counts each request in per-minute summaries. Retained samples include status, duration, policy IDs, retry result, listener/route/target IDs, final agent ID, and byte counts.

The early route-only match is used for path security mode and route access policy, including strict rejection of encoded path separators by default. Target selection and load-balancer state changes still happen later, after WAF, rate limits, access control, and traffic shapers.

Agent target flow:

1. An agent connects outbound to management over management TLS and upgrades `GET /agent/tunnel` with `Upgrade: p2pstream-yamux`.
2. The agent authenticates with its generated agent ID and token.
3. A route target is configured with agent transport and a label selector.
4. For matching requests, the server selects a label-matched connected agent using the target's agent load-balancing policy.
5. The server opens one Yamux stream for the upstream TCP connection.
6. The server-owned HTTP transport runs over that stream; the agent enforces its destination allowlist, dials the origin, and relays bytes.
7. If an opt-in retry rule permits the failure, the failed agent is excluded and the target's load balancer selects a different eligible agent for the next attempt.

## Common Mistakes

- Exposing management `8081` as if it were a public app listener.
- Expecting Docker to publish a new listener port that was only created in the UI.
- Forgetting that agent target origins are resolved from the selected agent host.
- Running old WebSocket agents against a Yamux-tunnel server; agent and server versions must match after this breaking transport change.
- Deleting `/data` and losing SQLite, TLS material, ACME state, and the management CA.

## Related Links

- [Docker Compose quickstart](../getting-started/quickstart)
- [Publish a service](../guides/publish-a-service)
- [Expose a home lab app](../guides/expose-a-home-lab-app)
- [Backup and restore](../operations/backup-restore)
- [Identity-aware access](../reference/access-control)
- [Request retries](./request-retries)
