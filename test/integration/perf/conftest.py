import shutil
import time
from pathlib import Path

import pytest
from perf_test_utils import APP_NAME, CREDS, TARGET

from utils import make_project, run_command_and_get_output


@pytest.fixture(scope="function")
def perf_app(tt_cmd, tmp_path):
    """Copy the minimal single-instance app and start it."""
    src = Path(__file__).parent / "app"
    dst = tmp_path / APP_NAME
    shutil.copytree(src, dst)
    make_project(dst)

    rc, out = run_command_and_get_output(
        [tt_cmd, "instance", "start", TARGET],
        cwd=dst,
    )
    assert rc == 0, f"start failed: {out}"

    # Wait until iproto accepts connections. `instance start` returns once
    # the instance is up, but there is a short window before iproto begins
    # serving; a working `tt perf status` is a direct readiness signal.
    for _ in range(30):
        rc, _ = run_command_and_get_output(
            [tt_cmd, "perf", "status", TARGET, *CREDS],
            cwd=dst,
        )
        if rc == 0:
            break
        time.sleep(0.5)
    else:
        pytest.fail(f"instance {TARGET} did not become ready")

    yield dst

    # --yes is required: `tt instance stop` prompts for confirmation when a
    # profiling session is still active, and stdin is not a terminal in pytest.
    run_command_and_get_output(
        [tt_cmd, "instance", "stop", TARGET, "--yes"],
        cwd=dst,
    )
