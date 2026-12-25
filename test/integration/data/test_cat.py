import datetime
import json
import os
import shutil
import subprocess
from pathlib import Path

import pytest
import yaml

from utils import run_command_and_get_output, run_command_and_get_streams

CAT_FILES = Path(__file__).parent / "cat_file"
# The journals JOURNALS_SCRIPT and VINYL_SCRIPT write, made by Tarantool CE.
# --update-testdata makes them again by the Tarantool in PATH.
JOURNALS = Path(__file__).parent / "journals"
VINYL = Path(__file__).parent / "vinyl"

# A script that writes the journals of an instance into its working directory:
# a write-ahead log with a transaction of two rows, a snapshot, and a
# write-ahead log after it with every kind of data change and values of every
# extension type.
JOURNALS_SCRIPT = """
local decimal = require('decimal')
local uuid = require('uuid')
local datetime = require('datetime')
local varbinary = require('varbinary')
box.cfg{log_level = 2}
local s = box.schema.space.create('test', {id = 512})
s:create_index('pk')
s:insert{1, 'a'}
box.atomic(function()
    s:insert{2, 'b'}
    s:insert{3, 'c'}
end)
box.snapshot()
s:insert{4, decimal.new('12.340'), uuid.fromstr('b54147fd-538b-4d39-b3ad-17ba72762f48')}
s:insert{5, (datetime.parse('2024-11-14T14:02:36.027 Europe/Moscow'))}
s:insert{6, varbinary.new('\\0\\1'), 18446744073709551615ULL, -1.5, {x = {1, box.NULL}}}
s:update(1, {{'=', 2, 'x'}})
s:upsert({7, 'u'}, {{'=', 2, 'z'}})
s:delete(2)
box.atomic(function()
    s:replace{8, 'r'}
    s:replace{9, 'r'}
end)
os.exit(0)
"""


def need_tarantool():
    if shutil.which("tarantool") is None:
        pytest.skip("tarantool is not found in PATH")


def write_journals(script, work):
    """Runs script in work by the Tarantool in PATH, which writes its journals
    there."""
    work.mkdir(parents=True, exist_ok=True)
    (work / "script.lua").write_text(script)
    subprocess.run(["tarantool", "script.lua"], cwd=work, check=True)
    (work / "script.lua").unlink()


def made_journals(request, tmp_path_factory, update_testdata, script, testdata):
    """The journals script writes: those of testdata for the param "testdata",
    which need no Tarantool, and those the Tarantool in PATH writes now for the
    param "tarantool", so that the journals of every version CI runs are read.
    """
    if update_testdata and request.param == "testdata":
        need_tarantool()
        shutil.rmtree(testdata)
        write_journals(script, testdata)

    if request.param == "testdata":
        return testdata

    need_tarantool()
    work = tmp_path_factory.mktemp(testdata.name)
    write_journals(script, work)

    return work


@pytest.fixture(scope="module", params=["testdata", "tarantool"])
def journals(request, tmp_path_factory, update_testdata) -> Path:
    """The journals JOURNALS_SCRIPT writes."""
    return made_journals(request, tmp_path_factory, update_testdata, JOURNALS_SCRIPT, JOURNALS)


def cat_json(tt_cmd, *args, cwd=None):
    rc, stdout, stderr = run_command_and_get_streams(
        [tt_cmd, "data", "cat", "-o", "json", *map(str, args)],
        cwd=cwd,
    )
    assert rc == 0, stderr
    return [json.loads(line) for line in stdout.splitlines()]


