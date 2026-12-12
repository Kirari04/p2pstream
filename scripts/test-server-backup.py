"""Exercise the backup utility on a disposable external volume."""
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
    # Same fixture as TestComposeV2UpdaterHash. The host can be on either
    # side of the version change after an updater handoff.
    v2 = "b34849349fb566e890ec81c2afd1907047ff4da5232e415f777a8fcb902ab224"
    v5 = "1b6d61c0ebfd6f877f1e4a156238624ee0b41964a97263f30b2f4062a215bc25"
    for version, peer, expected, actual in [("2.38.2", "5.8.1", v2, v5), ("5.8.1", "2.38.2", v5, v2)]:
        legacy = version.startswith("2.")
        service = dict(scale=1, command=None, entrypoint=None, image="updater:test", networks={"default": None},
                       volumes=[dict(type="bind", source="/var/run/docker.sock", target="/var/run/docker.sock",
                                     bind={} if legacy else {"create_host_path": False}),
                                dict(type="bind", source="/srv/test", target="/deployment",
                                     bind={"create_host_path": True} if legacy else {}),
                                dict(type="volume", source="updater-control", target="/run/p2pstream-updates", volume={})])
        assert matches(service, expected, actual, version, peer)
        assert not matches(service, expected, actual, version, version)
        assert not matches(service, expected, "0" * 64, version, peer)
        service["volumes"][1]["source"] = "/srv/other"
        assert not matches(service, expected, actual, version, peer)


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
            run("docker", "volume", "rm", volume, control)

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
        run("docker", "run", "--rm", "-v", control + ":/data:ro", image, "test", "!", "-e", "/data/committed")
        run("docker", "volume", "rm", volume, control)
        archive.write_bytes(saved)
        mismatch = root / "mismatch"
        mismatch.mkdir()
        os.chdir(mismatch)
        metadata.write_text(json.dumps({**json.loads(original), "database_identity": "0" * 64}))
        checksums.write_text(json.dumps({**json.loads(hashes), metadata.name: hashlib.sha256(metadata.read_bytes()).hexdigest()}))
        refused = subprocess.run([sys.executable, tool, "restore", root / "backup"], capture_output=True)
        assert b"does not match the saved backup" in refused.stderr, refused
        assert not Path(".server-updates/state.json").exists()
        run("docker", "volume", "rm", volume, control)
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
        run("docker", "volume", "rm", volume, control)
        metadata.write_bytes(original)
        checksums.write_bytes(hashes)
        os.chdir(root / "restored")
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
        run(sys.executable, tool, "restore", root / "backup")
        restored = json.loads(journal.read_text())
        assert restored["Active"]["Reference"] == restored["Active"]["Image"]
        try:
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
            run("docker", "compose", "down", "-v")


test_original_policy()
