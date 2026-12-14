# Server updates

**System → Server updates** lets local administrators schedule upgrades, check releases, install immediately and restore a previous version with its data. Automatic installation starts disabled. Managed agent updates have their own [rollout controls](./managed-agent-updates).

## Start with Compose

Use the current [Compose file](https://github.com/Kirari04/p2pstream/blob/main/compose.yaml) and a matching stable or staging release with updater support. From the directory containing `compose.yaml` and `.env`, run

```bash
docker compose up -d
docker compose ps
```

Compose starts `p2pstream` and `server-updater` together. The updater discovers the running image and volume without restarting the server. No host package, systemd unit or enrollment command is needed. The first run leaves automatic installation disabled. Open **System → Server updates** to set your policy.

For existing installations, [back up](./backup-restore) first and preserve your project name, data volume and settings when adopting the new Compose file. Updating only the server image cannot add a missing service. Complete the [legacy transition](./upgrades#leave-server-updater-enrollment) first if an older updater still controls the server.

::: warning Docker access
The updater runs as root with access to the Docker socket and the deployment directory. This gives it control of the Docker host even when automatic installs are off. Use a trusted release and limit write access to the deployment directory to trusted administrators. The reverse proxy only mounts a read-only control volume. Access to the control socket permits updates and restoration of saved credentials.

To run without the updater, put `P2PSTREAM_UPDATER_REPLICAS=0` in `.env` before starting Compose. To stop an existing updater, wait for an idle service first and run `docker compose up -d` after changing the setting. Keep any generated override in place.
:::

Use local Linux Docker Engine, the standard SQLite data volume and HTTPS on container port 8081. The management listener must accept IPv4 loopback inside the container. Keep `MANAGEMENT_BIND_ADDRESS=0.0.0.0` and use the host port binding to limit external access. The socket defaults to `/var/run/docker.sock`. Set `P2PSTREAM_DOCKER_SOCKET` in `.env` if the local daemon uses a different path. Save settings in `.env` so container recreation uses the same values. External databases, custom mounts and pre-existing Compose overrides are unsupported.

The updater keeps its journal and settings in `.server-updates/` in the deployment directory. The first managed activation writes `compose.override.yaml` to pin the server and updater image digests and the active data volume. **Always use plain `docker compose` from that directory after activation.** Running only the base file with `-f compose.yaml` selects an obsolete database. When the control volume holds a newer commit, the original server refuses traffic. Do not edit the generated override, change the project name, prune images or volumes, or run a second deployment against these data volumes.

Before the first managed activation, switching between the Compose tags `latest` and `staging` also changes the default channel. Once you save a policy in the dashboard, the updater keeps your chosen channel across floating tag changes.

An exact release tag or digest in `P2PSTREAM_IMAGE` initializes the dashboard pin to the running version. Change or clear that pin explicitly to follow newer releases. Once the override exists the dashboard controls the image. Editing the original image variable cannot replace the active digest.

## Configure in the dashboard

1. Open **System → Server updates** on the local server. Choose stable or staging and the range of newer versions to accept. An exact tag such as `v1.2.3` takes precedence over the range. A pin cannot downgrade a server.
2. Select an IANA time zone, start days and one or more windows. Friday 23:00–03:00 includes early Saturday. The end is exclusive. A skipped local hour is skipped and both occurrences of a repeated hour match. Removing all windows allows updates at any time.
3. Set the minimum age since GitHub publication, download preference, number of recovery points and readiness timeout. Enable automatic updates and save. Pause and resume also require saving.
4. Use **Check for updates** to check without installing. **Update now** requires confirmation and bypasses the schedule, pause, minimum age and failed-release skip. It still checks the selected version, image and deployment. Confirmations use the settings revision shown when the dialog opened. If another administrator changes it, refresh and review the action again.

Automatic selection chooses the newest matching release old enough to install and skips a quarantined version. Manual checks still show the latest match. Every release that fails confirmed candidate readiness stays on the **Skipped releases** list across restarts. A nonzero application exit, including a panic during startup, or a confirmed unhealthy response blocks that release. Unexpected clean exits, a missing hold, an unreachable local health endpoint or failed candidate data validation get two retries. The third failure skips that release. Docker execution errors, out-of-memory kills and interrupted probes don’t count. The dashboard lists the last failure, date and attempt count for each skipped version. Use **Allow again** to clear one version after resolving the cause. This respects your schedule. A successful manual installation also clears that version. Interrupted work, storage failures and unsuccessful restores leave the release eligible for retry. Automatic failures normally delay the next attempt by 15 minutes. If the updater detects invalid active data or credentials, it turns off automatic installation until you re-enable it.

The updater checks roughly every 15 minutes and on entering a window. It polls the clock every 20 seconds and rechecks immediately before stopping. A late download waits for the next window. Work already started can finish after the window closes. Allow enough time for a complete volume copy, migrations and three consecutive readiness checks. Public requests and agent tunnels are interrupted during this work.

GitHub Releases for Kirari04/p2pstream are the trust boundary. Discovery searches up to five pages of 100 releases each. It revalidates cached pages on each check. If all 500 entries lack a published stable release, the stable channel also checks GitHub’s latest release. Pin an exact tag to look it up directly. The service validates the canonical manifest and OCI index and pulls the fixed GHCR repository by digest. This does not protect against a compromised publisher.

## Recovery

Before an installation, the updater checks the live SQLite database, agent update authority and management TLS credentials. For encrypted databases it also verifies that `p2pstream.db.key` can decrypt the saved credentials. A failed data check leaves the proxy running. Repair the active data or select a verified recovery point under **System → Server updates**. Re-enable automatic installation after checking the result.

The updater compares both running services with a private copy of the deployment settings. Activation, probes and crash recovery reuse this copy. It checks control mounts, service counts and Compose configuration hashes. If the hashes differ, persist shell overrides in `.env`, check the Compose versions and deliberately recreate the service using the intended configuration. Keep at least 32 MiB free in the deployment directory and enough Docker space for a volume copy plus 256 MiB.

1. The updater prepares the rollback override and reserves 16 MiB in the deployment directory for journal recovery and 1 MiB on the control volume for the commit marker. A 90-second reservation prevents new agent campaigns and TLS rotations during the final conflict check and shutdown.
2. It stops the server, verifies the stopped data and copies the full volume. The candidate runs on the copy with a unique transaction ID. Management and proxy requests stay blocked.
3. It compares the database and TLS trust with the source, then confirms the same container and process are still running and ready. A failed or interrupted activation restores the prior image and untouched volume.
4. It saves the new state and publishes the transaction ID on the shared control volume. The updater checks the database and listeners three times and grants write access to that specific server process. If the server restarts during verification, the new process must pass all three checks again, even if Docker keeps the same container ID. A missing control volume or stale approval keeps the candidate closed. If publishing the commit marker fails, the updater retries every five seconds. A restart resumes unfinished verification even outside a window or with automatic installation off. Preserve the control volume even if you later disable the updater.

Maintenance jobs, outbound target health checks, the background agent catalog refresh and ACME start after the write gate opens. The updater then checks the live server again. Optionally enter a public hostname to test a real HTTPS route. The check connects to container loopback port 443, validates the certificate, requests `/` and accepts 2xx or 3xx without following redirects. Choose a route that permits anonymous GET requests. This can exercise an agent-backed route but cannot verify external DNS, firewalls or every agent.

If verification fails, the updater turns off automatic installation, keeps the working updater and records a warning. Once writes resume, rolling back automatically could lose data.

- If the server process could not be verified, new processes stay blocked. Repair the server and restart the updater to repeat verification, or use [emergency restore](#restore-when-the-server-is-offline).
- If only the public route failed, the verified server keeps serving traffic. Fix the route before selecting **Retry updater**.

**Restore** checks the selected volume before stopping the server. It opens SQLite read-only and compares a fingerprint of the original migration, management authority, users and agents with the saved recovery point. It also verifies the agent update authority key against the public identity and epoch pinned in SQLite. It checks the management CA and key pair, server certificate and key, and any active rotated credentials. New recovery points also record the original TLS trust fingerprint. Renewing a leaf certificate under the same CA is supported. A missing, corrupt or mismatched database, required key or trust fingerprint stops the restore. Older recovery points without a saved fingerprint must match the active database on these records. Changes to users or agents since the backup can prevent a legacy restore.

The updater copies the chosen backup and activates its matching image. If the previous active data fails validation, the updater keeps that volume outside backup rotation. Look for **Unverified volume** in update history to find its name. This replaces live users, sessions, certificates, agent authority state and configuration with the saved versions. Later changes disappear from the active server. Verify credentials and agent trust after restoring. Automatic updates turn off after a restore. The update policy and Compose environment are separate from volume backups.

Retention is applied after successful activation. The updater records retired volumes in the journal before removing them. **Recovery points** shows outstanding cleanup. Failed removals retry every five minutes while idle and on startup, including when automatic updates are off. The updater never deletes the original `p2pstream-data` volume. The updater tracks images it downloaded by digest. It keeps the running server and updater, retained recovery points, pending recovery images and the staged download. It removes only unused, untagged downloads it owns. The dashboard size estimate includes shared layers, so removing an image may free less space than shown.

Local recovery points depend on local Docker images and storage. Continue making [independent backups](./backup-restore) of the active volume, updater state and deployment files.

## How the updater replaces itself

After a managed installation or restore passes server health checks, the server resumes traffic. If its image differs from the running updater, the updater starts a temporary container from its own working digest. This helper has Docker access and no external network. It replaces only `server-updater` with the verified server image. The server never controls Docker.

The updater validates the journal format declared by the release image before starting a managed activation and again before replacing itself. It reads known unversioned and version 1 journals and writes version 2. Automatic updater replacement requires matching journal versions so both builds can read the state during rollback. It refuses unknown fields or unsupported versions. Keep the existing journal intact if a release reports an incompatibility.

The helper allows 45 seconds for each Compose switch, leaving a separate budget for rollback. It checks the container digest and requires three consecutive responses from the same updater process on the control socket with the expected version, server, policy and revision. Settings and deployment actions are locked during verification. The dashboard may briefly lose contact with the updater. Both versions appear under **System → Server updates**.

A failed replacement restores the previous updater without reverting the healthy server or its data. The dashboard retains a warning and offers **Retry updater**. This action repeats the local and configured public health checks before retrying the currently running server image. It leaves automatic installation off if it was disabled. If that image contains a broken updater, wait for a fixed release. A later managed installation will attempt to bring the updater forward again.

The helper records progress before replacement and removes itself after committing success or rollback. If interrupted during replacement, it recovers the previous updater on restart. A running updater checks every 20 seconds for a missing or stopped helper. It restarts a stalled helper after twice the readiness timeout plus two minutes. The helper makes at most three attempts to restore the previous updater. A running controller stops an unresolved replacement after three watchdog intervals. When repair is required, the dashboard still allows policy edits but pauses deployments until you resolve the cause and select **Retry updater**. A committed server update can finish this recovery outside the maintenance window.

## Troubleshooting

If the dashboard is offline, inspect both services from the deployment directory.

```bash
docker compose ps -a
docker compose logs --tail=100 server-updater p2pstream
docker compose exec server-updater /app/p2pstream-server-updater status
```

Correct storage, Docker socket or image availability problems and run `docker compose restart server-updater` to retry interrupted recovery. Never delete the hold marker or pending state to bypass recovery.

### Missing Compose override

If `compose.override.yaml` disappears, restart the updater. It recreates the missing file only when the journal, commit marker and managed data volume agree. It never replaces an edited file during this check. If the running deployment differs, automatic installation stays off. Inspect the updater status and verify the restored override points to the committed volume. Run `docker compose up -d` from the deployment directory to apply the verified configuration, then restart the updater to recheck health. If the files disagree, recover the matching deployment from an independent backup.

### Updater replacement

During replacement, look for a temporary container named `p2pstream-replace-…` using `docker ps -a --filter label=p2pstream.updater.helper`. Inspect its logs if recovery keeps retrying. Keep the previous image, deployment files and control volume available until recovery completes. Avoid running a concurrent Compose update.

### Restore when the server is offline

If an emergency restore fails and the previous server was awaiting verification, the updater starts it with writes blocked and repeats the process checks. If rollback restores the previous image and volume but its health check fails, the updater records **Recovery required** and turns off automatic updates. It keeps the emergency restore command available. If you repair the server directly, restart the updater once the server is healthy. Automatic updates stay off until you enable them again.

Use the dashboard whenever it is available and allows recovery. If the server is stopped or unhealthy and the updater is running, a Docker administrator can restore a local recovery point. Keep the existing server container, its image and both data volumes. Inspect the `status` output above and choose the exact `Saved` timestamp from `Backups`.

**This replaces all live server data, including credentials, with the selected snapshot.** Check for outstanding agent updates or TLS changes first. The command can proceed when the server cannot report their status. Replace `SAVED_TIMESTAMP` and run

```bash
docker compose exec server-updater /app/p2pstream-server-updater restore SAVED_TIMESTAMP --confirm
```

This command uses a private socket inside the updater. It verifies Compose settings, image and volume identities and tests a new copy before admitting writes. The previous data becomes a recovery point if it passes validation. If validation fails, the updater keeps the damaged volume outside normal rotation and records its name in **Update history**. Existing recovery points remain available. Inspect the damaged volume before deciding whether to remove it.

The confirmed command can recover a stopped server even when updater repair is pending. It first checks that no replacement or other transaction is active. Automatic updates turn off and the working updater stays in place. If the versions differ, use **Retry updater** once the server is healthy. A committed restore with a health warning exits successfully because the restored data is already active. The command waits up to two hours. If it times out or loses its connection, the updater can still finish recovery. Inspect `status` before retrying.

### Recover an offline updater

If the helper and updater are both offline, fix Docker or storage errors first. As a host administrator, confirm that the journal reports an unfinished replacement or required repair, no helper is running and `.server-updates/repair.yaml` belongs to this deployment. The updater saves that file before replacement with the previous working updater digest. From the deployment directory run

```bash
docker compose -f compose.yaml -f .server-updates/repair.yaml up -d --no-deps server-updater
```

This starts only the updater. Check its logs and the dashboard for the result. Resume normal operations with plain `docker compose`. Never use the repair file to recreate the server.
