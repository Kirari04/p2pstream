# Route Targets

Route targets describe what a forward route can send traffic to. They replace the old standalone backend model: destinations now live directly on the route that uses them.

## What It Is

A forward route has one or more enabled targets. A target can either proxy to an upstream origin or return a static response directly from p2pstream.

| Target type | Use |
| --- | --- |
| Proxy | Forward the request to an upstream origin. |
| Static | Return a configured status code, headers, and body. |

Proxy targets have a transport:

| Transport | Behavior |
| --- | --- |
| Direct | The p2pstream server connects to the upstream origin. |
| Agent | The server selects a connected agent by label selector, then uses that agent to dial the upstream TCP origin. |

Open a site under **Proxy → Sites** to see its routes and target summaries. Add or edit a route in the nested editor; the site supplies its hostnames and listener assignments, and the route owns its target pool.

<figure class="doc-screenshot">
  <img src="../assets/new/proxy_edit_backend_modal.png" alt="Advanced target settings with request headers, upstream authentication, and active health checks">
  <figcaption>Expand Advanced target settings to configure upstream headers, basic authentication, and health checks for this target.</figcaption>
</figure>

::: info Advanced target fields
Expand **Advanced target settings** in the route drawer to configure upstream request headers, basic authentication, and active health checks for proxy targets, or response headers and a generic body template for static targets. **Target balancing** controls selection among route targets. To change how an agent target chooses among matching agents, set `agent_load_balancing` through the management API.
:::

## Runtime Behavior

Route matching picks the first enabled matching route by priority, then ID. If no explicit route matches, the selected site's enabled default route is used, if configured.

Forward target selection works in two steps:

1. p2pstream filters enabled, valid, and healthy targets.
2. It chooses from the lowest available priority group using the route target load-balancing policy.

Targets in a higher priority group are failover targets. They are only considered when every lower priority group is unavailable.

Agent targets use label selectors. A selector matches enabled agents whose labels contain every requested key/value, and all selector labels must match the same agent. User labels are configured in the Agent editor. Labels under `p2pstream.io/` are system-owned and read-only. The system label `p2pstream.io/agent-id=<agent public_id>` provides exact-agent targeting. Empty label values are valid, but should be used intentionally because they only match labels with an empty value.

Each direct target has an optional [destination policy](../operations/security-hardening.md#destination-and-hostname-trust). It limits new connections, including health checks, to public addresses or an explicit list of IPs and networks. The default allows any address.

Proxy targets have an upstream response-header timeout. The default is `60000` milliseconds. It controls how long p2pstream waits for upstream response headers; it does not limit response streaming after headers arrive.

Direct and agent targets enforce HTTP timeout and origin TLS policy from the server transport. For agent targets, the selected agent carries a raw TCP stream over Yamux, but the server still owns HTTP semantics and TLS verification. Keep `tls_skip_verify` off so the server verifies the origin's identity.

Proxy targets can define HTTP health checks:

- method `GET` or `HEAD`,
- path starting with `/`,
- interval and timeout,
- healthy and unhealthy thresholds,
- expected status range.

Direct target health checks run from the p2pstream server. Agent target health checks run through matching connected agents. When health checks are enabled, unhealthy or passively cooling-down targets or target-agent paths are skipped for later requests.

Cache rules apply only to proxy targets. Static targets and redirect routes are not cached.

Static response bodies can be defined inline on the target or selected from a central generic response template. The template supplies only the body; the static target still controls status and response headers such as `Content-Type`, `Cache-Control`, and `Retry-After`.

## Common Mistakes

:::warning Be careful with `tls_skip_verify`
`tls_skip_verify` disables certificate-chain, hostname, and expiry checks for the origin, including health checks. A network attacker can impersonate the origin; a private network or a self-signed certificate does not remove that risk. Keep it off in production. If temporarily enabled to diagnose a certificate error, restore verification after installing a certificate trusted by the server.
:::

- Setting an agent target origin that only the server can resolve. The selected agent must resolve the origin and its local [destination allowlist](./agents) must permit the connection.
- Forgetting to label agents before creating a label-selected agent target.
- Putting fallback targets in the same priority group as primary targets.
- Expecting p2pstream to replay the same failed request to another target.
- Confusing health-check timeout with upstream response-header timeout.

## Related Links

- [Publish a service](../guides/publish-a-service)
- [Build a multi-agent target](../guides/agent-pool)
- [Response templates reference](../reference/response-templates)
- [Cache](./cache)
- [Routing rules reference](../reference/routing-rules)
