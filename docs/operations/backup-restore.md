# Backup and Restore

Back up the full `CONFIG_DIR` and the matching deployment. The standard Compose server starts on `p2pstream-data`. A managed update switches to a new volume. **Always use the volume mounted at `/data` on the active server.** Local recovery points depend on the same host and Docker storage.

For managed agent updates, restore the database, `agent-update-management-authority.json` and the matching catalog state together. Stable uses `agent-update-catalog-state.json` and staging uses `agent-update-catalog-state-staging.json`. Back up any external `AGENT_UPDATE_AUTHORITY_KEY_FILE` separately.

## Back up a Compose server

For an older release without `server-check-data --with-tls` or an existing stopped-volume archive, follow [Manual backup and restore](#manual-backup-and-restore) before upgrading.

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

If verification fails, the utility removes the unchanged files and claimed volumes from this attempt. Review cleanup warnings before retrying in an empty directory. If the restore succeeded but guard removal failed, remove the named guard with `docker rm` and keep the restored deployment. Never start a partially restored database. Verify the deployment before enabling automatic updates.

## Manual backup and restore

Use this procedure for older Compose installations without the managed updater. Keep the original host offline during recovery. Run Compose from the deployment directory with the same project name, ordered `-f` files, `--env-file` options and volume mapping throughout.

1. Before upgrading, save `compose.yaml`, all overrides, `.env` and any other deployment inputs in a private backup directory. Identify the running server, its active data mount and its exact image.

   ```bash
   server=$(docker compose ps -q p2pstream)
   docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}' "$server"
   docker image inspect -f '{{json .RepoDigests}}' "$(docker inspect -f '{{.Image}}' "$server")"
   ```

   Record the matching repository digest. If unavailable, tag the running image ID with a unique local tag and retain it with `docker image save`. A floating tag can change before restore.

2. Stop other writers. The following commands stop the server, archive the entire mounted directory and restart the server on exit. Use a new archive path outside the deployment.

   ```bash
   (
     set -euC
     umask 077
     docker compose stop p2pstream
     trap 'docker compose start p2pstream' EXIT
     docker run --rm --network none --volumes-from "$server":ro alpine:3.24.4 tar -C /data -czf - . > /backups/p2pstream-data.tar.gz
     tar -tzf /backups/p2pstream-data.tar.gz
   )
   ```

   Check for errors and confirm the server restarted. Verify that the archive contains `p2pstream.db`, any SQLite sidecars, the database key if present and `certs/` at its root. Keep an encrypted off-host copy.

3. To restore this or an earlier full-volume archive, use a clean host with no existing project or data volume. Verify the archive with `tar -tzf /backups/p2pstream-data.tar.gz` and restore the saved Compose inputs. Pull the saved digest or use `docker image load` for the local tag. Set the server image to that exact reference and verify it with `docker compose config --images`.

4. Create the stopped container and extract the trusted archive into its newly created data volume. Confirm the mount matches the saved mapping before extraction.

   ```bash
   docker compose create --pull never p2pstream
   server=$(docker compose ps -aq p2pstream)
   docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}' "$server"
   docker run --rm -i --network none --volumes-from "$server" alpine:3.24.4 tar -C /data -xzf - < /backups/p2pstream-data.tar.gz
   ```

   After successful extraction, run `docker compose up -d --pull never` and complete [verification](#verification) before upgrading.

## Other installations

For a binary installation, stop the server, archive the entire configured data directory with ownership and permissions, and save the exact binary and environment. Include SQLite WAL and shared-memory files, certificates, ACME and cache state. Restore into an empty directory with the matching binary and configuration. If SQLite lives outside the data directory, back up the database, its WAL and shared-memory files and its matching `.key` file separately. Restore the key with mode `0600` and the server’s file ownership before startup.

For custom Compose deployments, also preserve the actual volume mapping, image digests, ordered Compose files and environment. Save local-only images with `docker image save` if they cannot be pulled by digest.

## Verification

After restore:

1. Open management and confirm **Overview** loads.
2. Under **Proxy → Public Listeners**, confirm the expected public listeners are running.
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
