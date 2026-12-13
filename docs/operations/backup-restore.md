# Backup and Restore

Back up the full `CONFIG_DIR` and the matching deployment. The standard Compose server starts on `p2pstream-data`. A managed update switches to a new volume. **Always use the volume mounted at `/data` on the active server.** Local recovery points depend on the same host and Docker storage.

## Back up a Compose server

Use the [backup utility](https://github.com/Kirari04/p2pstream/blob/main/scripts/server-backup.py) from a trusted checkout of your release. It requires Python 3.11 or newer, Linux Docker Compose, a published GHCR image, the standard SQLite layout and permission to read the root-owned updater journal. Use a shell with access to the same Docker daemon for every step. Keep backups private and encrypted. They contain credentials, sessions and private keys.

1. Pause automatic updates, save and wait for an idle updater. Avoid concurrent deployment changes. Schedule downtime for the full copy.
2. From the directory containing `compose.yaml` and `.env`, verify the current mount. Compare it with **System → Server updates → Deployment and recovery details**.

   ```bash
   server=$(docker compose ps -q p2pstream)
   docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}' "$server"
   ```

3. Choose a new private directory outside the deployment. Run the utility as a host administrator.

   ```bash
   python3 /path/to/scripts/server-backup.py backup /backups/p2pstream-2026-12-12
   ```

   The utility stops the updater if running and rejects pending transactions. Before stopping the server it compares the saved Compose settings and port bindings with the containers and validates the restore configuration against the journal. If the settings differ, persist shell overrides in `.env` and recreate the affected service using the intended configuration. Keep the generated override with a managed deployment. It verifies SQLite integrity, the pinned agent authority and management TLS credentials before stopping the server and again on the stopped volume. It records the database and TLS trust fingerprints, archives the mounted data and restarts the services it stopped. Use the matching release image and backup utility. The backup includes Compose inputs, the journal when present, image digests, the project name and SHA-256 checksums. Copy the completed directory off-host. Check service status after any interruption. A directory without `checksums.json` is incomplete.

The archive includes `p2pstream.db.key` for databases with encrypted credentials. Keep a separate protected copy of this key. A missing or mismatched key prevents recovery of encrypted credentials.

## Restore onto a clean host

For a local rollback, use [the dashboard recovery points](./server-updates#recovery) or [emergency restore](./server-updates#restore-when-the-server-is-offline) if the server is offline. For disaster recovery, use an empty deployment directory and a trusted backup. The utility refuses to overwrite an existing data volume or Compose project. Keep the old host offline to avoid concurrent writers and duplicate agent connections.

```bash
mkdir /srv/p2pstream-restored
cd /srv/p2pstream-restored
python3 /path/to/scripts/server-backup.py restore /backups/p2pstream-2026-12-12
docker compose config --images
```

The utility verifies the files and compares the saved configuration with the configuration that plain `docker compose` resolves in your shell. If environment variables change the project, ports or other settings, it stops before creating volumes. Unset the conflicting variables and retry. Use the same shell for startup.

The utility locates or pulls the matching images and checks that it owns each newly created volume before writing. It restores the data, repeats the database and credential checks and compares the fingerprints included with the backup. Older archives without a TLS fingerprint use their original image’s database-only check. It initializes a fresh control volume for the restored transaction, disables automatic installation and clears local recovery points and cleanup requests from the previous host. The restored Compose image is pinned to the saved digest. The dashboard keeps its saved channel, update scope, exact version pin and maintenance windows. The original backup stays intact. Review `.env`, paths and host ports before starting. Keep the generated override in place.

```bash
docker compose up -d
docker compose ps
```

If restore fails, inspect the error and any partial files or volume before trying again. Never start a partially restored database. Verify the deployment before enabling automatic updates.

## Other installations

For a binary installation, stop the server, archive the entire configured data directory with ownership and permissions, and save the exact binary and environment. Include SQLite WAL and shared-memory files, certificates, ACME and cache state. Restore into an empty directory with the matching binary and configuration. If SQLite lives outside the data directory, back up the database, its WAL and shared-memory files and its matching `.key` file separately. Restore the key with mode `0600` and the server’s file ownership before startup.

For custom Compose deployments, also preserve the actual volume mapping, image digests, ordered Compose files and environment. Save local-only images with `docker image save` if they cannot be pulled by digest.

## Verification

After restore:

1. Open management and confirm **Overview** loads.
2. Under **Proxy → Listeners**, confirm the expected public listeners are running.
3. Under **TLS**, confirm certificate mappings are ready.
4. Under **Agents → Fleet**, confirm enabled agents reconnect.
5. Send a test request through each important public hostname.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Agents fail TLS after restore | Restore `/data/certs/management` or update each agent with the new CA. |
| Public TLS mappings are missing | Confirm `/data/certs/` and SQLite were restored together. |
| Login state changed | Sessions are stored in SQLite and depend on the restored database. |
| Cache files missing | Cache can refill; SQLite and certs are more critical than cached bodies. |

## Next Steps

- [Upgrades](./upgrades)
- [Database reference](../reference/database)
- [Security hardening](./security-hardening)
