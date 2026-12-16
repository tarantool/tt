import json
import os
import platform
import re
import subprocess
from pathlib import Path

import pytest

from utils import bare_host_env, config_name, run_command_and_get_output


def test_version_cmd(tt_cmd, tmp_path):
    cmd = [tt_cmd, "binary", "search", "tarantool"]
    rc, output = run_command_and_get_output(cmd, cwd=tmp_path)
    assert rc == 0
    assert re.search(r"Available versions of tarantool:", output)

    cmd = [tt_cmd, "binary", "search", "tt"]
    rc, output = run_command_and_get_output(cmd, cwd=tmp_path)
    assert rc == 0
    assert re.search(r"Available versions of tt:", output)

    # The program is a subcommand: one tt does not manage is unknown.
    cmd = [tt_cmd, "binary", "search", "git"]
    rc, output = run_command_and_get_output(cmd, cwd=tmp_path)
    assert rc == 1
    assert 'unknown command "git" for "tt binary search"' in output
    assert "Search available program versions" not in output

    cmd = [tt_cmd, "binary", "search"]
    rc, output = run_command_and_get_output(cmd, cwd=tmp_path)
    assert rc == 0
    assert "Search available program versions" in output


@pytest.mark.parametrize(
    "program,versions",
    # spell-checker:disable
    [
        (
            "tarantool-ee",
            [
                "gc64-3.2.0-0-r40",
                "gc64-3.3.1-0-r55",
                "gc64-3.3.2-0-r58",
                "gc64-3.3.2-0-r59",
            ],
        ),
        (
            "tcm",
            [
                "1.2.0-4-g59faf8b74",
                "1.2.0-6-g0a82e719",
                "1.2.0-11-g2d0a0f495",
                "1.2.1-0-gc2199e13e",
                "1.2.3-0-geae7e7d49",
                "1.3.0-0-g3857712a",
                "1.3.1-0-g074b5ffa",
            ],
        ),
    ],
    # spell-checker:enable
)
def test_local_dir_archives(
    tt_cmd: Path,
    tmp_path: Path,
    program: str,
    versions: list[str],
) -> None:
    local_repo = Path(__file__).parent / "testdata" / "distfiles.test"
    cmd = [tt_cmd, "binary", "search", program, "--local-dir", local_repo]
    rc, got_versions = run_command_and_get_output(cmd, cwd=tmp_path, stderr=None)
    assert rc == 0
    expected = "\n".join(versions)
    assert expected == got_versions.strip()
    assert not (tmp_path / ".tarantool").exists()


def install_version(root: Path, program: str, version: str, active: bool = False) -> Path:
    executable = "tarantool" if program == "tarantool-ee" else program
    binary_path = root / "versions" / program / f"{program}_{version}" / executable
    binary_path.parent.mkdir(parents=True, exist_ok=True)
    binary_path.write_text("#!/bin/sh\nexit 99\n")
    binary_path.chmod(0o755)
    if active:
        active_path = root / "bin" / executable
        active_path.parent.mkdir(parents=True, exist_ok=True)
        active_path.symlink_to(binary_path)
    return binary_path


@pytest.mark.parametrize("alias", ["sdk", "SDK"])
def test_sdk_search_alias(tt_cmd, tmp_path, alias):
    root = tmp_path / ".tarantool"
    installed = "gc64-3.3.1-0-r55"
    active = "gc64-3.3.2-0-r59"
    for selected in (installed, active):
        enterprise = root / "versions" / "tarantool-ee" / f"tarantool_sdk_{selected}"
        tcm = root / "versions" / "tcm" / f"tcm_sdk_{selected}"
        record = root / "versions" / "tarantool-sdk" / f"tarantool-sdk_{selected}"
        for path in (enterprise / "include" / "tarantool", tcm, record):
            path.mkdir(parents=True)
        (enterprise / "tarantool").write_text("binary")
        (tcm / "tcm").write_text("binary")
        (record / "sdk.json").write_text(
            json.dumps({"version": selected, "products": ["tarantool-ee", "tcm"]}),
        )
        if selected == active:
            for name, target in {
                "bin/tarantool": enterprise / "tarantool",
                "bin/tcm": tcm / "tcm",
                "include/tarantool": enterprise / "include" / "tarantool",
            }.items():
                link = root / name
                link.parent.mkdir(parents=True, exist_ok=True)
                link.symlink_to(target)
    local_dir = Path(__file__).parent / "testdata" / "distfiles.test"
    flags = ["--scope", "project", "--local-dir", local_dir]

    rc, expected = run_command_and_get_output(
        [tt_cmd, "binary", "search", "tarantool-sdk", *flags],
        cwd=tmp_path,
        stderr=None,
    )
    assert rc == 0, expected
    rc, output = run_command_and_get_output(
        [tt_cmd, "binary", "search", alias, *flags],
        cwd=tmp_path,
        stderr=None,
    )
    assert rc == 0, output
    assert output == expected
    assert f"{installed} [installed]" in output
    assert f"{active} [active]" in output


