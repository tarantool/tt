import json
import subprocess
import time

import pytest
import yaml
from perf_test_utils import CREDS, TARGET

from utils import run_command_and_get_output

# sysprof can abort the instance when a sample lands in a C-return window
# (tarantool/tarantool#11184). Mark only tests that run sysprof; marking
# others would hide real failures.
cpu_flaky = pytest.mark.flaky(reruns=3, reruns_delay=2)


def run_perf(tt_cmd, args, cwd):
    """Run `tt perf <args>` and return (rc, output)."""
    return run_command_and_get_output([tt_cmd, "perf", *args], cwd=cwd)


def wait_stopped(tt_cmd, cwd, timeout=15):
    """Wait until no session is in state 'recording'.

    A row can be 'stopped' (pending delivery) or 'idle' — both count as
    "not recording".
    """
    deadline = time.time() + timeout
    while time.time() < deadline:
        rc, out = run_perf(
            tt_cmd,
            ["status", TARGET, *CREDS, "-o", "json"],
            cwd,
        )
        if rc != 0:
            pytest.fail(f"status failed while waiting for stop: {out}")
        data = json.loads(out)
        if not any(s["state"] == "recording" for s in data["sessions"]):
            return
        time.sleep(0.5)
    pytest.fail(f"session did not stop within {timeout}s")


def test_stop_output_directory(tt_cmd, perf_app):
    d = perf_app / "adir"
    d.mkdir()
    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--output", str(d)],
        perf_app,
    )
    assert rc == 1
    assert "is a directory" in out


@cpu_flaky
def test_cpu_flag_passthrough(tt_cmd, perf_app):
    """--interval and --call-graph-type reach the instance and are reported."""
    rc, out = run_perf(
        tt_cmd,
        [
            "start",
            TARGET,
            *CREDS,
            "--type",
            "cpu",
            "--interval",
            "5ms",
            "--call-graph-type",
            "leaf",
            "--max-duration",
            "60s",
        ],
        perf_app,
    )
    assert rc == 0, out

    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "json"],
        perf_app,
    )
    assert rc == 0, out
    data = json.loads(out)
    cpu = next(s for s in data["sessions"] if s["type"] == "cpu")
    assert cpu["interval"] == 5
    assert cpu["mode"] == "L"

    rc, out = run_perf(tt_cmd, ["stop", TARGET, *CREDS], perf_app)
    assert rc == 0, out


@cpu_flaky
def test_cpu_full_cycle(tt_cmd, perf_app):
    """CPU: start -> status -> stop -> file exists -> status is clean."""
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "10s"],
        perf_app,
    )
    assert rc == 0, out
    assert "cpu profiling started" in out

    rc, out = run_perf(tt_cmd, ["status", TARGET, *CREDS], perf_app)
    assert rc == 0, out
    assert "recording" in out

    profile = perf_app / "cpu.prof"
    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--output", str(profile)],
        perf_app,
    )
    assert rc == 0, out
    assert "profile written" in out
    assert profile.exists()
    assert profile.stat().st_size > 0

    # After stop: cpu cleared by commit, memory never started.
    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "json"],
        perf_app,
    )
    assert rc == 0, out
    data = json.loads(out)
    assert all(s["state"] == "idle" for s in data["sessions"]), (
        f"expected all idle after stop, got {data['sessions']}"
    )


def test_memory_full_cycle(tt_cmd, perf_app):
    """Memory: start -> wait watchdog -> stop -> file exists.

    Not marked flaky: memprof is unaffected by tarantool#11184.
    """
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "memory", "--max-duration", "5s"],
        perf_app,
    )
    assert rc == 0, out
    assert "memory profiling started" in out

    wait_stopped(tt_cmd, perf_app)

    profile = perf_app / "mem.prof"
    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--output", str(profile)],
        perf_app,
    )
    assert rc == 0, out
    assert profile.exists()
    assert profile.stat().st_size > 0