@pytest.mark.parametrize(
    "args, expected_error",
    [
        ([], "specify at least one .snap, .xlog, .vylog, .run or .index file or directory"),
        (["path-to-non-existent-file"], "no such file or directory"),
        (
            ["test.xlog", "--timestamp=abcdef"],
            'failed to parse a timestamp: "abcdef" is not a moment in time',
        ),
        (
            ["test.xlog", "--timestamp=2024-11-14T14:02:36.abc"],
            'failed to parse a timestamp: "2024-11-14T14:02:36.abc" is not a moment in time',
        ),
        (
            ["test.xlog", "--timestamp=2024-02-30"],
            'failed to parse a timestamp: parsing time "2024-02-30": day out of range',
        ),
        (["test.xlog", "--from=5", "--to=4"], "the lower bound is past the upper one"),
        (["test.xlog", "--to-vclock=1:4"], "--to-vclock: invalid vclock"),
        (["test.xlog", "--from=1", "--to-vclock={1: 4}"], "mutually exclusive"),
        (["test.xlog", "--space=nope"], "--space nope: unknown space"),
        (["test.xlog", "-o", "table"], 'unknown output format "table"'),
    ],
)
def test_cat_invalid(tt_cmd, tmp_path, args, expected_error):
    shutil.copy(CAT_FILES / "test.xlog", tmp_path)

    rc, output = run_command_and_get_output([tt_cmd, "data", "cat", *args], cwd=tmp_path)
    assert rc == 1
    assert expected_error in output


def test_cat_old_commands_are_gone(tt_cmd, tmp_path):
    for command in ("cat", "play"):
        rc, output = run_command_and_get_output([tt_cmd, command, "test.xlog"], cwd=tmp_path)
        assert rc == 1
        assert f'unknown command "{command}" for "tt"' in output
        assert f"with tt data {command}" in output


def test_cat_yaml(tt_cmd, tmp_path):
    shutil.copy(CAT_FILES / "test.snap", tmp_path)

    rc, stdout, _ = run_command_and_get_streams(
        [tt_cmd, "data", "cat", "test.snap", "--space=320", "--space=_space"],
        cwd=tmp_path,
    )
    assert rc == 0
    documents = list(yaml.safe_load_all(stdout))
    assert documents
    # --space names system spaces too, by id and by the name the snapshot
    # gives it.
    assert {doc["BODY"]["space_id"] for doc in documents} == {280, 320}
    assert documents[0]["HEADER"]["type"] == "INSERT"


def test_cat_system_rows(tt_cmd, tmp_path):
    shutil.copy(CAT_FILES / "test.snap", tmp_path)

    # The snapshot has the rows of system spaces only.
    rc, stdout, stderr = run_command_and_get_streams(
        [tt_cmd, "data", "cat", "test.snap"],
        cwd=tmp_path,
    )
    assert rc == 0
    assert stdout == ""
    assert "No rows match" in stderr

    records = cat_json(tt_cmd, "test.snap", "--show-system", cwd=tmp_path)
    assert all(r["BODY"]["space_id"] < 512 for r in records if "space_id" in r["BODY"])
    # The RAFT and RAFT_PROMOTE rows of the snapshot are decoded.
    assert records[-2]["HEADER"]["type"] == "RAFT"
    assert records[-2]["BODY"] == {"term": 1}
    assert records[-1]["HEADER"]["type"] == "RAFT_PROMOTE"
    assert records[-1]["BODY"] == {"replica_id": 0, "lsn": 0, "term": 0}


def test_cat_directories(tt_cmd, tmp_path):
    shutil.copytree(CAT_FILES, tmp_path / "files")

    rc, _, stderr = run_command_and_get_streams(
        [tt_cmd, "data", "cat", "files", "files/test.xlog", "--show-system"],
        cwd=tmp_path,
    )
    assert rc == 0
    assert f"Reading {tmp_path}/files/test.xlog" in stderr
    assert f"Reading {tmp_path}/files/timestamp.xlog" in stderr
    # Of the two snapshots, at one vclock, one is read.
    assert stderr.count("Skipping the snapshot") == 1