def test_ee_search_tracks_standalone_installations(tt_cmd, tmp_path):
    root = tmp_path / ".tarantool"
    installed = "gc64-3.3.1-0-r55"
    active = "gc64-3.3.2-0-r59"
    install_version(root, "tarantool-ee", "3.3.1")
    install_version(root, "tarantool-ee", "3.3.2", active=True)
    local_dir = Path(__file__).parent / "testdata" / "distfiles.test"
    flags = ["--local-dir", local_dir]

    rc, output = run_command_and_get_output(
        [tt_cmd, "binary", "search", "tarantool-ee", *flags],
        cwd=tmp_path,
    )
    assert rc == 0, output
    assert "Available local versions of tarantool-ee:" in output
    assert f"{installed} [installed]" in output
    assert f"{active} [active]" in output
    assert "gc64-3.3.2-0-r58 [active]" in output

    rc, output = run_command_and_get_output(
        [tt_cmd, "binary", "search", "sdk", *flags],
        cwd=tmp_path,
    )
    assert rc == 0, output
    assert "[installed]" not in output
    assert "[active]" not in output


@pytest.mark.parametrize("program", ["tarantool", "tt"])
def test_version_cmd_local(tt_cmd, tmp_path, program):
    local_repo = tmp_path / "sources"
    git_repo = local_repo / program
    git_repo.mkdir(parents=True)
    commands = [
        ["git", "init", "-q"],
        [
            "git",
            "-c",
            "user.name=Test",
            "-c",
            "user.email=test@example.com",
            "commit",
            "-q",
            "--allow-empty",
            "-m",
            "test",
        ],
        ["git", "tag", "v3.1.0"],
        ["git", "tag", "v3.0.0"],
        ["git", "tag", "v2.11.0"],
    ]
    for command in commands:
        rc, output = run_command_and_get_output(command, cwd=git_repo)
        assert rc == 0, output

    install_version(tmp_path / ".tarantool", program, "v3.0.0", active=True)
    install_version(tmp_path / ".tarantool", program, "master")
    (tmp_path / config_name).write_text(
        "env:\n  bin_dir: legacy-bin\n  inc_dir: legacy-inc\nrepo:\n  distfiles: wrong-repo\n",
    )
    cmd = [tt_cmd, "binary", "search", program, "--local-repo", "sources"]
    rc, output = run_command_and_get_output(cmd, cwd=tmp_path, stderr=None)
    assert rc == 0
    expected = ["v3.0.0 [active]", "v3.1.0", "master [installed]"]
    if program == "tt":
        expected.insert(0, "v2.11.0")
    assert output.splitlines() == expected


@pytest.mark.parametrize("all_tags", [False, True])
def test_search_hides_entrypoint_tags(tt_cmd, tmp_path, all_tags):
    """The X.Y.Z-entrypoint tags are no releases: search leaves them out
    unless --all is given."""
    git_repo = tmp_path / "sources" / "tarantool"
    git_repo.mkdir(parents=True)
    commit = [
        "git",
        "-c",
        "user.name=Test",
        "-c",
        "user.email=test@example.com",
        "commit",
        "-q",
        "--allow-empty",
        "-m",
        "test",
    ]
    for command in [
        ["git", "init", "-q"],
        commit,
        ["git", "tag", "3.8.0-entrypoint"],
        ["git", "tag", "3.8.0"],
        ["git", "tag", "3.9.0-entrypoint"],
    ]:
        rc, output = run_command_and_get_output(command, cwd=git_repo)
        assert rc == 0, output

    cmd = [tt_cmd, "binary", "search", "tarantool", "--local-repo", "sources"]
    if all_tags:
        cmd.append("--all")
    rc, output = run_command_and_get_output(cmd, cwd=tmp_path, stderr=None)
    assert rc == 0, output
    if all_tags:
        assert output.splitlines() == ["3.8.0-entrypoint", "3.8.0", "3.9.0-entrypoint", "master"]
    else:
        assert output.splitlines() == ["3.8.0", "master"]


