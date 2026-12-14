#!/usr/bin/env python3
"""Offline backup and clean-host restore for the standard Linux Compose project."""
import argparse
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import subprocess
import sys


def docker(*args):
    return subprocess.check_output(["docker", *args], text=True).strip()


def compose(*args):
    return docker("compose", *args)


def container_digest(info):
    ref = info["Config"]["Image"]
    if re.fullmatch(r"ghcr\.io/kirari04/p2pstream@sha256:[0-9a-f]{64}", ref):
        return ref
    return digest(info["Image"])


def digest(image):
    refs = json.loads(docker("image", "inspect", "-f", "{{json .RepoDigests}}", image))
    for ref in refs or []:
        if ref.startswith("ghcr.io/kirari04/p2pstream@sha256:"):
            return ref
    raise SystemExit("A published GHCR image is required")


def checksum(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def check_data(image, volume, *, with_tls=True):
    # The image's service user must be able to read SQLite and load the
    # authority key with the exact ownership and permissions used at startup.
    try:
        identity = docker("run", "--rm", "--pull", "never", "--network", "none", "--read-only",
                          "--mount", "source=" + volume + ",target=/data,readonly,volume-nocopy",
                          "--entrypoint", "/app/p2pstream", image, "server-check-data",
                          *(["--with-tls"] if with_tls else []))
        parts = identity.split(":")
        if len(parts) == (2 if with_tls else 1) and all(
                len(part) == 64 and len(bytes.fromhex(part)) == 32 for part in parts):
            return parts
    except (subprocess.CalledProcessError, ValueError):
        pass
    raise SystemExit("Server database or credential verification failed. Check the volume and release image")


@contextmanager
def claim_volumes(image, volumes):
    # Docker accepts create on an existing name without changing its labels.
    # Pin all names with a read-only container before verifying the per-restore
    # claim, so none can be removed and recreated between inspection and use.
    claim = secrets.token_hex(16)
    mounts = []
    attempted = []
    guard = None
    published = False

    def owns(name):
        return docker("volume", "inspect", "-f", '{{index .Labels "p2pstream.restore"}}', name) == claim

    try:
        for i, (name, labels) in enumerate(volumes.items()):
            attempted.append(name)
            docker("volume", "create", *labels, "--label", "p2pstream.restore=" + claim, name)
            target = "/data" if i == 0 else "/control"
            mounts.extend(["--mount", "source=" + name + ",target=" + target + ",readonly,volume-nocopy"])
        guard = docker("create", "--pull", "never", "--network", "none", *mounts, image)
        for name in volumes:
            if not owns(name):
                raise SystemExit("Refusing to overwrite a volume claimed by another process: " + name)
        yield
        published = True
    finally:
        if guard:
            try:
                docker("rm", guard)
            except (OSError, subprocess.CalledProcessError) as exc:
                print(f"Warning: remove restore guard {guard} manually ({exc})", file=sys.stderr)
        if not published:
            for name in reversed(attempted):
                try:
                    if owns(name):
                        docker("volume", "rm", name)
                    else:
                        print(f"Preserved volume {name} owned by another process", file=sys.stderr)
                except (OSError, subprocess.CalledProcessError) as exc:
                    print(f"Warning: check remaining restore volume {name} ({exc})", file=sys.stderr)


@contextmanager
def restore_files():
    # Keep descriptors open so replacements cannot reuse a tracked inode.
    created = []
    directory = Path(".server-updates")
    owned_directory = None

    def write(path, data):
        nonlocal owned_directory
        path = Path(path)
        if path.parent == directory:
            directory.mkdir(mode=0o700)
            owned_directory = directory.stat()
        stream = path.open("xb", buffering=0)
        # Track the exact prefix written if the filesystem fills mid-write.
        written = 0
        try:
            while written < len(data):
                count = stream.write(memoryview(data)[written:])
                if not count:
                    raise OSError(f"Short write restoring {path}")
                written += count
        finally:
            created.append((path, stream, data[:written]))

    try:
        yield write
    except BaseException:
        for path, stream, data in reversed(created):
            try:
                if os.path.samestat(path.lstat(), os.fstat(stream.fileno())) and path.read_bytes() == data:
                    path.unlink()
                else:
                    print(f"Preserved changed restore file {path}", file=sys.stderr)
            except FileNotFoundError:
                pass
            except OSError as exc:
                print(f"Warning: check remaining restore file {path} ({exc})", file=sys.stderr)
        if owned_directory:
            try:
                if os.path.samestat(directory.lstat(), owned_directory):
                    directory.rmdir()
            except OSError as exc:
                print(f"Warning: check remaining restore directory {directory} ({exc})", file=sys.stderr)
        raise
    finally:
        for path, stream, _ in created:
            try:
                stream.close()
            except OSError as exc:
                print(f"Warning: check restore file {path} ({exc})", file=sys.stderr)


def saved_config(folder, meta, *args, pinned=False):
    # Compose gives shell variables precedence over .env. Evaluate only the
    # files we actually archived, including when called in the original shell.
    env = {k: v for k, v in os.environ.items()
           if k.startswith("DOCKER_") or k in ("PATH", "HOME", "XDG_RUNTIME_DIR", "SSH_AUTH_SOCK")}
    env["COMPOSE_PROJECT_NAME"] = meta["project"]
    if pinned:
        env["P2PSTREAM_IMAGE"] = meta["server"]
    dotenv = folder / ".env"
    cmd = ["docker", "compose", "--project-directory", Path.cwd(),
           "--env-file", dotenv if dotenv.exists() else os.devnull, "-f", folder / "compose.yaml"]
    override = folder / "compose.override.yaml"
    if override.exists():
        cmd.extend(["-f", override])
    return subprocess.check_output([*cmd, "config", *args], env=env, text=True).strip()


def bindings(service):
    return sorted([str(p["target"]) + "/" + p.get("protocol", "tcp"),
                   p.get("host_ip", ""), str(p.get("published") or "")]
                  for p in service.get("ports", []))


def validate_model(folder, meta, journal):
    active = journal.get("Active", {})
    if journal.get("Schema", 0) not in (0, 1, 2):
        raise SystemExit("Unsupported updater journal version")
    if journal and (not active or not isinstance(journal.get("Policy"), dict)):
        raise SystemExit("Incomplete updater journal")
    if journal.get("Pending") or journal.get("Handoff") or journal.get("CommitPhase"):
        raise SystemExit("Wait for updater recovery to finish")
    override = (folder / "compose.override.yaml").exists()
    if (override and not active) or (not override and (
            active.get("Transaction") or active.get("UpdaterImage") or
            meta["volume"].startswith("p2pstream-update-"))):
        raise SystemExit("Missing updater journal or managed Compose override")
    model = json.loads(saved_config(folder, meta, "--format", "json", pinned=True))
    service = model["services"]["p2pstream"]
    updater = model["services"].get("server-updater")
    mounts = [m for m in service["volumes"] if m["target"] == "/data"]
    if len(mounts) != 1:
        raise SystemExit("Expected one server data volume")
    data = mounts[0]
    transaction = service.get("environment", {}).get("P2PSTREAM_UPDATE_TRANSACTION") or ""
    if (model["name"] != meta["project"] or data["type"] != "volume" or data.get("read_only") or
            model["volumes"][data["source"]]["name"] != meta["volume"] or service["image"] != meta["server"] or
            (updater and updater["image"] != meta["updater"]) or
            ("ports" in meta and bindings(service) != meta["ports"]) or
            (journal and (active.get("Volume") != meta["volume"] or active.get("Image") != meta["server"])) or
            (active.get("UpdaterImage") and active["UpdaterImage"] != meta["updater"]) or
            transaction != active.get("Transaction", "") or (transaction and transaction != meta["volume"])):
        raise SystemExit("Restored Compose model does not match backup")
    if transaction or updater:
        for svc in [service] + ([updater] if updater else []):
            mounts = [m for m in svc["volumes"] if m["target"] == "/run/p2pstream-updates"]
            if (len(mounts) != 1 or mounts[0]["type"] != "volume" or
                    mounts[0].get("read_only", False) != (svc is service) or
                    model["volumes"][mounts[0]["source"]]["name"] != meta["project"] + "_updater-control"):
                raise SystemExit("Cannot safely initialize the restored update gate")
    return data["source"], transaction


def matches_updater_hash(service, expected, actual, host_version, container_version):
    # A handoff can replace a Compose 2 container with one created by the
    # bundled Compose 5. Only accept the two encodings of the same model.
    versions = (host_version.split(".")[0], container_version.split(".")[0])
    if versions not in (("2", "5"), ("5", "2")):
        return False
    model = {k: service[k] for k in sorted(service) if k not in ("depends_on", "scale")}

    def digest_model():
        raw = json.dumps(model, ensure_ascii=False, separators=(",", ":"))
        # Match Go's encoding/json HTML and line separator escaping.
        for char in "<>&\u2028\u2029":
            raw = raw.replace(char, f"\\u{ord(char):04x}")
        return hashlib.sha256(raw.encode()).hexdigest()

    if digest_model() != expected:
        return False
    model["volumes"] = [dict(m) for m in service.get("volumes", [])]
    for mount in model["volumes"]:
        if "bind" not in mount:
            continue
        if mount["bind"] == {}:
            mount["bind"] = {"create_host_path": versions[0] == "5"}
        elif mount["bind"] == {"create_host_path": versions[0] == "2"}:
            mount["bind"] = {}
        else:
            return False
    return digest_model() == actual


def check_running(folder, meta, info, updater):
    services = {"p2pstream": info}
    if updater:
        services["server-updater"], = json.loads(docker("inspect", updater))
    model = json.loads(saved_config(folder, meta, "--format", "json"))
    for name, container in services.items():
        labels = container["Config"]["Labels"]
        expected = saved_config(folder, meta, "--hash", name).removeprefix(name + " ")
        actual = labels["com.docker.compose.config-hash"]
        matches = expected == actual
        if not matches and name == "server-updater":
            matches = matches_updater_hash(model["services"][name], expected, actual,
                                           compose("version", "--short"), labels.get("com.docker.compose.version", ""))
        if labels["com.docker.compose.project"] != meta["project"] or not matches:
            raise SystemExit("Compose settings differ. Persist shell settings in .env and recreate before backup")
        if "server-updater" in model["services"]:
            control = [m for m in container["Mounts"] if m["Destination"] == "/run/p2pstream-updates"]
            if (len(control) != 1 or control[0].get("Name") != meta["project"] + "_updater-control" or
                    control[0]["RW"] != (name == "server-updater")):
                raise SystemExit("Running control volume differs from the saved deployment")
    actual = info["HostConfig"]["PortBindings"] or {}
    meta["ports"] = sorted([target, p["HostIp"], p["HostPort"]]
                           for target, ports in actual.items() for p in ports or [])
    if bindings(model["services"]["p2pstream"]) != meta["ports"]:
        raise SystemExit("Saved Compose port bindings differ from the running server")


def backup(folder):
    folder.mkdir(mode=0o700)
    server = compose("ps", "-q", "p2pstream")
    updater = compose("ps", "-q", "server-updater") if "server-updater" in compose("config", "--services").splitlines() else ""
    if not server:
        raise SystemExit("Start the server before making a backup")
    if updater:
        compose("stop", "server-updater")
    try:
        state = Path(".server-updates/state.json")
        journal = json.loads(state.read_text()) if state.exists() else {}
        if compose("ps", "-q", "p2pstream") != server:
            raise SystemExit("Server changed during backup preparation")
        info, = json.loads(docker("inspect", server))
        volume, = [m["Name"] for m in info["Mounts"]
                   if m["Destination"] == "/data" and m["Type"] == "volume"]
        docker("volume", "inspect", volume)
        image = container_digest(info)
        active = journal.get("Active", {})
        version = info["Config"]["Labels"].get("org.opencontainers.image.version")
        if journal and (active.get("Volume") != volume or
                        active.get("Version", version) != version or
                        docker("image", "inspect", "-f", "{{.Id}}", active["Image"]) != info["Image"]):
            raise SystemExit("Journal and running deployment differ")
        project = info["Config"]["Labels"]["com.docker.compose.project"]
        metadata = dict(volume=volume, server=active.get("Image", image),
                        updater=active.get("UpdaterImage") or image, project=project)
        if updater:
            updater_info, = json.loads(docker("inspect", updater))
            metadata["updater"] = container_digest(updater_info)
        for name in ("compose.yaml", ".env", "compose.override.yaml"):
            if Path(name).exists():
                shutil.copyfile(name, folder / name)
        if journal:
            shutil.copyfile(state, folder / "state.json")
        check_running(folder, metadata, info, updater)
        validate_model(folder, metadata, journal)
        # A restart could regenerate missing credentials. Inspect the live
        # volume first, then fingerprint the exact stopped snapshot below.
        check_data(metadata["updater"], volume)
        compose("stop", "p2pstream")
        try:
            metadata["database_identity"], metadata["tls_identity"] = check_data(metadata["updater"], volume)
            (folder / "deployment.json").write_text(json.dumps(metadata))
            with (folder / "data.tar.gz").open("xb") as out:
                subprocess.run(["docker", "run", "--rm", "--network", "none", "--user", "0",
                                "--volumes-from", server + ":ro", "--entrypoint", "/bin/sh",
                                info["Image"], "-ec", "cd /data && tar czf - ."],
                               stdout=out, check=True)
        finally:
            compose("start", "p2pstream")
    finally:
        if updater:
            compose("start", "server-updater")
    files = {f.name: checksum(f) for f in folder.iterdir()}
    (folder / "checksums.json").write_text(json.dumps(files))
    print("Saved", volume, "to", folder)


def restore(folder):
    if any(Path.cwd().iterdir()):
        raise SystemExit("Use an empty deployment directory on a clean host")
    files = json.loads((folder / "checksums.json").read_text())
    required = {"compose.yaml", "deployment.json", "data.tar.gz"}
    if not required <= files.keys() or files != {
            f.name: checksum(f) for f in folder.iterdir() if f.name != "checksums.json"}:
        raise SystemExit("Backup verification failed")
    meta = json.loads((folder / "deployment.json").read_text())
    volume = meta["volume"]
    if docker("ps", "-aq", "--filter", "label=com.docker.compose.project=" + meta["project"]):
        raise SystemExit("Compose project already exists")
    if volume in docker("volume", "ls", "-q").splitlines():
        raise SystemExit("Refusing to overwrite an existing data volume")
    journal = json.loads((folder / "state.json").read_text()) if "state.json" in files else {}
    source, transaction = validate_model(folder, meta, journal)
    control = meta["project"] + "_updater-control"
    if control in docker("volume", "ls", "-q").splitlines():
        raise SystemExit("Refusing to overwrite an existing control volume")
    # Resolve exactly what a subsequent plain docker compose up would use.
    # This includes shell overrides and Compose's implicit file discovery.
    with restore_files() as write:
        write("compose.yaml", (folder / "compose.yaml").read_bytes())
        env = (folder / ".env").read_text() if ".env" in files else ""
        write(".env", (env + "\nCOMPOSE_PROJECT_NAME=" + meta["project"] + "\nP2PSTREAM_IMAGE=" + meta["server"] + "\n").encode())
        if "compose.override.yaml" in files:
            write("compose.override.yaml", (folder / "compose.override.yaml").read_bytes())
        expected = json.loads(saved_config(Path.cwd(), meta, "--format", "json", pinned=True))
        if json.loads(compose("config", "--format", "json")) != expected:
            raise SystemExit("Shell settings change the restored Compose configuration. Unset conflicting variables and retry")
        for image in {meta["server"], meta["updater"]}:
            try:
                docker("image", "inspect", image)
            except subprocess.CalledProcessError:
                docker("pull", image)
        if "state.json" in files:
            journal.update(Backups=[], Cleanup=[], RetryAt="", Available="")
            for key in ("ManagedImages", "StagedImage"):
                journal.pop(key, None)
            journal["Policy"]["enabled"] = False
            # Without a managed override the restored .env now names the digest.
            # Record that exact reference so discovery preserves the saved policy.
            if "compose.override.yaml" not in files:
                journal["Active"]["Reference"] = meta["server"]
            journal.update(Checked="", Status="Restored from backup. Automatic updates off")
        validate_model(Path.cwd(), meta, journal)
        labels = ["--label", "p2pstream.server-updater=true"] if volume.startswith("p2pstream-update-") else [
            "--label", "com.docker.compose.project=" + meta["project"], "--label", "com.docker.compose.volume=" + source]
        volumes = {volume: labels}
        if transaction:
            volumes[control] = ["--label", "com.docker.compose.project=" + meta["project"],
                                "--label", "com.docker.compose.volume=updater-control"]
        with claim_volumes(meta["server"], volumes):
            with (folder / "data.tar.gz").open("rb") as archive:
                subprocess.run(["docker", "run", "--rm", "-i", "--network", "none", "--user", "0",
                                "--mount", "source=" + volume + ",target=/data", "--entrypoint", "/bin/sh",
                                meta["server"], "-ec", "cd /data && tar xzf -"],
                               stdin=archive, check=True)
            # Older archives use the original image's database-only checker.
            identity = check_data(meta["updater"], volume, with_tls="tls_identity" in meta)
            if "database_identity" in meta and identity[0] != meta["database_identity"]:
                raise SystemExit("Restored database does not match the saved backup")
            if "tls_identity" in meta and identity[1] != meta["tls_identity"]:
                raise SystemExit("Restored management TLS trust does not match the saved backup")
            # A journal lets the updater reopen the gate on startup. Publish it
            # only after the restored volume has passed all checks.
            if "state.json" in files:
                write(".server-updates/state.json", json.dumps(journal).encode())
            if transaction:
                # Even with a disabled updater, publish only a verified transaction.
                docker("run", "--rm", "--network", "none", "--user", "0", "--tmpfs", "/data",
                       "--mount", "source=" + control + ",target=/control", "--entrypoint", "/bin/sh",
                       meta["server"], "-ec", 'umask 022 && printf %s "$1" > /control/committed', "restore", transaction)
    print("Restored", volume, "with automatic updates off. Review .env and run docker compose up -d")


if __name__ == "__main__":
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["backup", "restore"])
    parser.add_argument("folder", type=Path)
    args = parser.parse_args()
    (backup if args.action == "backup" else restore)(args.folder.resolve())
