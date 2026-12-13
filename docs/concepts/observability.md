# Observability

p2pstream records operational data for traffic flow, proxy health, agent state, policy decisions, and live request tracing.

## What It Is

Observability combines per-minute request summaries, retained samples of individual proxy requests, agent stats, and an admin-controlled trace stream.

## When It Matters

Use observability when checking whether traffic is flowing, which routes are hot, which agents are serving requests, why a request failed, or whether cache/WAF/rate/shaping policies were selected. The management UI groups live tools under **Monitor**, with **Traffic** for request paths and **Diagnostics** for ranked failures and retained samples.

## Runtime Behavior

Every proxied request is counted in per-minute summaries. The **Overview** page and the **Monitor → Diagnostics** rankings read those summaries over `5m`, `1h`, `24h`, and `30d`, so their counts cover all traffic. The retention window is controlled by:

```text
OBSERVABILITY_RETENTION_DAYS=30
```

Individual proxy request events include status code, duration, error kind, listener ID, route ID, route target ID, WAF rule/action, cache rule/status/bytes, retry rule/count/outcome/initial error, final agent ID, request bytes, and response bytes. They back the request samples in **Monitor → Diagnostics**. Which requests keep an event is controlled by:

```text
OBSERVABILITY_REQUEST_EVENTS=problems
```

- `problems` (default) keeps an event only for a request that failed with status `400` or higher, recorded an error kind, or was retried. Recovered retries are kept even when their final status is successful. Successful requests are counted in the summaries but leave no individual event, which keeps the proxy from writing one database row per request.
- `all` keeps an event for every request. Use it when individual successful requests must be stored, and expect a database write for each request.

In `problems` mode the stored samples are also rate limited: each combination of route, status code, and error kind keeps at most 5 events per second, and at most 64 combinations are tracked per second with the rest sharing one further allowance. A failure storm therefore cannot fill the event table or push out older samples, while a rare failure on another route is still kept. The summaries count every request regardless of this limit.

Agents report memory, CPU percentage, goroutine count, active requests, request outcome counters, bytes received, and bytes sent.

Tracing emits events for live requests. Slow subscribers can drop events, and Traffic flow may sample paths to keep busy systems readable. Choose a capture level based on the details you need.

| Level | Includes |
| --- | --- |
| Basic | High-level request stages. |
| Detailed | Host, query names with redacted values, target origin, and error kind. |
| Headers | Up to 32 header names each for the request and response. Only allowlisted values are shown. |
| Debug | Request and response byte counts and debug attributes. |

Values for `Authorization`, `Cookie`, `Set-Cookie`, and other headers outside the allowlist appear as `[redacted]`. Use Headers and Debug temporarily because visible metadata such as hostnames and user agents can still identify traffic.

## Common Mistakes

- Leaving high-volume tracing enabled after troubleshooting.
- Expecting deleted old events to remain beyond `OBSERVABILITY_RETENTION_DAYS`.
- Expecting an individual event for every successful request, or for every request in a failure storm, while `OBSERVABILITY_REQUEST_EVENTS` is `problems`. Use the summaries for counts and live tracing for individual requests.
- Looking only at **Overview** when **Monitor → Traffic** is needed for stage-level behavior.
- Opening traces one by one when **Monitor → Diagnostics** can rank the failing listener, route, target, agent, status, or error dimension first.

## Related Links

- [Trace live traffic](../guides/trace-live-traffic)
- [Troubleshooting](../operations/troubleshooting)
- [Configuration reference](../reference/configuration)

<figure class="doc-screenshot">
  <img src="../assets/new/dashboard_overview.png" alt="Overview with issues needing attention, traffic trends, response outcomes, cache activity, and hotspots">
  <figcaption>Overview combines retained request summaries with current proxy and agent state.</figcaption>
</figure>

<figure class="doc-screenshot">
  <img src="../assets/new/live_traffic_diagram_tracing.png" alt="Live Traffic Flow with trace controls, request paths through the proxy, and recent traces">
  <figcaption>Monitor → Traffic can pause live updates, search or filter recent traces, and render sampled request paths across listeners, policies, route and target selection, cache decisions, agents, upstreams, and responses.</figcaption>
</figure>

Tab to editable steps in the flow diagram and press Enter to open their settings. Select a step’s trace count to filter recent traces. When requests fail, **Where problems stopped** lists the steps that stopped them and links to the affected traces.

The trace-details drawer complements the flow diagram when one request needs deeper inspection. It starts with the outcome, resolved flow, lifecycle, and policy decisions; exact headers, raw attributes, and debug data remain progressively disclosed at the tracing levels that capture them.

**Monitor → Diagnostics** ranks retained failure dimensions and shows recent failure or retry samples for the selected dashboard window. A retry sample exposes its rule ID, attempt count, outcome, and initial error kind. Filter by a failure dimension before opening an exact sample in its details drawer; refresh when the snapshot is stale or unavailable.
