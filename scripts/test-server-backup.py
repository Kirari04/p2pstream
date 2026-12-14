"""Exercise the backup utility on a disposable external volume."""
from contextlib import redirect_stderr
import hashlib
import io
import json
import os
from pathlib import Path
import runpy
import subprocess
import tarfile
import time
import sys
import tempfile
import uuid

tool = Path(__file__).with_name("server-backup.py").resolve()
project = "backuptest" + uuid.uuid4().hex
os.environ["COMPOSE_PROJECT_NAME"] = project
volume = "p2pstream-update-" + uuid.uuid4().hex


def run(*args):
    return subprocess.check_output(args, text=True).strip()


def test_updater_hash_compatibility():
    matches = runpy.run_path(str(tool))["matches_updater_hash"]
    # Include Go JSON escaping in the mount path. The host can be on either
    # side of the version change after an updater handoff.
    v2 = "0f74a4a810e664ac30b296c542cbc3b341c7105c613012524d59eafa068b0bed"
    v5 = "2b2915175c4a34b78f59b875a462650f59c1a40e76daa7b93a2e0a060631423e"
    for version, peer, expected, actual in [("2.38.2", "5.8.1", v2, v5), ("5.8.1", "2.38.2", v5, v2)]:
        legacy = version.startswith("2.")
        service = dict(scale=1, command=None, entrypoint=None, image="updater:test", networks={"default": None},
                       volumes=[dict(type="bind", source="/var/run/docker.sock", target="/var/run/docker.sock",
                                     bind={} if legacy else {"create_host_path": False}),
                                dict(type="bind", source="/srv/p2p&stream", target="/deployment",
                                     bind={"create_host_path": True} if legacy else {}),
                                dict(type="volume", source="updater-control", target="/run/p2pstream-updates", volume={})])
        assert matches(service, expected, actual, version, peer)
        assert not matches(service, expected, actual, version, version)
        assert not matches(service, expected, "0" * 64, version, peer)
        service["volumes"][1]["source"] = "/srv/other"
        assert not matches(service, expected, actual, version, peer)


def test_backup_digest_and_cleanup():
    api = runpy.run_path(str(tool))
    claim = None
    removed = []
    first = "ghcr.io/kirari04/p2pstream@sha256:" + "a" * 64
    pinned = "ghcr.io/kirari04/p2pstream@sha256:" + "b" * 64

    def fake(*args):
        nonlocal claim
        if args[:2] == ("image", "inspect"):
            return json.dumps([first, pinned])
        if args[:2] == ("volume", "create"):
            claim = args[-2].split("=")[1]
        elif args[:2] == ("volume", "inspect"):
            return claim
        elif args[:2] == ("volume", "rm"):
            removed.append(args[-1])
        elif args[0] == "create":
            return "restore-guard"
        elif args == ("rm", "restore-guard"):
            raise subprocess.CalledProcessError(1, args)
        else:
            raise AssertionError(args)

    api["container_digest"].__globals__["docker"] = fake
    for ref, expected in [(pinned, pinned), ("latest", first)]:
        assert api["container_digest"]({"Config": {"Image": ref}, "Image": "local"}) == expected
    for fail in (False, True):
        with redirect_stderr(io.StringIO()) as warnings:
            try:
                with api["claim_volumes"](pinned, {"data": []}):
                    if fail:
                        raise SystemExit("verification failed")
            except SystemExit as exc:
                assert fail and str(exc) == "verification failed"
            else:
                assert not fail
        assert "remove restore guard restore-guard" in warnings.getvalue()
        assert removed == (["data"] if fail else [])

    with tempfile.TemporaryDirectory() as temp:
        path = Path(temp) / ".env"
        with redirect_stderr(io.StringIO()) as warnings:
            try:
                with api["restore_files"]() as write:
                    write(path, b"saved")
                    path.write_bytes(b"edited")
                    raise SystemExit("interrupted")
            except SystemExit as exc:
                assert str(exc) == "interrupted"
        assert path.read_bytes() == b"edited"
        assert "Preserved changed restore file" in warnings.getvalue()


test_backup_digest_and_cleanup()
test_updater_hash_compatibility()


image = run("docker", "image", "inspect", "-f", "{{index .RepoDigests 0}}",
            os.environ["P2PSTREAM_UPDATER_TEST_IMAGE"])
