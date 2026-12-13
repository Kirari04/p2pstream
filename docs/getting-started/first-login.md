# First Login

Create the first admin account during the setup window, then use the management console to configure the proxy.

## Use This When

Use this on a new installation, after restoring an empty database, or when you need to recover a forgotten management password.

## Prerequisites

- The server is running. Keep management access restricted to trusted operators until you create the first administrator.
- No management users exist yet for first setup.
- You can reach the management URL, initially `https://localhost:8081` for the Compose quickstart, either on the server or through SSH port forwarding.

## Steps

:::warning 5-minute setup window
The **Setup Admin** form is only available for 5 minutes after server start when no users exist. If you miss the window, restart the server to reopen it:

```bash
docker compose restart p2pstream
```
:::

1. If your deployment provides `MANAGEMENT_SETUP_TOKEN`, use that token. Otherwise, from the Compose directory on the server, read the current setup token with `docker compose exec p2pstream cat /data/setup-token`. For a binary installation, read `setup-token` in `CONFIG_DIR`. A restart replaces a generated token. A direct, loopback-only installation without a configured management proxy or public URL can omit it.
2. Open the management URL and paste the token into **Setup Admin**. Enter a username with 3 to 64 lowercase letters, numbers, underscores, or hyphens, and a password with at least 12 characters and at most 72 UTF-8 bytes.
3. Select **Create administrator** to create the account and sign in.
4. Open **Overview**, then use **Proxy → Public Listeners** to configure public endpoints and **Proxy → Sites** to manage hostnames, listener assignments, routes, and route targets. New Sites stay as drafts until you publish them.

## Runtime Rules

| Area | Behavior |
| --- | --- |
| Usernames | Normalized to lowercase and limited to lowercase letters, numbers, underscores, and hyphens. |
| Passwords | Use at least 12 characters and at most 72 UTF-8 bytes. |
| Sessions | Stored in SQLite and expire after 7 days. |
| Cookie security | Session cookie is HTTP-only, SameSite Lax, and Secure when management TLS is enabled, the public URL uses HTTPS, `ENV=production`, or `MANAGEMENT_COOKIE_SECURE=true`. |

## Verification

After login, the **Overview** dashboard should load with live proxy status, request totals, and traffic trends. The sidebar is grouped as follows:

- **Observe**: **Overview** and **Monitor**, with **Traffic** and **Diagnostics** under Monitor.
- **Configure**: **Proxy**, with **Sites** and **Public Listeners**, plus **Agents**, **Traffic Policy**, **Templates**, and **TLS**. Routes are managed inside their site. Traffic policy contains separate **Rate limits**, **WAF**, **Access**, **Cache**, **Retries**, and **Traffic shaper** tabs.
  - Under **Agents**, choose **Fleet**, **Activity**, or **Updates**. Open **WAF** for **Captcha Providers**, **GeoIP**, and **Trusted Proxies**.
- **System** includes **Environments**, **API Tokens**, and **Management TLS**.

Use **Search** or press **Ctrl+K** (**Cmd+K** on macOS) to open a page or switch environments. To log out, open the account menu at the bottom of the sidebar.

<figure class="doc-screenshot">
  <img src="../assets/new/first_login_setup_admin.png" alt="p2pstream Setup Admin screen with setup token, username, and password fields">
  <figcaption>Creating the first administrator signs you in automatically. The setup form is then unavailable.</figcaption>
</figure>

<figure class="doc-screenshot">
  <img src="../assets/new/login_page.png" alt="p2pstream login page with username and password fields">
  <figcaption>After signing out or when your session expires, log in with the account you created during setup.</figcaption>
</figure>

<figure class="doc-screenshot">
  <img src="../assets/new/dashboard_overview.png" alt="Overview with issues needing attention, traffic trends, response outcomes, cache activity, and hotspots">
  <figcaption>The Overview page is the first post-login health check. It confirms the selected environment, public proxy state, recent traffic, problem signals, and quick access to the configuration areas.</figcaption>
</figure>

## Troubleshooting

| Symptom | Fix |
| --- | --- |
| Setup window expired and no users exist | Restart the server and create the first admin within 5 minutes. |
| Forgot an existing password | Reset the user against the same SQLite database. |
| Reset command uses the wrong database | Run it in the container or pass the same `CONFIG_DIR` or `--database-url` used by the server. |

Docker Compose recovery:

```bash
docker compose exec p2pstream /app/p2pstream users reset-password admin
```

Binary/systemd recovery:

```bash
sudo env CONFIG_DIR=/var/lib/p2pstream /usr/local/bin/p2pstream users reset-password admin
```

The reset command revokes the user’s sessions and **all management API tokens on this instance**. Issue new tokens for remote environments and integrations after recovery.

## Next Steps

- [Publish a service](../guides/publish-a-service)
- [Security hardening](../operations/security-hardening)
- [Environments reference](../reference/environments)
- [CLI reference](../reference/cli)
