# Screenshots

A visual reference for the current p2pstream management console. These images are documentation assets under `docs/assets/new/` and are used throughout the docs where they clarify the current UI.

## Overview And Monitor

<div class="screenshot-gallery screenshot-gallery-full">
  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/first_login_setup_admin.png" alt="Setup Admin with setup token, username, and password fields">
    <figcaption>First login setup</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/login_page.png" alt="p2pstream login page with username and password fields">
    <figcaption>Login page</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/dashboard_overview.png" alt="Overview with issues needing attention, traffic trends, response outcomes, cache activity, and hotspots">
    <figcaption>Overview dashboard</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/live_traffic_diagram_tracing.png" alt="Live Traffic Flow with trace controls, request paths through the proxy, and recent traces">
    <figcaption>Monitor traffic flow</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/traffic_trace_request_details.png" alt="Trace details for a request handled through a remote agent, including its outcome, timing, route, and target">
    <figcaption>Trace details for an agent request</figcaption>
  </figure>
</div>

## Proxy Configuration

Configure hostnames, listener assignments, and routes in the [Site workspace](./sites). Route and target editors open inside their owning site.

<div class="screenshot-gallery screenshot-gallery-full">
  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/proxy_backends_and_routes.png" alt="Sites directory showing hostname, listener assignments, readiness, and actions for each Site">
    <figcaption>Sites and publication readiness</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/proxy_listeners.png" alt="Proxy listener list with bind addresses, assigned Sites, configuration and runtime states, and row actions">
    <figcaption>Searchable public-listener table</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/proxy_edit_interface_listener_modal.png" alt="p2pstream Edit Listener drawer showing name, bind address, port, HTTP or HTTPS protocol, and enabled state">
    <figcaption>Edit Listener drawer</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/proxy_edit_route_modal.png" alt="Site workspace with hostname mode, a served hostname, and an HTTP listener assignment">
    <figcaption>Site workspace</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/proxy_edit_backend_modal.png" alt="Advanced target settings with request headers, upstream authentication, and active health checks">
    <figcaption>Advanced proxy target settings</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/proxy_direct_route_modal.png" alt="p2pstream route drawer showing a direct upstream target for app traffic">
    <figcaption>Direct route target</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/proxy_agent_route_target_modal.png" alt="p2pstream route drawer showing an agent-selected target with label selectors">
    <figcaption>Agent route target</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/proxy_redirect_route_modal.png" alt="p2pstream route drawer showing an external redirect target with status, path-suffix preservation, and query preservation">
    <figcaption>Redirect route</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/proxy_static_response_target_modal.png" alt="p2pstream Edit Route drawer showing the currently available static target controls for name, type, priority group, weight, status, inline body, and enabled state">
    <figcaption>Static target inline-body controls</figcaption>
  </figure>
</div>

## Agents

<div class="screenshot-gallery screenshot-gallery-full">
  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/agents_page.png" alt="Agents Fleet with searchable registered agents, connection state, load, and investigation actions">
    <figcaption>Registered agents and fleet health</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/new_agent_modal_setup.png" alt="Install Agent dialog with the management URL and setup options. The command is hidden to protect credentials.">
    <figcaption>Install Agent command</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/agent_edit_labels_modal.png" alt="p2pstream agent drawer showing user labels and read-only system labels for route target selection">
    <figcaption>Agent labels drawer</figcaption>
  </figure>
</div>

## Traffic Policies