with tempfile.TemporaryDirectory() as temp:
    root = Path(temp)
    os.chdir(root)
    Path("compose.yaml").write_text(f"""services:
  p2pstream:
    image: {image}
    ports: ["${{BIND_IP:-}}::8081"]
    user: '0'
    stop_grace_period: 1s
    command: ['sleep', '120']
    volumes: [base:/data]
  server-updater:
    image: {image}
    stop_grace_period: 1s
    command: ['sleep', '120']
    volumes: [.:/deployment, updater-control:/run/p2pstream-updates]
volumes:
  base:
  updater-control:
""")
    Path("compose.override.yaml").write_text(f"""services:
  p2pstream:
    environment:
      P2PSTREAM_UPDATE_TRANSACTION: {volume}
    volumes: [active:/data, updater-control:/run/p2pstream-updates:ro]
volumes:
  active:
    name: {volume}
    external: true
""")
    Path(".server-updates").mkdir()
    journal = dict(Schema=2, Active=dict(Image=image, Volume=volume, Transaction=volume), Cleanup=["stale"],
                   Backups=[{}], Policy=dict(enabled=True), ManagedImages={"stale": {}}, StagedImage="stale")
    Path(".server-updates/state.json").write_text(json.dumps(journal))
    run("docker", "volume", "create", volume)
    try:
        try:
            os.environ["BIND_IP"] = "127.0.0.1"
            run("docker", "compose", "up", "-d", "--pull", "never")
            run("docker", "compose", "exec", "-T", "p2pstream", "sh", "-ec", "echo current >/data/p2pstream.db")
            server = run("docker", "compose", "ps", "-q", "p2pstream")
            started = run("docker", "inspect", "-f", "{{.State.StartedAt}}", server)

            def reject(name):
                result = subprocess.run([sys.executable, tool, "backup", root / name], capture_output=True)
                assert result.returncode and not (root / name / "checksums.json").exists(), result
                assert run("docker", "inspect", "-f", "{{.State.StartedAt}}", server) == started
                return result.stderr

            assert b"Persist shell settings" in reject("transient")
            del os.environ["BIND_IP"]
            assert b"Persist shell settings" in reject("unset")
            Path(".env").write_text("BIND_IP=127.0.0.1\n")
            Path("compose.override.yaml").rename("missing")
            reject("no-override")
            Path("missing").rename("compose.override.yaml")
            journal["Active"]["Transaction"] = "other"
            Path(".server-updates/state.json").write_text(json.dumps(journal))
            assert b"does not match" in reject("wrong-gate")
            journal["Active"]["Transaction"] = volume
            Path(".server-updates/state.json").write_text(json.dumps(journal))
            refused = subprocess.run([sys.executable, tool, "backup", root / "corrupt"], capture_output=True)
            assert b"credential verification failed" in refused.stderr, refused
            assert not (root / "corrupt" / "checksums.json").exists()
            assert run("docker", "inspect", "-f", "{{.State.StartedAt}}", server) == started
            # Initialize the fixture with real migrations and a pinned authority.
            run("docker", "compose", "exec", "-T", "p2pstream", "rm", "/data/p2pstream.db")
            seed = run("docker", "run", "-d", "--network", "none", "-v", volume + ":/data", image)
            try:
                for _ in range(40):
                    probe = subprocess.run(["docker", "exec", seed, "/app/p2pstream", "server-health"], capture_output=True)
                    if probe.returncode == 0:
                        break
                    time.sleep(0.5)
                else:
                    raise AssertionError("database fixture did not start")
                run("docker", "stop", seed)
            finally:
                run("docker", "rm", "-f", seed)
            run(sys.executable, tool, "backup", root / "backup")
        finally:
            run("docker", "compose", "down", "-v")
        Path("restored").mkdir()
        os.chdir("restored")
        refused = subprocess.run([sys.executable, tool, "restore", root / "backup"], capture_output=True)
        assert b"Refusing to overwrite" in refused.stderr
        run("docker", "volume", "rm", volume)
        metadata = root / "backup" / "deployment.json"
        original = metadata.read_bytes()
        metadata.write_bytes(original + b" ")
        refused = subprocess.run([sys.executable, tool, "restore", root / "backup"], capture_output=True)
        assert b"Backup verification failed" in refused.stderr
        assert volume not in run("docker", "volume", "ls", "-q").splitlines()
        metadata.write_bytes(original)
        del os.environ["COMPOSE_PROJECT_NAME"]
        for key, value in (("BIND_IP", "0.0.0.0"), ("COMPOSE_PROJECT_NAME", "other")):
            os.environ[key] = value
            refused = subprocess.run([sys.executable, tool, "restore", root / "backup"], capture_output=True)
            assert b"Shell settings change" in refused.stderr, refused
            assert not any(Path.cwd().iterdir())
            assert volume not in run("docker", "volume", "ls", "-q").splitlines()
            del os.environ[key]
        control = project + "_updater-control"
        # Simulate another deployment acquiring either name during image pulls.
        for competing in (volume, control):
            attempt = root / ("race-" + competing)
            attempt.mkdir()
            os.chdir(attempt)
            restore = runpy.run_path(str(tool))["restore"]
            real = restore.__globals__["docker"]

            def race(*args):
                if args[:2] == ("volume", "create") and args[-1] == competing:
                    real("volume", "create", "--label", "fixture=other", competing)
                    real("run", "--rm", "--network", "none", "--user", "0", "-v", competing + ":/data",
                         image, "sh", "-ec", "echo other >/data/p2pstream.db && echo other >/data/committed")
                return real(*args)

            restore.__globals__["docker"] = race
            try:
                restore(root / "backup")
                raise AssertionError("accepted competing volume")
            except SystemExit as exc:
                assert "claimed by another process" in str(exc), exc
            assert not Path(".server-updates/state.json").exists()
            for name in ("p2pstream.db", "committed"):
                assert run("docker", "run", "--rm", "-v", competing + ":/data:ro", image, "cat", "/data/" + name) == "other"
            assert not any(Path.cwd().iterdir())
            assert set(run("docker", "volume", "ls", "-q").splitlines()) & {volume, control} == {competing}
            run("docker", "volume", "rm", competing)

        # A checksum-valid archive can still contain an unreadable database.
        invalid = root / "invalid"
        invalid.mkdir()
        os.chdir(invalid)
        archive = root / "backup" / "data.tar.gz"
        saved = archive.read_bytes()
        checksums = root / "backup" / "checksums.json"
        hashes = checksums.read_bytes()
        with tarfile.open(archive, "w:gz") as out:
            bad = tarfile.TarInfo("p2pstream.db")
            bad.size = 3
            out.addfile(bad, io.BytesIO(b"bad"))
        checksums.write_text(json.dumps({**json.loads(hashes), archive.name: hashlib.sha256(archive.read_bytes()).hexdigest()}))
        refused = subprocess.run([sys.executable, tool, "restore", root / "backup"], capture_output=True)
        assert b"credential verification failed" in refused.stderr, refused
        assert not Path(".server-updates/state.json").exists()
        assert not any(Path.cwd().iterdir())
        assert not set(run("docker", "volume", "ls", "-q").splitlines()) & {volume, control}
        archive.write_bytes(saved)
        mismatch = root / "mismatch"
        mismatch.mkdir()
        os.chdir(mismatch)
        metadata.write_text(json.dumps({**json.loads(original), "database_identity": "0" * 64}))
        checksums.write_text(json.dumps({**json.loads(hashes), metadata.name: hashlib.sha256(metadata.read_bytes()).hexdigest()}))
        refused = subprocess.run([sys.executable, tool, "restore", root / "backup"], capture_output=True)
        assert b"does not match the saved backup" in refused.stderr, refused
        assert not Path(".server-updates/state.json").exists()
        assert not any(Path.cwd().iterdir())
        assert not set(run("docker", "volume", "ls", "-q").splitlines()) & {volume, control}
        metadata.write_bytes(original)
        checksums.write_bytes(hashes)
        bad_tls = root / "bad-tls"
        bad_tls.mkdir()
        os.chdir(bad_tls)
        assert len(json.loads(original)["tls_identity"]) == 64
        metadata.write_text(json.dumps({**json.loads(original), "tls_identity": "0" * 64}))
        checksums.write_text(json.dumps({**json.loads(hashes), metadata.name: hashlib.sha256(metadata.read_bytes()).hexdigest()}))
        refused = subprocess.run([sys.executable, tool, "restore", root / "backup"], capture_output=True)
        assert b"TLS trust does not match" in refused.stderr, refused
        assert not Path(".server-updates/state.json").exists()
        assert not any(Path.cwd().iterdir())
        assert not set(run("docker", "volume", "ls", "-q").splitlines()) & {volume, control}
        metadata.write_bytes(original)
        checksums.write_bytes(hashes)
        # Retry in the very same directory after correcting the backup.
        run(sys.executable, tool, "restore", root / "backup")
        model = json.loads(run("docker", "compose", "config", "--format", "json"))
        assert model["services"]["p2pstream"]["ports"][0]["host_ip"] == "127.0.0.1"
        restored = json.loads(Path(".server-updates/state.json").read_text())
        assert "ManagedImages" not in restored and "StagedImage" not in restored
        assert not restored["Policy"]["enabled"] and not restored["Backups"] and not restored["Cleanup"]
        assert run("docker", "run", "--rm", "-v", project + "_updater-control:/control:ro",
                   image, "cat", "/control/committed") == volume
        identity = run("docker", "run", "--rm", "--network", "none", "-v", volume + ":/data:ro",
                       image, "/app/p2pstream", "server-check-data")
        assert identity == json.loads(original)["database_identity"]
    finally:
        if volume in run("docker", "volume", "ls", "-q").splitlines():
            run("docker", "volume", "rm", volume)
        if project + "_updater-control" in run("docker", "volume", "ls", "-q").splitlines():
            run("docker", "volume", "rm", project + "_updater-control")


