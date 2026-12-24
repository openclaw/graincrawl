import base64
import hashlib
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile

CLIENT = r'''#!/usr/bin/env python3
import json, sys
from pathlib import Path
a = sys.argv[1:]
assert "--no-oauth" in a
config = json.loads(Path(a[a.index("--config")+1]).read_text())
assert config["imports"] == [] and config["mcpServers"]["granola"]["url"] == "https://mcp.granola.ai/mcp"
assert a[a.index("--args")+1] == "-"
assert not any("meeting_ids" in field or "cursor" in field for field in a)
args = json.load(sys.stdin)
tool = next(x for x in a if x.startswith("granola."))
mode = Path(__file__).with_name("mode").read_text()
if mode == "expired":
    sys.exit('{"issue":{"kind":"auth","message":"syntheticfailuresecret"}}')
if mode == "offline":
    sys.exit('{"issue":{"kind":"offline","message":"syntheticfailuresecret"}}')
if mode == "outage":
    sys.exit('{"issue":{"statusCode":502,"message":"syntheticfailuresecret"}}')
if tool == "granola.get_account_info":
    reply = dict(email="second@example.test" if mode == "other" else "synthetic@example.test")
elif tool == "granola.search_meetings":
    assert "from_date" in args and "to_date" in args
    if mode == "other":
        Path(__file__).with_name("listed-other").touch()
    if mode == "partial":
        reply = dict(meetings=[], completion_status="incomplete")
    elif mode == "empty":
        reply = dict(meetings=[], completion_status="complete")
    elif mode in ("newer", "resume"):
        reply = dict(meetings=[dict(id=f"x{i:02d}") for i in range(10)], completion_status="complete")
    elif mode in ("seed", "moved", "gone"):
        start = {"seed": 0, "moved": 1, "gone": 10}[mode]
        reply = dict(meetings=[dict(id=f"x{i:02d}") for i in range(start, 11)], completion_status="complete")
    elif not args.get("cursor"):
        reply = dict(meetings=[], next_cursor="next")
    else:
        reply = dict(meetings=[dict(id="a", duplicate_recordings=dict(other_ids=["b"]))], completion_status="complete")
elif tool == "granola.get_meetings":
    ids = args["meeting_ids"]
    if mode in ("seed", "moved", "gone"):
        if mode == "seed" and len(ids) == 10:
            print(json.dumps(dict(meetings=[dict(id=i, title="Synthetic", summary="Pending "+i) for i in ids])))
            sys.exit(0)
        sys.exit('{"issue":{"statusCode":429}}')
    if mode == "newer":
        print(json.dumps(dict(meetings=[dict(id=i, title="Synthetic", summary="Newer "+i) for i in ids])))
        sys.exit(0)
    if mode == "resume":
        raise ValueError("completed batch fetched again")
    if mode == "omitted":
        print(json.dumps(dict(meetings=[], omitted_meetings=ids)))
        sys.exit(0)
    assert set(ids) == {"a", "b"}
    reply = dict(meetings=[dict(id=mid, title="Synthetic "+mid, meeting_at="2026-01-15T14:00:00Z",
                 summary="" if mode == "blank" else "Granolasynth "+mode+mid, private_notes="syntheticprivatemarker", url="https://invalid.test/signedmarker")
                 for mid in reversed(ids)])
    if mode == "missing":
        reply["meetings"].pop()
else:
    raise ValueError("unexpected tool")
print(json.dumps(reply))
'''