@cpu_flaky
def test_watchdog_stops_by_duration(tt_cmd, perf_app):
    """Watchdog stops the session when --max-duration expires."""
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "3s"],
        perf_app,
    )
    assert rc == 0, out

    wait_stopped(tt_cmd, perf_app)

    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "json"],
        perf_app,
    )
    assert rc == 0, out
    cpu = next(s for s in json.loads(out)["sessions"] if s["type"] == "cpu")
    assert cpu["state"] == "stopped"
    assert cpu["stopped_by"] == "limit"
    assert cpu["max_duration"] == 3000

    # stop after the watchdog is not an error
    profile = perf_app / "cpu_wd.prof"
    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--output", str(profile)],
        perf_app,
    )
    assert rc == 0, out
    assert profile.exists()


@cpu_flaky
def test_manual_stop_before_watchdog(tt_cmd, perf_app):
    """Manual stop while recording (before the 60s watchdog fires)."""
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "60s"],
        perf_app,
    )
    assert rc == 0, out

    # Short pause so the profiler collects a couple of samples; do not wait
    # for the 60s watchdog.
    time.sleep(1)

    profile = perf_app / "cpu_manual.prof"
    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--output", str(profile)],
        perf_app,
    )
    assert rc == 0, out
    assert profile.exists()
    assert profile.stat().st_size > 0


@cpu_flaky
def test_second_start_same_type_fails(tt_cmd, perf_app):
    """Second start of the same type while active fails."""
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "60s"],
        perf_app,
    )
    assert rc == 0, out

    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "60s"],
        perf_app,
    )
    # Exit 1 (runtime): the command is valid, the instance refused because a
    # session is already active.
    assert rc == 1, f"expected exit 1 (runtime), got {rc}: {out}"
    # No "tt perf stop" hint here: that hint is only for the pending-delivery
    # case (last_cpu ~= nil).
    assert "already running since" in out
    assert "started by" in out

    # Cleanup: the first session is still active.
    rc, out = run_perf(tt_cmd, ["stop", TARGET, *CREDS], perf_app)
    assert rc == 0, out


def test_stop_without_session(tt_cmd, perf_app):
    """stop with no active session fails (runtime error, exit 1)."""
    rc, out = run_perf(tt_cmd, ["stop", TARGET, *CREDS], perf_app)
    assert rc == 1, out
    assert "no profiling session on" in out


@cpu_flaky
def test_two_sessions_cpu_and_memory(tt_cmd, perf_app):
    """One CPU and one memory session can run simultaneously."""
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "60s"],
        perf_app,
    )
    assert rc == 0, out

    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "memory", "--max-duration", "60s"],
        perf_app,
    )
    assert rc == 0, out

    rc, out = run_perf(tt_cmd, ["status", TARGET, *CREDS], perf_app)
    assert rc == 0, out
    assert "cpu" in out and "memory" in out

    # No --type: ambiguous, stop refuses.
    rc, out = run_perf(tt_cmd, ["stop", TARGET, *CREDS], perf_app)
    assert rc == 1, out
    assert "multiple sessions active" in out

    # With explicit --type, each stop succeeds.
    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--type", "cpu"],
        perf_app,
    )
    assert rc == 0, out
    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--type", "memory"],
        perf_app,
    )
    assert rc == 0, out


@cpu_flaky
def test_stop_wrong_type(tt_cmd, perf_app):
    """stop --type for a type with no session fails (exit 1, not usage)."""
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "60s"],
        perf_app,
    )
    assert rc == 0, out

    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--type", "memory"],
        perf_app,
    )
    assert rc == 1, f"expected exit 1 (runtime), got {rc}: {out}"
    assert "no memory profiling session" in out

    # Cleanup: the cpu session is still active.
    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--type", "cpu"],
        perf_app,
    )
    assert rc == 0, out


