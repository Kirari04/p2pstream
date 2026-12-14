# Docker Compose Quickstart

Start p2pstream with Docker Compose, persist runtime state on a Docker volume, and open the management UI over HTTPS.

## Use This When

Use this path for the normal self-hosted server deployment on a VPS, home lab host, or small private fleet. Compose starts one server container with the management UI/API on `8081`, a seeded HTTP listener on `80`, and a seeded HTTPS listener on `443`.

Compose also starts the [server updater](../operations/server-updates). **The updater has host-level Docker access** through the Docker socket. The proxy has no Docker socket. Automatic installation starts disabled. For a server-only deployment, use the two-file setup and set `P2PSTREAM_UPDATER_REPLICAS=0` in `.env` before startup.

## Prerequisites

- Linux amd64/arm64 and Docker Engine with the Docker Compose plugin.
- Host ports `80`, `443`, and `8081` available, or adjusted port mappings in `.env`.
- A hostname or IP address that browsers and agents can reach.

## Optional one-command setup

For a **new installation**, run this on the Docker host with curl and the Compose plugin installed. The script requires a local Docker daemon using a Unix socket.

```bash
curl -fsSL https://raw.githubusercontent.com/Kirari04/p2pstream/main/scripts/setup-server.sh | sh
```

This creates `./p2pstream/compose.yaml` and a private `.env`, starts the server, and prints the local management URL for first login. It refuses an existing deployment directory, container, or data volume; existing installations use the normal upgrade commands below.

