# Request Retries

Request retry rules recover selected public requests from transient agent-tunnel failures, VPN failures, and explicitly selected upstream error responses by making another attempt through a different agent.

## What It Is

Retries are opt-in global traffic-policy rules. They apply only to agent-backed proxy targets and are evaluated after route/target selection and a cache miss. The first enabled matching rule wins by priority, then rule ID.

The safe starting configuration is:

| Setting | Recommended value |
| --- | --- |
| Methods | `GET`, `HEAD` |
| Retry attempts | `1` |
| Failure boundary | Connection establishment only |
| HTTP response failover | Transport only |
| Request body replay | Do not buffer |
| Response completion | Stream immediately |

A rule allows one to three retries beyond the initial attempt. The example gives one alternate agent a chance when the initial tunnel, stream, or origin connection fails before p2pstream knows the request was written.

## Runtime Guarantees

For every retry, p2pstream:

- keeps the already-selected route target, upstream URL, headers, TLS policy, and cache identity;
- excludes every agent already attempted by that request;
- asks the target's configured agent load balancer to choose among the remaining eligible agents;
- never sends an intermediate retryable response's headers or body to the client;
- retries on the basis of HTTP status only when its exact `400`–`599` status is configured on the matching rule;
- never retries `CONNECT`, `TRACE`, or protocol-upgrade requests;
- counts request concurrency once for the logical client request, while bandwidth shaping accounts for bytes transferred by each actual attempt.

Retries do not jump to a different route target. Target failover can change URL, headers, TLS, or application semantics, so it remains the responsibility of normal route-target selection on the next client request.

## Failure Boundaries

**Connection establishment only** retries when the attempt failed before the HTTP transport reported the request written and before it consumed request-body bytes. It covers agent disconnects, tunnel stream failures, agent capacity responses, and dial failures/timeouts. Certificate validation failures, forbidden destinations, server capacity, request-body read failures, and client cancellation are not retried.

**Any failure before response headers** also retries failures after the request may have reached the upstream, such as a response-header timeout or EOF. This can recover more VPN failures, but it can duplicate an upstream operation. The management API requires an explicit duplicate-risk acknowledgement for this mode.

## HTTP Response Failover

Each rule can optionally retry up to 64 exact error statuses from `400` through `599`. The management UI provides presets for gateway failures (`502`, `503`, `504`) and broader transient failures (`408`, `425`, `429`, `500`, `502`, `503`, `504`), plus a custom list. Status retries are disabled by default so existing rules keep their transport-only behavior.

When a configured status is received, p2pstream closes and discards that attempt's response body, then replays the request through a different eligible agent. If no alternate agent or retry attempt remains, the final response is returned unchanged. A request with an unbuffered body is retried only if the body was not consumed; buffered bodies follow the same replay limits as transport retries.

HTTP status retries always require duplicate-risk acknowledgement. A retryable status proves only that one attempt returned an error; it does not prove that the upstream performed no side effect, and p2pstream does not mark an agent unhealthy solely because of an origin status.

## Request Bodies And Memory

Without buffering, a body-bearing request can retry only when the failed attempt consumed zero body bytes. With buffering enabled, bodies at or below the rule's replay limit are read once and supplied from a fresh reader to each attempt.

The per-rule replay limit is capped at 4 MiB. Request replay and response completion share a 64 MiB server-wide buffer budget. If a body exceeds its rule limit or the global reservation is unavailable, the request still streams normally, but retry is skipped if the attempt consumes body bytes. The client request is not rejected merely because replay buffering was unavailable.

## Response Completion

**Stream immediately** is the default. Once p2pstream sends headers to the client, it cannot retry a broken response. For small downloads or API responses, choose **Buffer bounded responses** to hold the headers and body until the upstream finishes. If the body is interrupted while buffered, p2pstream can retry through another eligible agent when the request can be replayed and attempts remain. Buffering increases time to first byte and requires duplicate-risk acknowledgement.

The editor starts at 8,192 KiB and 30 seconds. Set a limit from 1 to 65,536 KiB and a wait from 1 to 300 seconds. If the response exceeds either limit or the shared memory budget is unavailable, p2pstream streams the response without restarting it. A later interruption can then reach the client.

Buffering excludes `HEAD`, bodyless responses, ranges, `206`, server-sent events, gRPC, `multipart/x-mixed-replace`, and responses with `X-Accel-Buffering: no`.

## Duplicate Requests

No proxy can prove that an upstream did not process a request when the connection disappears before its response arrives. The broader failure mode, HTTP status retries, buffered response retries, and any method outside `GET`, `HEAD`, and `OPTIONS` (including the all-methods wildcard) require explicit duplicate-risk acknowledgement.

Use an application idempotency key when retrying operations with side effects. An idempotency key lets the upstream recognize the second delivery as the same logical operation; the proxy itself does not manufacture or interpret those keys.

## Scope And Matching

Rules can filter by HTTP methods, route IDs, agent target IDs, and the shared request-only CEL matcher. Empty route and target filters mean all agent-backed proxy targets. Direct proxy targets, static responses, and redirects never match retry rules.

The **Traffic Policy → Retries** table shows exact scope, failure boundary, replay limit, priority, state, and duplicate-risk warnings.

## Observability

Each logical request counts once in the per-minute summaries, regardless of how many attempts it takes. Retry metadata records the selected rule, number of retries, outcome (`recovered`, `exhausted`, or `skipped`), and the first retry error kind. Status-triggered retries use error kinds such as `upstream_status_502`. Recovered requests qualify for **Monitor → Diagnostics** samples even when their final response is successful. Individual events are subject to the [observability sampling limits](./observability).

Live tracing emits an **Upstream retry** stage with the failed agent, replacement agent, attempt number, and error kind. Structured proxy logs include the request ID, attempt number, maximum attempts, and selected agent.

## Common Mistakes

- Enabling all methods without application-level idempotency protection.
- Expecting an unlisted response status to trigger a retry.
- Configuring only one matching connected agent; no alternate agent is then available.
- Treating retry rules as cross-target failover.
- Setting a replay limit larger than needed and consuming memory for bodies that should not be repeated.

## Related Links

- [Build an Agent Pool](../guides/agent-pool)
- [Limits and Shaping](./limits-and-shaping)
- [Observability](./observability)
- [Trace Live Traffic](../guides/trace-live-traffic)