@cpu_flaky
def test_stop_output_dash_writes_to_stdout(tt_cmd, perf_app):
    """--output - writes the profile to stdout.

    Deviation: '-' is documented as record-only, but stop supports it too.
    subprocess is used directly because the helper decodes stdout as UTF-8,
    while the profile is binary.
    """
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "3s"],
        perf_app,
    )
    assert rc == 0, out
    wait_stopped(tt_cmd, perf_app)

    result = subprocess.run(
        [str(tt_cmd), "perf", "stop", TARGET, *CREDS, "--output", "-"],
        cwd=perf_app,
        capture_output=True,
    )

    assert result.returncode == 0, result.stderr.decode(
        "utf-8",
        errors="replace",
    )
    assert len(result.stdout) > 0, "profile bytes should be on stdout"

    stderr_text = result.stderr.decode("utf-8", errors="replace")
    assert "profile written to stdout" in stderr_text or "profiling stopped" in stderr_text, (
        f"expected progress message in stderr, got: {stderr_text!r}"
    )


@cpu_flaky
def test_file_size_matches_status(tt_cmd, perf_app):
    """Fetched size equals the size reported by status.

    The session is already stopped, so the remote file is stable;
    sysprof.stop() does not append a trailer.
    """
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "5s"],
        perf_app,
    )
    assert rc == 0, out

    wait_stopped(tt_cmd, perf_app)

    # Order is stable: cpu then memory.
    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "json"],
        perf_app,
    )
    assert rc == 0, out
    data = json.loads(out)
    cpu = next(s for s in data["sessions"] if s["type"] == "cpu")
    remote_size = cpu["size"]
    assert remote_size > 0, "watchdog should have flushed the file"

    profile = perf_app / "cpu_size_check.prof"
    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--output", str(profile)],
        perf_app,
    )
    assert rc == 0, out

    fetched_size = profile.stat().st_size
    assert fetched_size == remote_size, (
        f"fetched {fetched_size} bytes, remote reported {remote_size} bytes"
    )


@cpu_flaky
def test_repeat_cycle(tt_cmd, perf_app):
    """A second start/stop cycle after the first one succeeds."""
    # First cycle
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "3s"],
        perf_app,
    )
    assert rc == 0, out
    wait_stopped(tt_cmd, perf_app)

    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--output", str(perf_app / "c1.prof")],
        perf_app,
    )
    assert rc == 0, out

    # Second cycle
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "3s"],
        perf_app,
    )
    assert rc == 0, out
    wait_stopped(tt_cmd, perf_app)

    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--output", str(perf_app / "c2.prof")],
        perf_app,
    )
    assert rc == 0, out

    assert (perf_app / "c1.prof").exists()
    assert (perf_app / "c2.prof").exists()


@cpu_flaky
def test_status_formats(tt_cmd, perf_app):
    """-o json and -o yaml produce valid, structurally equivalent output."""
    # JSON: both rows idle
    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "json"],
        perf_app,
    )
    assert rc == 0, out
    data = json.loads(out)
    assert len(data["sessions"]) == 2
    for s in data["sessions"]:
        assert s["state"] == "idle"
        assert s["type"] in ("cpu", "memory")

    # YAML: same structure
    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "yaml"],
        perf_app,
    )
    assert rc == 0, out
    ydata = yaml.safe_load(out)
    assert len(ydata["sessions"]) == 2
    for s in ydata["sessions"]:
        assert s["state"] == "idle"

    # JSON: cpu recording, memory idle — still 2 rows.
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "60s"],
        perf_app,
    )
    assert rc == 0, out

    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "json"],
        perf_app,
    )
    assert rc == 0, out
    data = json.loads(out)
    assert len(data["sessions"]) == 2
    cpu = next(s for s in data["sessions"] if s["type"] == "cpu")
    mem = next(s for s in data["sessions"] if s["type"] == "memory")
    assert cpu["state"] == "recording"
    assert mem["state"] == "idle"
    assert "elapsed_seconds" in cpu
    assert "stopped_by" in cpu

    # YAML: one active session — same structure
    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "yaml"],
        perf_app,
    )
    assert rc == 0, out
    ydata = yaml.safe_load(out)
    assert len(ydata["sessions"]) == 2
    ycpu = next(s for s in ydata["sessions"] if s["type"] == "cpu")
    assert ycpu["state"] == "recording"

    rc, out = run_perf(tt_cmd, ["stop", TARGET, *CREDS], perf_app)
    assert rc == 0, out


