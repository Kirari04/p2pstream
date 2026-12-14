# Limits and Shaping

WAF rules, rate limits, traffic shapers, cache rules, and request retry rules are global public proxy controls.

## What It Is

These controls protect, slow, or cache public traffic around route/target selection.

| Layer | Runs | Typical use |
| --- | --- | --- |
| WAF | Before rate limits | Block, captcha, or queue traffic by HTTP match rules. |
| Rate limits | Before traffic shaping | Reject repeated requests with `429`. |
| Traffic shaping | Before route/target forwarding | Slow upload and download streams without rejecting the request. |
| Cache | After route/target selection | Serve eligible public proxy assets from proxy storage. |
| Retries | After a cache miss, during agent upstream forwarding | Retry eligible transport failures, selected HTTP statuses, or interrupted buffered responses through another agent in the selected target. |

## When It Matters

Use these controls when protecting login endpoints, controlling API budgets, slowing large transfers, queuing short traffic surges, or caching public static assets.

## Runtime Behavior

The proxy processes requests in this order. A response at any step ends processing.

1. Request admission, global path checks, and ACME HTTP challenge handling
2. Site authority and HTTPS SNI checks, then reserved WAF endpoints
3. Early site and route match for path security and access policy
4. WAF evaluation and rate limits
5. [Access control](../reference/access-control) for protected routes
6. Traffic shaper selection
7. Route resolution and redirect handling or forward target selection
8. Response capacity check, then cache lookup for eligible proxy requests
9. Cached or static response, or origin forwarding with optional agent retries

Policy matching uses request-only CEL `match_rule` expressions for method, protocol, host, path, remote IP/CIDR, headers, cookies, and query parameters. See [CEL Policy Matching](../reference/cel) for the shared matcher syntax, validation rules, and examples. Policy APIs and persisted rules use `match_rule` with CEL and optional builder JSON. If no key parts are configured, remote IP is used.

Cache and retry `route_ids` and `target_ids` remain separate filters evaluated after route/target selection.

Traffic shaping uses byte-per-second token buckets. `per_key` shares a bucket for requests with the same key; `per_request` gives each request its own bucket.

Cache rules store eligible public proxy `GET` responses. A `HEAD` request can use an existing entry. Cache hits still pass through WAF, rate limits, and traffic shaping first.

Retry rules are first-match policies for agent-backed proxy targets. They keep the selected target fixed and exclude previously attempted agents. The safest rule covers `GET`/`HEAD`, allows one retry, and retries connection-establishment failures only. See [Request Retries](./request-retries) for replay limits and duplicate-request safety.

<figure class="doc-screenshot">
  <img src="../assets/new/traffic_policies_waf_and_ratelimits.png" alt="WAF rules with separate navigation for Captcha Providers, GeoIP, and Trusted Proxies">
  <figcaption>Under WAF, use Rules for request decisions, Captcha Providers for challenge credentials, GeoIP for country lookups, and Trusted Proxies for visitor identity.</figcaption>
</figure>

<figure class="doc-screenshot">
  <img src="../assets/new/traffic_policies_cache_and_trafficshaper.png" alt="p2pstream Traffic policy Traffic shaper tab showing a filterable compact rule table with matches, budgets, scope, priority, and state">
  <figcaption>Traffic shaper has its own tab and filter. Cache rules and cache storage operations remain on the separate Cache tab because cache is evaluated after route and target selection.</figcaption>
</figure>

## Common Mistakes

- Using remote IP behind a reverse proxy without configuring **Traffic Policy → WAF → Trusted Proxies**.
- Creating broad rules with low priority numbers that catch unrelated traffic.
- Expecting cache hits to bypass rate limits or WAF.
- Expecting requests with cookies to use shared cache.
- Retrying side-effecting methods without an upstream idempotency key.

## Related Links

- [Rate limit a route](../guides/rate-limit-a-route)
- [Shape bandwidth](../guides/shape-bandwidth)
- [WAF](./waf)
- [Public asset cache](./cache)
- [Request retries](./request-retries)