@pytest.mark.parametrize(
    "timestamp",
    [
        "1731592956.1182",
        "1731592956.8182",
        "2024-11-14T14:02:36.818+00:00",
        "2024-11-14T14:02:36.0180+00:00",
        "2024-11-14T14:02:35+00:00",
    ],
)
def test_cat_timestamp(tt_cmd, tmp_path, timestamp):
    shutil.copy(CAT_FILES / "timestamp.xlog", tmp_path)

    if timestamp[0].isdigit() and "T" not in timestamp:
        before = float(timestamp)
    else:
        before = datetime.datetime.fromisoformat(timestamp).timestamp()

    records = cat_json(tt_cmd, "timestamp.xlog", f"--timestamp={timestamp}", cwd=tmp_path)
    everything = cat_json(tt_cmd, "timestamp.xlog", cwd=tmp_path)

    assert all(record["HEADER"]["timestamp"] < before for record in records)
    assert len(records) == sum(1 for r in everything if r["HEADER"]["timestamp"] < before)


# Three hours east of UTC: the rows of timestamp.xlog, written at 14:02:36 UTC,
# are all before 17:02:36 read in UTC and only some before it read here.
LOCAL_ZONE = "Europe/Moscow"


@pytest.mark.skipif(
    not (Path("/usr/share/zoneinfo") / LOCAL_ZONE).exists(),
    reason=f"no {LOCAL_ZONE} in /usr/share/zoneinfo",
)
@pytest.mark.parametrize(
    "local, utc",
    [
        ("2024-11-14 17:02:36.818", "2024-11-14T14:02:36.818Z"),
        ("2024-11-14T17:02:36.8182", "2024-11-14T14:02:36.8182Z"),
    ],
)
def test_cat_timestamp_local(tt_cmd, tmp_path, local, utc):
    """A time without a zone is local time, that of TZ, and tt -V logs the
    moment in UTC it was read as."""
    shutil.copy(CAT_FILES / "timestamp.xlog", tmp_path)

    rc, stdout, stderr = run_command_and_get_streams(
        [tt_cmd, "-V", "data", "cat", "-o", "json", "timestamp.xlog", f"--timestamp={local}"],
        cwd=tmp_path,
        env=dict(os.environ, TZ=LOCAL_ZONE),
    )
    assert rc == 0, stderr
    records = [json.loads(line) for line in stdout.splitlines()]

    everything = cat_json(tt_cmd, "timestamp.xlog", cwd=tmp_path)
    assert 0 < len(records) < len(everything)
    assert records == cat_json(tt_cmd, "timestamp.xlog", f"--timestamp={utc}", cwd=tmp_path)
    assert f'--timestamp "{local}" names no zone' in stderr
    assert f"that is {utc}" in stderr


def test_cat_chain(tt_cmd, journals):
    # The snapshot, then the rows past it: the log before it is not read.
    records = cat_json(tt_cmd, journals)
    keys = [r["BODY"]["key" if "key" in r["BODY"] else "tuple"][0] for r in records]
    assert keys == [1, 2, 3, 4, 5, 6, 1, 7, 2, 8, 9]
    assert [r["HEADER"]["type"] for r in records[3:]] == [
        "INSERT",
        "INSERT",
        "INSERT",
        "UPDATE",
        "UPSERT",
        "DELETE",
        "REPLACE",
        "REPLACE",
    ]

    # Values with no JSON type are strings.
    assert records[3]["BODY"]["tuple"] == [4, "12.340", "b54147fd-538b-4d39-b3ad-17ba72762f48"]
    assert records[4]["BODY"]["tuple"] == [5, "2024-11-14T14:02:36.027 Europe/Moscow"]
    assert records[5]["BODY"]["tuple"] == [6, "AAE=", 18446744073709551615, -1.5, {"x": [1, None]}]

    # The rows of a transaction of several carry its first LSN.
    first, last = records[-2]["HEADER"], records[-1]["HEADER"]
    assert first["tsn"] == first["lsn"] and last["tsn"] == first["lsn"]
    assert "commit" not in first and last["commit"] is True