def check(root):
    home = root / "home"
    home.mkdir()
    client = root / "mcporter"
    client.write_text(CLIENT)
    client.chmod(0o700)
    (root / "node").symlink_to(sys.executable)
    config = root / "synthetic.json"
    config.write_text(json.dumps({"imports": [], "mcpServers": {"granola": {"url": "https://mcp.granola.ai/mcp"}}}))
    env = {"HOME": str(home), "PATH": str(root) + os.pathsep + os.environ["PATH"]}
    binary = Path(sys.argv[1]).resolve()
    env.update(GRAINCRAWL_NO_UPDATE_CHECK="1", GRAINCRAWL_GRANOLA_PROFILE=str(root/"fake"), GRAINCRAWL_DB_PATH=str(home/"grain.db"))

    def run(*args, fail=False):
        proc = subprocess.run([binary, "--json", *args], env=env, capture_output=True, timeout=40)
        assert b"syntheticfailuresecret" not in proc.stdout + proc.stderr
        assert (proc.returncode != 0) == fail, (args, proc.stdout[:300], proc.stderr[:150])
        if not fail:
            return json.loads(proc.stdout)["result"]
        return proc.stdout + proc.stderr


    run("init")
    sources = run("sources")["sources"]
    mcp, = [s for s in sources if s["source"] == "mcp"]
    assert mcp["allowed"] and mcp["implemented"] and mcp["needs_secret"]
    historical = root / "history.csv"
    historical.write_text("Title,Summary\nSynthetic,Archivehistorymarker\n")
    csv_args = ("import-csv", "--namespace", "synthetic", "--title-column", "Title", "--summary-column", "Summary")
    assert b"path or permissions" in run(*csv_args, root / "syntheticfailuresecret.csv", fail=True)
    malformed = root / "malformed.csv"
    malformed.write_text("Title,Summary\nsyntheticfailuresecret\n")
    assert b"CSV line 2: wrong number of fields" in run(*csv_args, malformed, fail=True)
    run(*csv_args, historical)
    large = root / "oversized.csv"
    with large.open("w") as stream:
        stream.write("Title,Summary,Padding\n")
        for i in range(800):
            stream.write(f"Row{i},Synthetic," + "x" * 65536 + "\n")
    run(*csv_args, large, fail=True)
    sync = ("sync", "--source", "mcp")
    run(*sync, fail=True)
    bad_config = root / "syntheticfailuresecret.json"
    env["GRANOLA_MCP_CONFIG"] = str(bad_config)
    assert b"exists and is readable" in run(*sync, fail=True)
    bad_config.write_text("syntheticfailuresecret")
    assert b"disable imports" in run(*sync, fail=True)
    if os.name == "posix" and os.geteuid() != 0:
        bad_config.chmod(0)
        try:
            assert b"exists and is readable" in run(*sync, fail=True)
        finally:
            bad_config.chmod(0o600)
    env["GRANOLA_MCP_CONFIG"] = str(config)
    mode = root / "mode"
    mode.write_text("first")
    cache = home / ("Library/Caches" if sys.platform == "darwin" else ".cache") / "granola-mcp-progress"
    cache.mkdir(mode=0o700, parents=True, exist_ok=True)
    checkpoint = cache / (hashlib.sha256(b"synthetic@example.test").hexdigest() + ".json")
    checkpoint.write_bytes(b'{"syntheticfailuresecret":')
    checkpoint.chmod(0o600)
    error = run(*sync, fail=True)
    assert b"granola-mcp-progress" in error and b"OAuth" not in error
    assert checkpoint.read_bytes() == b'{"syntheticfailuresecret":'
    checkpoint.rename(root / "preserved-checkpoint")
    mode.write_text("seed")
    assert b"quota" in run(*sync, fail=True)
    saved = checkpoint.read_bytes()
    mode.write_text("empty")
    assert b"workspace" in run(*sync, fail=True)
    for failure in ("outage", "offline"):
        mode.write_text(failure)
        outage = run(*sync, fail=True)
        assert b"retry later" in outage and b"OAuth" not in outage
    assert checkpoint.read_bytes() == saved and not list(cache.glob("unlisted-*.json"))
    mode.write_text("moved")
    error = run(*sync, fail=True)
    assert b"quota" in error and b"unlisted-" in error and b"manually" in error
    recovery, = cache.glob("unlisted-*.json")
    assert len(json.loads(recovery.read_text())["Rows"]) == 1
    recovery.unlink()
    assert b"quota" in run(*sync, fail=True)
    assert not list(cache.glob("unlisted-*.json")), "retry recreated manually removed summary"
    assert len(json.loads(checkpoint.read_text())["Rows"]) == 9
    mode.write_text("gone")
    assert b"quota" in run(*sync, fail=True)
    recovery, = cache.glob("unlisted-*.json")
    assert not checkpoint.exists() and len(json.loads(recovery.read_text())["Rows"]) == 9
    os.utime(recovery, (1, 1))
    assert b"quota" in run(*sync, fail=True)
    assert recovery.exists()
    mode.write_text("seed")
    assert b"quota" in run(*sync, fail=True)
    saved = checkpoint.read_bytes()
    os.utime(checkpoint, (1, 1))
    mode.write_text("blank")
    error = run(*sync, fail=True)
    assert b"workspace" in error and b"stale-" in error
    stale, = cache.glob("stale-*.json")
    assert stale.read_bytes() == saved and stale.stat().st_mode & 0o077 == 0
    mode.write_text("first")
    for _ in range(2):
        result = run(*sync)
        assert result["notes"] == 2 and result["transcripts"] == 0
    assert recovery.exists() and stale.read_bytes() == saved
    print("Manual removal survived retry, 9 unlisted and 10 stale summaries preserved after successful sync")
    mode.write_text("expired")
    assert b"mcporter auth granola" in run(*sync, fail=True)
    mode.write_text("missing")
    missing = run(*sync, fail=True)
    assert b"missing" in missing and b"CSV" in missing
    mode.write_text("partial")
    run(*sync, fail=True)
    mode.write_text("second")
    run(*sync)
    run("snapshot", "create", "--out", root/"snapshot")
    fresh = root / "restore"
    fresh.mkdir()
    env.update(HOME=str(fresh), GRAINCRAWL_DB_PATH=str(fresh/"grain.db"))
    del env["GRANOLA_MCP_CONFIG"]
    run("init")
    run("import", root/"snapshot")
    env["GRANOLA_MCP_CONFIG"] = str(config)
    mode.write_text("other")
    assert b"separate archive" in run(*sync, fail=True)
    assert not (root/"listed-other").exists(), "wrong account reached listing"
    mode.write_text("omitted")
    assert b"omitted" in run(*sync, fail=True)
    other = root / "other"
    other.mkdir()
    env.update(HOME=str(other), GRAINCRAWL_DB_PATH=str(other/"grain.db"))
    run("init")
    mode.write_text("other")
    run(*sync)
    assert b"separate archive" in run("import", root/"snapshot", fail=True)
    assert run(*sync)["notes"] == 2
    with sqlite3.connect((other/"grain.db").as_uri()+"?mode=ro", uri=True) as db:
        assert db.execute("select count(*) from notes").fetchone() == (2,)
        assert db.execute("select count(*) from source_objects where kind='csv_export'").fetchone() == (0,)
    print("Account mismatch blocked before listing, mixed snapshot rolled back, original account synced again")
    env.update(HOME=str(fresh), GRAINCRAWL_DB_PATH=str(fresh/"grain.db"))
    for directory in (home, fresh):
        with sqlite3.connect((directory/"grain.db").as_uri()+"?mode=ro", uri=True) as db:
            assert db.execute("select count(*) from notes").fetchone() == (3,)
            assert db.execute("select count(*) from transcript_chunks").fetchone() == (0,)
            exports = db.execute("select payload_json from source_objects where kind='csv_export'").fetchall()
            assert len(exports) == 1
            original = base64.b64decode(json.loads(exports[0][0]), validate=True)
            assert original == historical.read_bytes()
            rows = db.execute("select payload_json from source_objects where kind='mcp_meeting'").fetchall()
            assert len(rows) == 4 and all("syntheticprivatemarker" not in row[0] and "signedmarker" not in row[0] for row in rows)
    with sqlite3.connect(fresh/"grain.db") as db:
        db.execute("delete from source_objects where kind='mcp_meeting'")
    run("snapshot", "create", "--out", root/"notes-only")
    env.update(HOME=str(other), GRAINCRAWL_DB_PATH=str(other/"grain.db"))
    assert b"separate archive" in run("import", root/"notes-only", fail=True)
    print("Different-account MCP notes rejected even without revisions")
    env.update(HOME=str(fresh), GRAINCRAWL_DB_PATH=str(fresh/"grain.db"))
    assert "Archivehistorymarker" in json.dumps(run("search", "Archivehistorymarker"))
    assert "Granolasynth" in json.dumps(run("search", "Granolasynth"))
    print("Oversized CSV rejected, original CSV restored, SHA-256", hashlib.sha256(original).hexdigest())
    atomic = root / "atomic"
    atomic.mkdir()
    env.update(HOME=str(atomic), GRAINCRAWL_DB_PATH=str(atomic/"grain.db"))
    run("init")
    mode.write_text("expired")
    run(*sync, fail=True)
    with sqlite3.connect(atomic/"grain.db") as db:
        db.execute("CREATE TRIGGER stop_run BEFORE INSERT ON sync_runs BEGIN SELECT RAISE(ABORT, 'synthetic'); END")
    mode.write_text("newer")
    assert b"record completed sync" in run(*sync, fail=True)
    pending = atomic / checkpoint.relative_to(home)
    assert pending.exists()
    with sqlite3.connect(atomic/"grain.db") as db:
        for table in ("notes", "source_objects", "sync_runs"):
            assert db.execute("select count(*) from " + table).fetchone() == (0,), table
        db.execute("DROP TRIGGER stop_run")
    mode.write_text("resume")
    assert run(*sync)["notes"] == 10 and not pending.exists()
    with sqlite3.connect(atomic/"grain.db") as db:
        assert db.execute("select notes from sync_runs").fetchall() == [(10,)]
    mode.write_text("partial")
    incomplete = run(*sync, fail=True)
    assert b"nothing" in incomplete and b"CSV" in incomplete
    print("Rejected sync run left no notes or revisions, retry committed 10 summaries and one run")
    for scenario in ("seed", "newer"):
        directory = root / scenario
        directory.mkdir()
        env.update(HOME=str(directory), GRAINCRAWL_DB_PATH=str(directory/"grain.db"))
        run("init")
        mode.write_text(scenario)
        if scenario == "seed":
            assert b"quota" in run(*sync, fail=True)
        else:
            run(*sync)
            run("snapshot", "create", "--out", root/"newer-snapshot")
    env.update(HOME=str(root/"seed"), GRAINCRAWL_DB_PATH=str(root/"seed"/"grain.db"))
    run("import", root/"newer-snapshot")
    mode.write_text("resume")
    run(*sync)
    assert len(run("search", "Newer")["notes"] or []) == 10, "older batch replaced newer summaries"
    print("All 10 newer summaries survived checkpoint resume without another detail request")
    print("MCP revisions, CSV history, retry, privacy and offline restore passed")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve())