@cpu_flaky
def test_elapsed_seconds_increases(tt_cmd, perf_app):
    """SINCE (elapsed_seconds) is computed on the instance and grows."""
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "60s"],
        perf_app,
    )
    assert rc == 0, out

    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "json"],
        perf_app,
    )
    assert rc == 0, out
    data = json.loads(out)
    cpu = next(s for s in data["sessions"] if s["type"] == "cpu")
    e1 = cpu["elapsed_seconds"]

    time.sleep(2)

    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "json"],
        perf_app,
    )
    assert rc == 0, out
    data = json.loads(out)
    cpu = next(s for s in data["sessions"] if s["type"] == "cpu")
    e2 = cpu["elapsed_seconds"]
    assert e2 >= e1 + 1, f"elapsed_seconds did not grow: {e1} -> {e2}"

    rc, out = run_perf(tt_cmd, ["stop", TARGET, *CREDS], perf_app)
    assert rc == 0, out


@cpu_flaky
def test_default_path_collision(tt_cmd, perf_app):
    """Without --output, two stops produce two files with distinct names."""
    for _ in range(2):
        rc, out = run_perf(
            tt_cmd,
            ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "3s"],
            perf_app,
        )
        assert rc == 0, out
        wait_stopped(tt_cmd, perf_app)
        rc, out = run_perf(tt_cmd, ["stop", TARGET, *CREDS], perf_app)
        assert rc == 0, out

    perf_dir = perf_app / "perf"
    files = sorted(p for p in perf_dir.iterdir() if p.suffix == ".prof")
    names = [p.name for p in files]
    assert len(files) >= 2, f"expected at least 2 profile files, got {names}"
    assert len(set(names)) == len(names), f"profile names collide: {names}"


@cpu_flaky
def test_max_size_watchdog_stops_by_size(tt_cmd, perf_app):
    """Watchdog stops the session when the profile reaches --max-size.

    Uses memory: memprof writes fast enough to hit 16 MiB in seconds.
    stopped_by == "size" proves the size watchdog fired. File size is not
    bounded: the watchdog may fire before max_size and memprof can overshoot.
    """
    rc, out = run_perf(
        tt_cmd,
        [
            "start",
            TARGET,
            *CREDS,
            "--type",
            "memory",
            "--max-size",
            "16MB",
            "--max-duration",
            "60s",
        ],
        perf_app,
    )
    assert rc == 0, out

    wait_stopped(tt_cmd, perf_app, timeout=30)

    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "json"],
        perf_app,
    )
    assert rc == 0, out
    data = json.loads(out)
    mem = next(s for s in data["sessions"] if s["type"] == "memory")
    assert mem["state"] == "stopped"
    assert mem["stopped_by"] == "size", f"expected stopped_by='size', got {mem['stopped_by']}"
    assert mem["size"] > 0, "watchdog fired but file is empty"
    assert mem["max_size"] == 16 * 1024 * 1024

    rc, out = run_perf(tt_cmd, ["stop", TARGET, *CREDS], perf_app)
    assert rc == 0, out


