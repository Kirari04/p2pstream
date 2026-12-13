# Release Binary

Install the release binary directly on a Linux host when you do not want Docker to manage the server.

## Use This When

Use this advanced path for a systemd-managed host install, custom networking, or environments where Docker is not available. Most selfhosters should start with [Docker Compose](./quickstart).

## Prerequisites

- Linux `amd64` or `arm64`.
- The Linux archive, matching source archive, and `checksums.txt` from GitHub Releases.
- Bun 1.4.5 on the build machine. The release executable serves the management UI from disk, and the Linux archive only packages the executable and legal files.
- A persistent data directory such as `/var/lib/p2pstream`.
- Root or equivalent privileges when binding low ports such as `80` and `443`.

## Steps

1. Replace `vX.Y.Z` with the exact release tag throughout. Download and check both archives in an empty directory.

   ```bash
   curl -fLO https://github.com/Kirari04/p2pstream/releases/download/vX.Y.Z/p2pstream_vX.Y.Z_linux_amd64.tar.gz
   curl -fLO https://github.com/Kirari04/p2pstream/releases/download/vX.Y.Z/p2pstream_vX.Y.Z_source.tar.gz
   curl -fLO https://github.com/Kirari04/p2pstream/releases/download/vX.Y.Z/checksums.txt
   sha256sum -c checksums.txt --ignore-missing
   tar -xzf p2pstream_vX.Y.Z_linux_amd64.tar.gz
   ```

   Use `linux_arm64` on ARM hosts.

   `checksums.txt` detects an incomplete or corrupted download. Stable and
   staging releases also include a canonical update manifest whose
   `release_assets` inventory binds the exact name, size, and SHA-256 of the
   archive, source bundle, checksum file, raw binaries, and OCI descriptors.
   GitHub Releases is the authenticated distribution source; pin an exact
   version and verify its downloaded files against the manifest before
   installation.

2. Install the binary:

   ```bash
   sudo install -m 0755 p2pstream /usr/local/bin/p2pstream
   sudo install -d -m 0700 /var/lib/p2pstream
   ```

3. Build the browser UI from the matching source and install it where the service can read it. If building elsewhere, copy the contents of `dist/` to the same destination on the server.

   ```bash
   tar -xzf p2pstream_vX.Y.Z_source.tar.gz
   (
     set -e
     cd p2pstream-vX.Y.Z/web/management
     bun install --frozen-lockfile
     bun run build
     sudo install -d -m 0755 /usr/local/share/p2pstream/web
     sudo cp -R dist/. /usr/local/share/p2pstream/web/
   )
   ```

4. Restrict management access to trusted clients and start the server for an initial test.

   ```bash
   sudo env CONFIG_DIR=/var/lib/p2pstream \
     MANAGEMENT_UI_DIST_DIR=/usr/local/share/p2pstream/web \
     MANAGEMENT_PUBLIC_URL=https://proxy.example.com:8081 \
     /usr/local/bin/p2pstream server
   ```

5. In another terminal, run `sudo cat /var/lib/p2pstream/setup-token` and [create the administrator](./first-login) within five minutes of startup. If you configured `MANAGEMENT_SETUP_TOKEN`, use that value instead.

6. For production, stop the foreground process and configure systemd with the same `CONFIG_DIR`, `MANAGEMENT_UI_DIST_DIR`, and `MANAGEMENT_PUBLIC_URL`.

   :::tip Production setup
   The `.env` file is optional for the binary install — environment variables can be passed directly or via a systemd `EnvironmentFile`. For a long-running server, use the [Systemd guide](../operations/systemd) to create a proper service unit with automatic restart.
   :::

## Runtime Effects

`p2pstream server` reads `.env` and environment variables, starts management on `MANAGEMENT_PORT` default `8081`, loads public listeners from SQLite, and stores generated files under `CONFIG_DIR` when `DATABASE_URL` is unset.

The same binary also includes the agent command:

```bash
p2pstream agent \
  --management-url https://proxy.example.com:8081 \
  --pin-management-ca \
  --management-ca-file /etc/p2pstream/management-ca.pem \
  --management-trust-file ./p2pstream-agent-state/management-ca.pem \
  --agent-id agent-... \
  --agent-token ...
```

Most agent installs should still use the command from the **Install Agent** dialog under **Agents → Fleet** so the ID, token, URL, and CA material match the registered agent.

The release archive includes `LICENSE`, `NOTICE`, and third-party notices under `third-party/`.

## Verification

Open:

```text
https://proxy.example.com:8081
```

Then confirm **Overview** loads and **Proxy → Public Listeners** shows any configured listeners.

<figure class="doc-screenshot">
  <img src="../assets/new/first_login_setup_admin.png" alt="p2pstream Setup Admin screen shown on a fresh binary installation before the first user exists">
  <figcaption>A fresh binary install starts with the same setup screen as Compose when the database has no users.</figcaption>
</figure>

<figure class="doc-screenshot">
  <img src="../assets/new/login_page.png" alt="p2pstream login page shown after initial admin setup">
  <figcaption>After setup, return to the management URL and sign in with the admin account you created.</figcaption>
</figure>

<figure class="doc-screenshot">
  <img src="../assets/new/dashboard_overview.png" alt="Overview with issues needing attention, traffic trends, response outcomes, cache activity, and hotspots">
  <figcaption>The Overview page confirms the binary server is running, selected, and reporting proxy state before you install the systemd unit.</figcaption>
</figure>

If you use systemd, check the service and its logs.

```bash
sudo systemctl status p2pstream
sudo journalctl -u p2pstream -f
```

## Troubleshooting

| Symptom | Check |
| --- | --- |
| `management UI not built` (503) | Check that `MANAGEMENT_UI_DIST_DIR` contains a readable `index.html` and assets. |
| Cannot bind `80` or `443` | Run with enough privileges, grant capabilities, or use high ports. |
| Data disappears after restart | Ensure `CONFIG_DIR` points to persistent storage. |
| Browser warns about management TLS | Trust the generated CA or provide trusted management TLS. |
| Agents cannot verify management | Pass the generated management CA to the agent. |

## Next Steps

- [Systemd](../operations/systemd)
- [Configuration reference](../reference/configuration)
- [CLI reference](../reference/cli)