def test_cat_lsn_bounds(tt_cmd, journals):
    xlogs = sorted(journals.glob("*.xlog"))
    everything = cat_json(tt_cmd, *xlogs)
    lsns = [record["HEADER"]["lsn"] for record in everything]

    # Both ends are included.
    low, high = lsns[4], lsns[6]
    records = cat_json(tt_cmd, *xlogs, f"--from={low}", f"--to={high}")
    assert [record["HEADER"]["lsn"] for record in records] == lsns[4:7]

    # A bound inside a transaction takes it whole, either end.
    tsn = everything[-1]["HEADER"]["tsn"]
    records = cat_json(tt_cmd, *xlogs, f"--from={tsn + 1}")
    assert [record["HEADER"]["lsn"] for record in records] == [tsn, tsn + 1]
    records = cat_json(tt_cmd, *xlogs, f"--to={tsn}", f"--from={tsn}")
    assert [record["HEADER"]["lsn"] for record in records] == [tsn, tsn + 1]

    records = cat_json(tt_cmd, *xlogs, f"--to-vclock={{1: {tsn}}}", f"--from-vclock={{1: {low}}}")
    assert [record["HEADER"]["lsn"] for record in records] == [n for n in lsns if n > low]


def test_cat_lua_replays(tt_cmd, journals, tmp_path):
    need_tarantool()

    rc, stdout, stderr = run_command_and_get_streams(
        [tt_cmd, "data", "cat", str(journals), "-o", "lua"],
    )
    assert rc == 0, stderr
    assert "box.space[512]:update({1}, {{'=', 2, 'x'}})" in stdout

    # The statements remake the data in a new instance.
    script = tmp_path / "replay.lua"
    script.write_text(
        "box.cfg{log_level = 2}\n"
        "box.schema.space.create('test', {id = 512}):create_index('pk')\n"
        + stdout
        + "local yaml = require('yaml')\n"
        + "io.write(yaml.encode(box.space.test:select()))\n"
        + "os.exit(0)\n",
    )
    replay = subprocess.run(
        ["tarantool", script.name],
        cwd=tmp_path,
        capture_output=True,
        text=True,
        check=True,
    )
    data = yaml.safe_load(replay.stdout)
    assert [row[0] for row in data] == [1, 3, 4, 5, 6, 7, 8, 9]
    assert data[0] == [1, "x"]
    assert data[1] == [3, "c"]
    assert data[5] == [7, "u"]


def test_cat_vylog(tt_cmd, vinyl):
    vylog = sorted(vinyl.glob("*.vylog"))[-1]

    records = cat_json(tt_cmd, vylog)
    types = [record["BODY"]["type"] for record in records]
    assert "create_lsm" in types
    assert any(record["BODY"].get("space_id") == 512 for record in records)


# A script that writes the vinyl runs of a space of a primary index only: a
# dump of its REPLACEs, then one of a DELETE and two UPSERTs of a key, which
# squash into one, above it.
#
# The long string makes the first run much bigger than the second one, so that
# the second dump schedules no compaction. A compaction that ends before the
# snapshot does removes the run of the second dump at once, as no checkpoint
# refers to it yet, and the test has nothing to read.
VINYL_LONG = "c" * 1000
VINYL_SCRIPT = f"""
box.cfg{{log_level = 2, checkpoint_count = 10}}
local s = box.schema.space.create('kv', {{id = 512, engine = 'vinyl'}})
s:create_index('pk')
s:replace{{1, 'a'}}
s:replace{{2, 'b', 0}}
s:replace{{3, '{VINYL_LONG}'}}
box.snapshot()
s:delete{{1}}
s:upsert({{2, 'b', 0}}, {{{{'+', 3, 1}}}})
s:upsert({{2, 'b', 0}}, {{{{'+', 3, 10}}}})
box.snapshot()
os.exit(0)
"""


@pytest.fixture(scope="module", params=["testdata", "tarantool"])
def vinyl(request, tmp_path_factory, update_testdata) -> Path:
    """The working directory VINYL_SCRIPT writes."""
    return made_journals(request, tmp_path_factory, update_testdata, VINYL_SCRIPT, VINYL)