By default it asks [ipify](https://www.ipify.org/) directly, bypassing configured HTTP proxies, for the host's public IPv4 address and falls back to a local IPv4 address. For a domain, or to skip that lookup, supply the address yourself:

```bash
curl -fsSL https://raw.githubusercontent.com/Kirari04/p2pstream/main/scripts/setup-server.sh | sh -s -- --host proxy.example.com
```

For staging:

```bash
curl -fsSL https://raw.githubusercontent.com/Kirari04/p2pstream/staging/scripts/setup-server.sh | sh -s -- --channel staging
```

Use `--directory`, `--http-port`, `--https-port`, or `--management-port` to override the defaults. Address detection does not open firewalls or configure NAT forwarding. The generated management certificate uses a local CA, so an initial browser certificate warning is expected.

Each script URL becomes available when the helper reaches that release channel. If it has not been published there yet, use the manual two-file setup below. The `setup-server.sh` release asset is the same channel installer: it installs the current stable image by default, or current staging with `--channel staging`, rather than pinning the release it was downloaded from. Use the manual path with an exact image tag or digest when a fixed version is needed.

Keep using the deployment directory printed by the script for later Compose commands. If a download, startup, or readiness check fails, the generated files and data remain there. Resolve the reported Docker, port, or configuration error, then run `docker compose pull && docker compose up -d` from that directory. The generated `.env` publishes management on loopback. Open the printed local URL on the server or forward the management port over SSH, for example `ssh -L 8081:127.0.0.1:8081 user@your-server`. Run `docker compose exec p2pstream cat /data/setup-token` from the generated directory and [create the administrator](./first-login) within five minutes. Then change `P2PSTREAM_MANAGEMENT_PUBLISH_ADDRESS` if agents or operators need remote access, restrict access to trusted networks, and run `docker compose up -d p2pstream`. Rerunning the fresh-install helper deliberately refuses those existing files and resources. There is no need to delete the data volume to resume.

## Create two files manually

Create a directory for the deployment. Save the following as `compose.yaml`:

<<< ../../compose.yaml

Next to it, create `.env`:

```dotenv
MANAGEMENT_PUBLIC_URL=https://your-server:8081
P2PSTREAM_IMAGE=ghcr.io/kirari04/p2pstream:latest
P2PSTREAM_HTTP_PORT=80
P2PSTREAM_HTTPS_PORT=443
P2PSTREAM_MANAGEMENT_PORT=8081
P2PSTREAM_MANAGEMENT_PUBLISH_ADDRESS=127.0.0.1
```

Replace `your-server` with your reachable hostname or IP. Use `ghcr.io/kirari04/p2pstream:staging` for prereleases, or select an exact published version tag or digest. The [Docker reference](../reference/docker) describes the channels.

The setup script is optional. No Python, host updater, or `release.json` is required. The two files belong to you and can be edited directly.

## Start the server

Run from that directory:

```bash
docker compose up -d
docker compose logs -f p2pstream
```

Open `https://localhost:8081` on the server or through SSH port forwarding. The management server uses HTTPS by default. It creates a local management CA and server certificate under `/data/certs/management`; browsers warn until you trust that CA or place management behind trusted TLS. Use your configured `MANAGEMENT_SETUP_TOKEN` or run `docker compose exec p2pstream cat /data/setup-token` from the Compose directory. Enter the token in the setup form within five minutes of startup. For remote access after first login, set `P2PSTREAM_MANAGEMENT_PUBLISH_ADDRESS` to a reachable host interface address, restrict access to trusted networks, and run `docker compose up -d p2pstream`. Keep the container’s `MANAGEMENT_BIND_ADDRESS=0.0.0.0` for Docker forwarding.

## Configure and upgrade

Edit `.env` or `compose.yaml`, then run `docker compose up -d` to apply settings. To disable the browser UI while keeping the management API and agents available, set `MANAGEMENT_UI_DISABLED=true` in `.env`.

Before updating, read [Upgrades](../operations/upgrades) and [back up the active volume](../operations/backup-restore), including the matching database encryption key. The active volume can change after each managed update.

Use **System → Server updates** to schedule upgrades. Before the first managed upgrade, you can also refresh both containers manually with the same files and volume.

```bash
docker compose pull
docker compose up -d
```

Supported database migrations run automatically at startup. An exact image tag or digest initializes the dashboard pin. After managed activation, use the [dashboard](../operations/server-updates) to change versions and keep the generated Compose override in place.

If an old server updater still manages the deployment, follow [its transition procedure](../operations/upgrades#leave-server-updater-enrollment). If only abandoned updater metadata remains in a standalone deployment, [the normal image upgrade handles it](../operations/upgrades#standalone-deployments-with-leftover-updater-state) without deleting markers or repairing Compose.

## Verification

The first browser visit should show **Setup Admin**. After setup, **Overview** should load. **Proxy → Public Listeners** shows the seeded `public-http` and `public-https` listeners. Open their shared published default site under **Proxy → Sites** to inspect its welcome route and static target. Create a separate draft site for your application's hostnames, configure its routes inside the site workspace, review readiness, and publish when ready.

<figure class="doc-screenshot">
  <img src="../assets/new/first_login_setup_admin.png" alt="p2pstream Setup Admin screen with setup token, username, and password fields">
  <figcaption>Use the first-run setup screen to create the initial administrator.</figcaption>
</figure>

Default sites handle hostnames that no named site owns. A published named site keeps its own routing boundary, including when a path has no matching route. See [Sites](../reference/sites) for listener assignments, publication, and migration of older routing configurations.

On a new database, p2pstream seeds:

| Object | Default |
| --- | --- |
| HTTP listener | `public-http` on `:80` |
| HTTPS listener | `public-https` on `:443` |
| Default site | `welcome`, published on both listeners |
| Route | One shared catch-all route at `/` with a static target named `default` |
| HTTPS fallback certificate | self-signed mapping for `localhost` |

The seeded static target serves a local `Welcome to p2pstream proxy` page. Replace it or add more specific routes before publishing real traffic.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Browser cannot connect | Confirm `docker ps`, host firewall, and `P2PSTREAM_MANAGEMENT_PORT`. |
| Certificate warning | Expected with auto management TLS until the generated CA is trusted. |
| Agent snippets use the wrong URL | Fix `MANAGEMENT_PUBLIC_URL` in `.env`, then run `docker compose up -d`. |
| Public listener does not answer | Confirm the listener exists under **Proxy → Public Listeners**, is enabled and running, and its port is published by Compose. |

See [Troubleshooting](../operations/troubleshooting) for route, TLS, agent, and cache-specific checks.

## Next Steps

- [First login](./first-login)
- [Docker Compose details](./docker-compose)
- [Publish a service](../guides/publish-a-service)