@cpu_flaky
def test_delivery_clears_session(tt_cmd, perf_app):
    """Delivery (fetch + commit) clears the session record.

    After the first stop, last_* is cleared; a second stop reports
    "no profiling session" rather than "not taken yet" or "already running".
    """
    # Watchdog stops the session — file stays, session in last_*
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "3s"],
        perf_app,
    )
    assert rc == 0, out
    wait_stopped(tt_cmd, perf_app)

    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "json"],
        perf_app,
    )
    assert rc == 0, out
    data = json.loads(out)
    cpu = next(s for s in data["sessions"] if s["type"] == "cpu")
    assert cpu["state"] == "stopped"
    assert cpu["stopped_by"] == "limit"

    # First stop: delivers and clears
    profile = perf_app / "delivery_test.prof"
    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--output", str(profile)],
        perf_app,
    )
    assert rc == 0, out
    assert profile.exists()

    # Second stop: session is gone
    rc, out = run_perf(tt_cmd, ["stop", TARGET, *CREDS], perf_app)
    assert rc != 0, out
    assert "no profiling session" in out or "no cpu profiling session" in out, (
        f"expected 'no profiling session', got: {out}"
    )


@cpu_flaky
def test_new_start_blocked_until_delivery(tt_cmd, perf_app):
    """A stopped session pending delivery blocks a new start of the
    same type."""
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "3s"],
        perf_app,
    )
    assert rc == 0, out
    wait_stopped(tt_cmd, perf_app)

    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "3s"],
        perf_app,
    )
    assert rc != 0, out
    assert "is not taken yet" in out, f"expected 'is not taken yet', got: {out}"
    assert "tt perf stop" in out

    # Cleanup
    rc, out = run_perf(tt_cmd, ["stop", TARGET, *CREDS], perf_app)
    assert rc == 0, out


@cpu_flaky
def test_output_overwrites_existing(tt_cmd, perf_app):
    """--output to an existing file atomically replaces it via temp+rename."""
    profile = perf_app / "existing.prof"
    profile.write_bytes(b"old content")

    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "3s"],
        perf_app,
    )
    assert rc == 0, out
    wait_stopped(tt_cmd, perf_app)

    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--output", str(profile)],
        perf_app,
    )
    assert rc == 0, out
    # Replaced, not appended.
    assert profile.stat().st_size > len(b"old content")


@cpu_flaky
def test_fetched_profile_has_ljs_prologue(tt_cmd, perf_app):
    """The fetched CPU profile starts with the ljs magic."""
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "3s"],
        perf_app,
    )
    assert rc == 0, out
    wait_stopped(tt_cmd, perf_app)

    profile = perf_app / "ljs_check.prof"
    rc, out = run_perf(
        tt_cmd,
        ["stop", TARGET, *CREDS, "--output", str(profile)],
        perf_app,
    )
    assert rc == 0, out

    header = profile.read_bytes()[:4]
    # ljs magic, then version byte.
    assert header[:3] == b"ljs", f"expected 'ljs' prologue, got {header!r}"


@cpu_flaky
def test_samples_low_on_idle_instance(tt_cmd, perf_app):
    """Idle instance produces near-zero CPU samples.

    init.lua is a sleep loop, so CPU usage is ~0%. The bound is <= 5, not 0,
    because some wakeup noise always exists on a real CI node.
    """
    rc, out = run_perf(
        tt_cmd,
        ["start", TARGET, *CREDS, "--type", "cpu", "--max-duration", "60s"],
        perf_app,
    )
    assert rc == 0, out

    rc, out = run_perf(
        tt_cmd,
        ["status", TARGET, *CREDS, "-o", "json"],
        perf_app,
    )
    assert rc == 0, out
    data = json.loads(out)
    cpu = next(s for s in data["sessions"] if s["type"] == "cpu")
    assert cpu["state"] == "recording"
    assert cpu["samples"] <= 5, f"idle instance should give near-zero samples, got {cpu['samples']}"

    rc, out = run_perf(tt_cmd, ["stop", TARGET, *CREDS], perf_app)
    assert rc == 0, out