def test_original_policy():
    # A clean-host restore pins the initial image, but the GUI pin may
    # already target a different release. Exercise actual updater discovery.
    config = (tool.parents[1] / "compose.yaml").read_text()
    config = config.replace("    container_name: p2pstream\n", "").replace("    name: p2pstream-data\n", "")
    config = config[:config.index("    ports:")] + config[config.index("    group_add:"):]
    assert "container_name:" not in config and "name: p2pstream-data" not in config

    def status():
        for _ in range(30):
            result = subprocess.run(["docker", "compose", "exec", "-T", "server-updater",
                                     "/app/p2pstream-server-updater", "status"], capture_output=True)
            if result.returncode == 0:
                return json.loads(result.stdout)
            time.sleep(0.5)
        raise AssertionError("updater unavailable")

    with tempfile.TemporaryDirectory() as temp:
        root = Path(temp)
        os.chdir(root)
        Path("compose.yaml").write_text(config)
        Path(".env").write_text("COMPOSE_PROJECT_NAME=" + project + "\nP2PSTREAM_IMAGE=" +
                                os.environ["P2PSTREAM_UPDATER_TEST_IMAGE"] + "\n")
        Path(".server-updates").mkdir()
        try:
            run("docker", "compose", "up", "-d", "--pull", "never")
            state = status()
            for _ in range(40):
                probe = subprocess.run(["docker", "compose", "exec", "-T", "p2pstream",
                                        "/app/p2pstream", "server-health"], capture_output=True)
                if probe.returncode == 0 and probe.stdout.strip() == b"ready":
                    break
                time.sleep(0.5)
            else:
                raise AssertionError("policy fixture did not become ready")
            run("docker", "compose", "stop", "server-updater")
            state["Policy"]["pin"] = "v1.0.2"
            journal = Path(".server-updates/state.json")
            journal.unlink()
            journal.write_text(json.dumps(state))
            run(sys.executable, tool, "backup", root / "backup")
        finally:
            run("docker", "compose", "down", "-v")
        Path("clean").mkdir()
        os.chdir("clean")
        try:
            run(sys.executable, tool, "restore", root / "backup")
            restored = json.loads(journal.read_text())
            assert restored["Active"]["Reference"] == restored["Active"]["Image"]
            run("docker", "compose", "up", "-d", "--pull", "never")
            for _ in range(30):
                if subprocess.run(["docker", "compose", "exec", "-T", "server-updater", "test",
                                   "-S", "/run/p2pstream-updates/control.sock"], capture_output=True).returncode == 0:
                    break
                time.sleep(0.5)
            else:
                raise AssertionError("restored updater did not finish starting")
            current = status()
            assert current["Policy"]["pin"] == "v1.0.2" and not current["Policy"].get("enabled")
            assert current["Revision"] == state["Revision"]
        finally:
            if Path("compose.yaml").exists():
                run("docker", "compose", "down")
            for name in run("docker", "volume", "ls", "-q", "--filter",
                            "label=com.docker.compose.project=" + project).splitlines():
                if name in {project + "_p2pstream-data", project + "_updater-control"}:
                    run("docker", "volume", "rm", name)


test_original_policy()
