# Expose a Home Lab App Through an Agent

Expose a service from a private network by installing an agent that connects outbound to the p2pstream management server.

## Use This When

Use an agent target when the upstream service is reachable from a home lab or remote host, but not from the public p2pstream server.

Example:

| Role | Value |
| --- | --- |
| p2pstream management | `https://proxy.example.com:8081` |
| Home lab service | `http://homeassistant.local:8123` |
| Public URL | `https://ha.example.com` |

## Prerequisites

- The p2pstream server is reachable by the agent over management HTTPS/TLS and `/agent/tunnel`.
- `MANAGEMENT_PUBLIC_URL` is set to the external management URL.
- The home lab host can reach the upstream service.
- Public DNS for `ha.example.com` points to the p2pstream server.

## Steps

1. Open **Agents → Fleet** and select **Add agent**. Enter the agent in the **Add agent** drawer, then select **Create agent**.

   | Field | Value |
   | --- | --- |
   | Name | `home-lab` |
   | Enabled | On |

   After creation, the **Install Agent** dialog shows the agent ID. Expand **Credentials included in the command** to view the one-time token.

   <figure class="doc-screenshot">
     <img src="../assets/new/new_agent_modal_setup.png" alt="Install Agent dialog with the management URL and setup options. The command is hidden to protect credentials.">
     <figcaption>Copy the command from Install Agent before selecting Done. It contains the one-time token.</figcaption>
   </figure>

2. Select **Linux install** and expand **Advanced setup options**. Enter `homeassistant.local:8123` in **Agent destination allowlist**. A blank field permits only loopback on a new installation and preserves the existing policy on reinstall.

   Copy the generated command and paste it into a terminal on the agent host. The command already includes the agent token and, when enabled, the updater enrollment token. It downloads the installer and binary for the selected release and host architecture, then verifies their SHA-256 checksums before installation. No local file paths or separate token entry are required.

   The installer creates `/usr/local/bin/p2pstream`, `/etc/p2pstream/agent.env`, and `p2pstream-agent.service`, then restarts the agent service. For an existing host, use **More → Reinstall / repair** to keep its token and enable managed updates. After explicit token rotation, run the separate token-change command. Independently verified local files can still be selected under **Advanced setup options**.

3. Check the agent service:

   ```bash
   sudo systemctl status p2pstream-agent
   sudo journalctl -u p2pstream-agent -f
   ```

4. Select **Edit** for the agent and add a label in the **Edit agent** drawer, for example:

   | Key | Value |
   | --- | --- |
   | `site` | `home-lab` |

   Labels under `p2pstream.io/` are system-owned and read-only. The exact-agent selector label is `p2pstream.io/agent-id=<agent public ID>`. Empty label values are allowed, but should be used only when you intentionally want to match an empty value.

   <figure class="doc-screenshot">
     <img src="../assets/new/agent_edit_labels_modal.png" alt="p2pstream Edit Agent drawer showing user labels and a read-only exact-agent system label">
     <figcaption>Agent labels are the bridge between connected workers and agent route targets. User labels are editable; system labels are read-only and can be copied for exact-agent targeting.</figcaption>
   </figure>

5. Open **Proxy → Sites** and create a draft site for `ha.example.com`, assigned to `public-https`. Inside the open site, select **Add the first route** and add an agent proxy target in the nested route drawer:

   :::warning Origin resolution
   The origin URL is resolved from the **agent host**, not from the p2pstream server. Set it to whatever the agent host can reach — `localhost`, a LAN hostname, or an internal IP are all valid here.
   :::

   | Field | Value |
   | --- | --- |
   | Name | `homeassistant` |
   | Type | Proxy |
   | Transport | Agent |
   | URL | `http://homeassistant.local:8123` |
   | Agent selector | `site=home-lab` |
   | Priority group | `0` |
   | Weight | `100` |
   | Enabled | On |

   <figure class="doc-screenshot">
     <img src="../assets/new/proxy_agent_route_target_modal.png" alt="p2pstream Edit Route drawer showing an agent proxy target with label selectors and a live match preview">
     <figcaption>The agent target section selects agents by label and keeps the origin URL relative to the selected agent host, not the p2pstream server.</figcaption>
   </figure>

   New agent targets use round-robin selection among matching agents by default. The public configuration API supports additional agent-selection policies; the redesigned route drawer retains an existing policy but does not currently expose a control to change it.

6. Configure the route's path match and save it to return to the site. Hostnames and listeners come from the site:

   | Field | Value |
   | --- | --- |
   | Path prefix | `/` |

7. Use the site readiness summary, or **TLS → Add Certificate**, to create an ACME certificate mapping for `ha.example.com` on `public-https`. Review readiness and select **Publish** in the site workspace.

## Verification

Run:

```bash
curl -I https://ha.example.com
```

**Agents → Fleet** should show the agent connected, and **Monitor → Traffic** tracing should show the selected route target and agent.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Agent offline | Confirm `MANAGEMENT_URL`, CA material, token, and outbound firewall access. |
| Target fails | Test `http://homeassistant.local:8123` from the agent host and confirm that `AGENT_ALLOW_TARGETS` permits `homeassistant.local:8123`. |
| Health check unhealthy | Health checks run from each matching connected agent. |
| Need to remove the agent | On **Agents**, select **More → Show uninstall command**, or use [Systemd uninstall](../operations/systemd#uninstall-agent). |

Agent selectors require at least one label, and all selector labels must match the same agent. If no label-matched agent is connected, requests to this target fail until an enabled matching agent reconnects.

## Next Steps

- [Build a multi-agent target](./agent-pool)
- [Agents](../concepts/agents)
- [Systemd operations](../operations/systemd)