def test_cat_vinyl_runs(tt_cmd, vinyl):
    runs = sorted((vinyl / "512" / "0").glob("*.run"), key=lambda p: int(p.stem))
    assert len(runs) == 2, "a run of a compaction, or a run is missing"

    # A directory gives its runs with -r, after the journals.
    records = cat_json(tt_cmd, "-r", vinyl)
    statements = [r for r in records if r["HEADER"]["type"] in ("REPLACE", "DELETE", "UPSERT")]
    assert any(r["HEADER"]["type"] == "RUNINFO" for r in records)
    assert statements and all(r["BODY"]["space_id"] == 512 for r in statements)

    # The first dump: the REPLACEs.
    first = cat_json(tt_cmd, runs[0])
    assert [(r["HEADER"]["type"], r["BODY"]["tuple"]) for r in first] == [
        ("REPLACE", [1, "a"]),
        ("REPLACE", [2, "b", 0]),
        ("REPLACE", [3, VINYL_LONG]),
    ]
    assert all(r["BODY"]["index_id"] == 0 for r in first)

    # The second: a DELETE, and the two UPSERTs as one of two operation
    # lists, the fields counted from 0.
    second = cat_json(tt_cmd, runs[1])
    assert second[0]["HEADER"]["type"] == "DELETE"
    assert second[0]["BODY"]["key"] == [1]
    assert second[1]["HEADER"]["type"] == "UPSERT"
    assert second[1]["BODY"]["operations"] == [[["+", 2, 1]], [["+", 2, 10]]]
    assert second[1]["HEADER"]["lsn"] > second[0]["HEADER"]["lsn"]

    # Its index: the info of the run and of its page.
    index = cat_json(tt_cmd, runs[1].with_suffix(".index"))
    assert [r["HEADER"]["type"] for r in index] == ["RUNINFO", "PAGEINFO"]
    assert index[0]["BODY"]["stmt_stat"] == {"insert": 0, "replace": 0, "delete": 1, "upsert": 1}

    # The bounds take the statements by LSN, --space by the path.
    upsert_lsn = second[1]["HEADER"]["lsn"]
    records = cat_json(tt_cmd, runs[1], f"--from={upsert_lsn}")
    assert [r["HEADER"]["type"] for r in records] == ["UPSERT"]
    assert cat_json(tt_cmd, runs[1], "--space=513") == []


def test_cat_vinyl_runs_lua(tt_cmd, vinyl, tmp_path):
    need_tarantool()

    runs = sorted((vinyl / "512" / "0").glob("*.run"), key=lambda p: int(p.stem))

    rc, stdout, stderr = run_command_and_get_streams(
        [tt_cmd, "data", "cat", str(runs[0]), str(runs[1]), "-o", "lua"],
    )
    assert rc == 0, stderr
    assert stdout.splitlines() == [
        "box.space[512]:replace({1, 'a'})",
        "box.space[512]:replace({2, 'b', 0})",
        f"box.space[512]:replace({{3, '{VINYL_LONG}'}})",
        "box.space[512]:delete({1})",
        "box.space[512]:upsert({2, 'b', 0}, {{'+', 3, 1}})",
        "box.space[512]:upsert({2, 'b', 0}, {{'+', 3, 10}})",
    ]

    # Here, one statement a key a run and the runs from the oldest, the
    # statements remake the space.
    script = tmp_path / "replay.lua"
    script.write_text(
        "box.cfg{log_level = 2}\n"
        "box.schema.space.create('kv', {id = 512}):create_index('pk')\n"
        + stdout
        + "local yaml = require('yaml')\n"
        + "io.write(yaml.encode(box.space.kv:select()))\n"
        + "os.exit(0)\n",
    )
    replay = subprocess.run(
        ["tarantool", script.name],
        cwd=tmp_path,
        capture_output=True,
        text=True,
        check=True,
    )
    assert yaml.safe_load(replay.stdout) == [[2, "b", 11], [3, VINYL_LONG]]