<div class="screenshot-gallery screenshot-gallery-full">
  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/traffic_policies_waf_and_ratelimits.png" alt="WAF rules with separate navigation for Captcha Providers, GeoIP, and Trusted Proxies">
    <figcaption>WAF rules and settings navigation</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/waf_captcha_provider_modal.png" alt="p2pstream Edit Captcha Provider drawer showing provider type, site key, saved-secret state, and enabled state">
    <figcaption>Edit Captcha Provider drawer</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/edit_waf_modal.png" alt="p2pstream Edit WAF Rule drawer showing name, priority, enabled state, Captcha action, Automatic activation, CEL match, and geographic targeting">
    <figcaption>WAF action, activation, match, and geographic targeting</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/edit_ratelimit_modal.png" alt="p2pstream Edit Rate Limit drawer showing name, priority, enabled state, algorithm choices, limit, window, burst, live budget preview, and CEL match">
    <figcaption>Rate-limit algorithm, budget preview, and match</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/traffic_policies_cache_and_trafficshaper.png" alt="p2pstream Traffic policy Traffic shaper tab showing a filterable compact table with match and key, upload and download budget, scope, priority, state, and actions">
    <figcaption>Traffic shaper tab</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/cache_settings_section.png" alt="p2pstream Traffic policy Cache tab showing filterable cache rules plus cache storage enabled, disk, memory, hot-object, entry, cleanup, save, and purge controls">
    <figcaption>Cache rules and storage operations</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/edit_cache_modal.png" alt="p2pstream cache rule drawer showing match builder, route and target filters, TTL, query handling, vary headers, status codes, and object limits">
    <figcaption>Cache rule drawer</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/edit_traffic_shaper.png" alt="p2pstream traffic shaper drawer showing request match, budget scope, key parts, upload and download byte rates, burst, and exempt bytes">
    <figcaption>Traffic shaper drawer</figcaption>
  </figure>
</div>

## Response Templates

<div class="screenshot-gallery screenshot-gallery-full">
  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/response_template_page.png" alt="Response Templates inventory with template kinds, usage, placeholders, and editing actions">
    <figcaption>Response template inventory</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/edit_template_modal.png" alt="p2pstream Edit Response Template drawer showing name, locked kind with immutability guidance, content type, description, body editor, and preview">
    <figcaption>Template drawer with immutable kind</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/edit_template_modal_with_dynamic_values_waf.png" alt="p2pstream WAF response template drawer showing allowed dynamic placeholders and rendered sample values for captcha or waiting-room pages">
    <figcaption>WAF template placeholders</figcaption>
  </figure>
</div>

## TLS

<div class="screenshot-gallery screenshot-gallery-full">
  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/tls_page.png" alt="TLS certificate mappings with listener, hostname, lifecycle status, and a separate DNS credentials section">
    <figcaption>TLS certificate and DNS credential inventory</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/tls_httpchallenge_letsencrypt_modal.png" alt="p2pstream Edit TLS Mapping drawer showing HTTP-01 selected, Let's Encrypt CA environment, hostname pattern, HTTPS listener, ACME email, and enabled state">
    <figcaption>Edit HTTP-01 mapping</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/tls_dns_credential_modal.png" alt="p2pstream Edit DNS Credential drawer showing name, Cloudflare zone ID, saved API-token state, and enabled state">
    <figcaption>Edit DNS credential</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/tls_dnschallenge_cloudflare_modal.png" alt="p2pstream Edit TLS Mapping drawer showing DNS-01 challenge with a saved Cloudflare DNS credential">
    <figcaption>Edit DNS-01 mapping</figcaption>
  </figure>
</div>

## System Settings

<div class="screenshot-gallery screenshot-gallery-full">
  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/settings_api_tokens.png" alt="p2pstream API tokens page under System showing the selected environment, issued-token table, expiry, last-used time, status, Create Token, refresh, and revoke actions">
    <figcaption>Selected-environment API tokens</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/environment_settings_page.png" alt="Remote environment registry with endpoint, trust status, connectivity tests, and certificate review">
    <figcaption>Remote environment registry</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/settings_environment_editor_modal.png" alt="p2pstream Edit Environment drawer showing management URL, Direct or Agent transport, retained access-token state, enabled state, and response-header timeout">
    <figcaption>Edit Environment drawer</figcaption>
  </figure>

  <figure class="doc-screenshot screenshot-tile">
    <img src="../assets/new/environment_trust_certificate.png" alt="p2pstream Trust Certificate dialog showing the environment, full SHA-256 fingerprint, subject, issuer, certificate names, valid-until time, and Trust Certificate action">
    <figcaption>Environment certificate trust</figcaption>
  </figure>
</div>

## About the examples

The screenshots use disposable test data. The example uses test domains and local ports. Its ACME mappings are disabled to avoid requesting real certificates. The installation command is hidden because it contains credentials. Generate your own agent command in **Agents → Fleet**.

## Related Tasks

- [First login](../getting-started/first-login)
- [Trace live traffic](../guides/trace-live-traffic)
- [Observability](../concepts/observability)