def test_search_tarantool_without_git(tt_cmd, tmp_path, check_outage):
    """Without git, search lists the releases of rws.tarantool.org with a
    prebuilt build for the host, marked as the Git tags are, and says that
    it lists only those."""
    arch = platform.machine().lower()
    if not (
        platform.system() == "Linux"
        and arch in ("x86_64", "amd64", "aarch64", "arm64")
        and platform.libc_ver()[0] == "glibc"
    ):
        pytest.skip("No prebuilt tarantool release for this platform")
    tools = tmp_path / "tools"
    tools.mkdir()
    installed = install_version(tmp_path / ".tarantool", "tarantool", "3.7.1", active=True)
    process = subprocess.run(
        [tt_cmd, "binary", "search", "tarantool"],
        cwd=tmp_path,
        env=bare_host_env(tmp_path / "home", PATH=str(tools)),
        capture_output=True,
        text=True,
    )
    if process.returncode != 0:
        check_outage("rws", process.stderr)
    assert process.returncode == 0, process.stderr
    goarch = "amd64" if arch in ("x86_64", "amd64") else "arm64"
    assert (
        "git is not found, so only the releases of tarantool with a prebuilt build in rws "
        f"for linux/{goarch} are listed; install git to list every tag"
    ) in process.stderr
    assert "Available versions of tarantool:" in process.stderr
    versions = process.stdout.splitlines()
    assert "3.0.0" in versions
    assert "3.7.1 [active]" in versions, installed
    assert "master" not in versions
    assert all(re.fullmatch(r"3\.\d+\.\d+( \[active\])?", line) for line in versions), versions


@pytest.mark.parametrize("scope", ["project", "user", "nested-project"])
@pytest.mark.parametrize("explicit_config", [False, True])
def test_local_dir_scope_isolation(tt_cmd, tmp_path, monkeypatch, scope, explicit_config):
    project = tmp_path / "project"
    child = project / "child"
    child.mkdir(parents=True)
    user_home = tmp_path / "home"
    user_home.mkdir()
    data_home = tmp_path / "user data"
    monkeypatch.setenv("HOME", str(user_home))
    monkeypatch.setenv("XDG_DATA_HOME", str(data_home))
    if platform.system() == "Darwin":
        user_root = user_home / "Library" / "Application Support" / "tarantool"
    else:
        user_root = data_home / "tarantool"

    versions = ["1.2.0-0-gaaaaaaa", "1.3.0-0-gbbbbbbb", "1.4.0-0-gccccccc"]
    local_repo = tmp_path / "archives"
    local_repo.mkdir()
    for version in versions:
        (local_repo / f"tcm-{version}.linux.amd64.tar.gz").touch()

    install_version(project / ".tarantool", "tcm", versions[0])
    install_version(project / ".tarantool", "tcm", versions[1], active=True)
    install_version(user_root, "tcm", versions[0], active=True)
    install_version(user_root, "tcm", versions[2])
    install_version(tmp_path / ".tarantool", "tcm", versions[2], active=True)
    install_version(project / ".tarantool", "tcm", "9.9.9-0-gddddddd")

    legacy_config = (
        "env:\n  bin_dir: legacy-bin\n  inc_dir: legacy-inc\nrepo:\n  distfiles: wrong-repo\n"
    )
    for directory in [tmp_path, project, child]:
        (directory / config_name).write_text(legacy_config)
    foreign_config = tmp_path / "legacy" / config_name
    foreign_config.parent.mkdir()
    foreign_config.write_text(legacy_config)

    cwd = child if scope == "nested-project" else project
    selected_scope = "project" if scope == "nested-project" else scope
    cmd = [tt_cmd]
    env = None
    if explicit_config:
        # A tt.yaml named outright, as TT_CLI_CFG named it, is not read either.
        env = dict(os.environ, TT_CLI_CFG=str(foreign_config))
    cmd.extend(
        [
            "binary",
            "--scope",
            selected_scope,
            "search",
            "tcm",
            "--local-dir",
            os.path.relpath(local_repo, cwd),
        ],
    )
    rc, output = run_command_and_get_output(cmd, cwd=cwd, stderr=None, env=env)
    assert rc == 0
    labels = {
        "project": [" [installed]", " [active]", ""],
        "user": [" [active]", "", " [installed]"],
        "nested-project": ["", "", ""],
    }[scope]
    assert output.splitlines() == [version + label for version, label in zip(versions, labels)]
    assert not (child / ".tarantool").exists()


@pytest.mark.parametrize("program", ["tarantool", "tt", "tarantool-ee", "tcm"])
def test_missing_local_repo(tt_cmd, tmp_path, program):
    # An explicit missing directory stays empty even if the old default has bundles.
    distfiles = tmp_path / "distfiles"
    distfiles.mkdir()
    (distfiles / "tcm-1.3.0-0-gbbbbbbb.linux.amd64.tar.gz").touch()
    local_flag = "--local-dir" if program in ("tarantool-ee", "tcm") else "--local-repo"
    cmd = [tt_cmd, "binary", "search", program, local_flag, "missing"]
    rc, output = run_command_and_get_output(cmd, cwd=tmp_path, stderr=None)
    assert rc == 0
    assert output == ""
    assert not (tmp_path / ".tarantool").exists()


def test_local_dir_flag_requires_directory(tt_cmd, tmp_path):
    rc, output = run_command_and_get_output(
        [tt_cmd, "binary", "search", "tcm", "--local-dir"],
        cwd=tmp_path,
    )
    assert rc != 0
    assert "flag needs an argument" in output
