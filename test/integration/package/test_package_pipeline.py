"""End-to-end coverage for `tt package build`, `pack` and `install`.

These three had Go tests but no integration suite, so nothing drove the real
binary through the cycle a user actually runs: build a project, pack it, and
install the archive somewhere else. That is what this file does, in one chain,
with each step asserting on what the previous one put on disk.

It stays offline by resolving against the fixture rock repository as a local
directory registry: `--registry` for the commands that build, and
`TT_REGISTRIES` for `tt package install`, so the environment layer is driven as
well. The archive is `--without-deps` throughout: a with-deps archive bundles
`_runtime/` and would need a Tarantool runtime in the cache, which a test
cannot assume.
"""

import json
import os
import platform
import re
import shutil
import subprocess
import tarfile
import tomllib
import zipfile
from pathlib import Path

import pytest
import yaml

from utils import bare_host_env, find_port, wait_event

try:
    import zstandard
except ImportError:  # Python 3.14 reads zstd itself; no wheel may build for it.
    zstandard = None

ROCKS_REPO = Path(__file__).parent.parent / "rocks" / "repo"

# stat is the only rock the fixture repository serves; 0.3.2-1 is its newest.
DEPENDENCY = "stat"
DEPENDENCY_VERSION = "0.3.2-1"

MANIFEST = """manifest_version = '0.1'

[package]
name = 'my-app'
include = ['README.md']

[platform]
tarantool = '>=3.0.0'
tt = '>=3.1.0'

[dependencies]
stat = '>=0.3.0'

[products.default]
components = ['lua']
default = true

[components.lua]
path = 'src'
"""


def run(tt_cmd, cwd: Path, *args: str, env: dict | None = None) -> subprocess.CompletedProcess:
    return subprocess.run(
        [str(tt_cmd), *args],
        cwd=cwd,
        capture_output=True,
        text=True,
        env=env,
    )


def registry_env(registry: Path) -> dict:
    """The environment plus TT_REGISTRIES.

    The install tests point `tt package install` at the fixture repository
    this way rather than with --registry, so the environment layer is covered
    too. The rest of the environment is inherited because resolving a rock runs
    its build, and that reaches for cmake on PATH.
    """
    return {**os.environ, "TT_REGISTRIES": str(registry)}


def archive_names(archive: Path) -> list[str]:
    """List what a .tt archive holds.

    A .tt is tar.zst, which tarfile cannot open before Python 3.14, so the
    stream is decompressed first and read in tarfile's streaming mode, since
    the decompressed stream is not seekable. Without zstandard, tarfile of
    Python 3.14 reads it.
    """
    if zstandard is None:
        with tarfile.open(archive, mode="r:zst") as tar:
            return tar.getnames()

    with archive.open("rb") as raw:
        with zstandard.ZstdDecompressor().stream_reader(raw) as stream:
            with tarfile.open(fileobj=stream, mode="r|") as tar:
                return tar.getnames()


def archive_member(archive: Path, member: str) -> str:
    """Read one file of a .tt archive as text (see archive_names)."""
    if zstandard is None:
        with tarfile.open(archive, mode="r:zst") as tar:
            return tar.extractfile(member).read().decode()

    with archive.open("rb") as raw:
        with zstandard.ZstdDecompressor().stream_reader(raw) as stream:
            with tarfile.open(fileobj=stream, mode="r|") as tar:
                for info in tar:
                    if info.name == member:
                        return tar.extractfile(info).read().decode()
    raise KeyError(member)


def make_project(root: Path, dependency: bool = True) -> Path:
    """Write the smallest project the whole cycle can run on.

    Without the dependency there is nothing to fetch: the install of its
    archive is an extraction, for the tests that are about the install itself.
    """
    (root / "src").mkdir(parents=True)
    (root / "src" / "init.lua").write_text("return {}\n")
    (root / "README.md").write_text("# my-app\n")
    manifest = MANIFEST
    if not dependency:
        manifest = manifest.replace("[dependencies]\nstat = '>=0.3.0'\n", "")
    (root / "app.manifest.toml").write_text(manifest)
    return root


def build(tt_cmd, project: Path, *args: str) -> subprocess.CompletedProcess:
    return run(tt_cmd, project, "package", "build", "--registry", str(ROCKS_REPO), *args)


def test_build_materializes_the_tree(tt_cmd, tmp_path):
    """Build lays out the package, its dependency and _version.lua, and locks."""
    project = make_project(tmp_path / "project")

    result = build(tt_cmd, project)
    assert result.returncode == 0, result.stderr

    share = project / ".rocks" / "share" / "tarantool"
    assert (share / "my-app" / "init.lua").exists()
    assert (share / "my-app" / "_version.lua").exists()
    assert (share / DEPENDENCY).is_dir(), "the declared dependency must be materialized"

    lock = project / "app.manifest.lock"
    assert lock.exists()
    assert DEPENDENCY in lock.read_text()


HELPER_MANIFEST = """manifest_version = '0.1'

[package]
name = 'my-helper'

[platform]
tarantool = '>=3.0.0'
tt = '>=3.1.0'

[components.lua]
path = '.'
include = ['*.lua']
"""


def locked_rocks(project: Path) -> dict:
    """The closure of the default product the lock pins, by rock name."""
    with (project / "app.manifest.lock").open("rb") as handle:
        lock = tomllib.load(handle)
    return {
        dep["name"]: {"version": dep["version"], "source": dep["source"]}
        for dep in lock["lock"]["products"]["default"]["dependencies"]
    }


def test_build_writes_rocks_lua(tt_cmd, tmp_path):
    """A running application reports the rocks it was built with.

    The build writes _rocks.lua of the package, the closure the lock pins: a
    registry rock and a path dependency built by tt, whose own rock carries
    no _rocks.lua. An instance of the project reads it over iproto with
    tt connect.
    """
    if shutil.which("tarantool") is None:
        pytest.skip("tarantool is not found in PATH")

    project = make_project(tmp_path / "project")
    manifest = (project / "app.manifest.toml").read_text()
    (project / "app.manifest.toml").write_text(
        manifest.replace(
            "stat = '>=0.3.0'\n",
            "stat = '>=0.3.0'\nmy-helper = { source = 'path', path = '../my-helper' }\n",
        ),
    )
    helper = tmp_path / "my-helper"
    helper.mkdir()
    (helper / "app.manifest.toml").write_text(HELPER_MANIFEST)
    (helper / "VERSION").write_text("0.3.0\n")
    (helper / "init.lua").write_text("return {}\n")

    result = build(tt_cmd, project)
    assert result.returncode == 0, result.stderr

    share = project / ".rocks" / "share" / "tarantool"
    assert (share / "my-app" / "_rocks.lua").is_file()
    assert (share / "my-helper" / "_version.lua").is_file()
    assert not (share / "my-helper" / "_rocks.lua").exists()

    expected = locked_rocks(project)
    assert expected == {
        DEPENDENCY: {"version": DEPENDENCY_VERSION, "source": "registry"},
        "my-helper": {"version": "0.3.0-1", "source": "path"},
    }

    port = find_port(3401)
    template = project / ".templates" / "default"
    template.mkdir(parents=True)
    (template / "instances.yaml").write_text('"*": {}\n')
    (template / "config.yaml").write_text(
        yaml.safe_dump(
            {
                "groups": {
                    "group001": {
                        "replicasets": {
                            "replicaset001": {
                                "instances": {
                                    "instance001": {
                                        "iproto": {"listen": [{"uri": f"127.0.0.1:{port}"}]},
                                    },
                                },
                            },
                        },
                    },
                },
            },
        ),
    )

    started = run(tt_cmd, project, "instance", "start")
    assert started.returncode == 0, started.stderr
    try:
        reported = {}

        def read_rocks():
            connected = subprocess.run(
                [str(tt_cmd), "connect", "my-app:instance001", "-f-"],
                cwd=project,
                input="return require('json').encode(require('my-app._rocks'))\n",
                capture_output=True,
                text=True,
            )
            if connected.returncode != 0:
                return False
            answer = yaml.safe_load(connected.stdout)
            if not answer or not isinstance(answer[0], str):
                return False
            reported.update(json.loads(answer[0]))
            return True

        assert wait_event(10, read_rocks, 0.2)
    finally:
        stopped = run(tt_cmd, project, "instance", "stop", "--yes")
        assert stopped.returncode == 0, stopped.stderr

    assert reported["package"]["name"] == "my-app"
    assert reported["product"] == "default"
    assert reported["rocks"] == expected


def test_new_add_build_installs_the_dependency(tt_cmd, tmp_path):
    """The first thing a user does: tt new, add a dependency, build.

    tt new writes no [products], so the dependency lands in the implicit
    product. It used to land in no product at all: the lock came out empty yet
    read as current, and the build installed nothing.
    """
    project = tmp_path / "demo"
    project.mkdir()

    assert run(tt_cmd, project, "new").returncode == 0

    added = run(tt_cmd, project, "package", "add", DEPENDENCY, "--registry", str(ROCKS_REPO))
    assert added.returncode == 0, added.stderr

    lock = (project / "app.manifest.lock").read_text()
    assert "[lock.products.default]" in lock
    assert f"name = '{DEPENDENCY}'" in lock

    built = build(tt_cmd, project)
    assert built.returncode == 0, built.stderr
    assert (project / ".rocks" / "share" / "tarantool" / DEPENDENCY).is_dir()


def test_go_luarocks_detail_is_debug(tt_cmd, tmp_path):
    """What go-luarocks logs at Info is detail: shown with -V, hidden without."""
    project = make_project(tmp_path / "project")

    quiet = build(tt_cmd, project)
    assert quiet.returncode == 0, quiet.stderr
    assert "library=go-luarocks" not in quiet.stderr

    (project / "app.manifest.lock").unlink()

    verbose = run(tt_cmd, project, "-V", "package", "build", "--registry", str(ROCKS_REPO))
    assert verbose.returncode == 0, verbose.stderr
    assert "rocks.Install: selected library=go-luarocks name=stat" in verbose.stderr


def test_build_locked_refuses_a_stale_lock(tt_cmd, tmp_path):
    """--locked is the CI gate: a manifest edited after the lock stops it."""
    project = make_project(tmp_path / "project")
    assert build(tt_cmd, project).returncode == 0

    # A comment changes nothing the lock recorded: the hash is of what the
    # manifest says, not of its bytes.
    manifest = project / "app.manifest.toml"
    manifest.write_text(manifest.read_text() + "\n# an edit after the lock was written\n")
    assert build(tt_cmd, project, "--locked").returncode == 0

    # An edit of a value does, one that pins nothing included.
    manifest.write_text(
        manifest.read_text().replace("name = 'my-app'\n", "name = 'my-app'\ndescription = 'x'\n"),
    )

    stale = build(tt_cmd, project, "--locked")
    assert stale.returncode == 1
    assert "manifest changed since the lock was written" in stale.stderr

    # Without the flag the same build re-resolves and rewrites the lock, which
    # is what makes the refusal above a property of --locked and not of the
    # edit.
    assert build(tt_cmd, project).returncode == 0
    assert build(tt_cmd, project, "--locked").returncode == 0


def test_fetch_materializes_from_the_lock(tt_cmd, tmp_path):
    """Fetch rebuilds .rocks/ from the lock alone."""
    project = make_project(tmp_path / "project")
    assert build(tt_cmd, project).returncode == 0

    rocks = project / ".rocks"
    assert (rocks / "share" / "tarantool" / DEPENDENCY).is_dir()

    # Take the tree away and put it back with fetch, which never resolves.
    subprocess.run(["rm", "-rf", str(rocks)], check=True)
    result = run(tt_cmd, project, "package", "fetch", "--registry", str(ROCKS_REPO))
    assert result.returncode == 0, result.stderr
    assert (rocks / "share" / "tarantool" / DEPENDENCY).is_dir()


LUA_C_COMPONENT = """
[components.native]
path = 'native'

[components.native.build]
backend = 'lua-c'
module = 'fast'
sources = ['fast.c']
"""


def test_build_fetch_and_pack_need_no_tarantool(tt_cmd, tmp_path):
    """A package of Lua builds, fetches and packs with no tarantool around.

    `PATH` is emptied, which is what a machine that never installed Tarantool
    looks like to tt. What needs one fails saying so: a with-deps archive with
    no Tarantool in the runtime cache to bundle, and a lua-c component, before
    anything is built, for want of the headers.
    """
    project = make_project(tmp_path / "project", dependency=False)
    (project / "VERSION").write_text("1.0.0\n")
    env = bare_host_env(tmp_path / "home", PATH="/nonexistent")
    registry = ("--registry", str(ROCKS_REPO))
    out = tmp_path / "dist"
    rock = ("--format", "rock", "--out", str(out))

    result = run(tt_cmd, project, "package", "pack", *rock, *registry, env=env)
    assert result.returncode == 0, result.stderr
    assert (out / "my-app-1.0.0-1.all.rock").is_file()

    result = run(tt_cmd, project, "package", "build", *registry, env=env)
    assert result.returncode == 0, result.stderr
    assert (project / ".rocks" / "share" / "tarantool" / "my-app" / "init.lua").is_file()

    result = run(tt_cmd, project, "package", "fetch", *registry, env=env)
    assert result.returncode == 0, result.stderr

    result = run(tt_cmd, project, "package", "pack", "--without-deps", *registry, env=env)
    assert result.returncode == 0, result.stderr

    result = run(tt_cmd, project, "package", "pack", *registry, env=env)
    assert result.returncode == 1
    assert "tt found no tarantool to bundle instead" in result.stderr

    (project / "native").mkdir()
    (project / "native" / "fast.c").write_text("#include <lua.h>\n")
    manifest = project / "app.manifest.toml"
    manifest.write_text(
        manifest.read_text().replace("components = ['lua']", "components = ['lua', 'native']")
        + LUA_C_COMPONENT,
    )

    result = run(tt_cmd, project, "package", "build", *registry, env=env)
    assert result.returncode == 2
    assert "tarantool development headers not found" in result.stderr
    assert "no tarantool to take them from" in result.stderr
    assert not (project / ".rocks" / "lib").exists()


def stub_tarantool(directory: Path, built: Path) -> Path:
    """Write a tarantool 3.3.99 into directory whose build names built as its
    prefix, as a static build and an Enterprise SDK do, and return it.

    No Tarantool released is 3.3.99, so the headers of a Tarantool installed
    on the host, in /usr of a CI runner, are never of its version, and are
    never taken for its own."""
    directory.mkdir(parents=True, exist_ok=True)
    tarantool = directory / "tarantool"
    tarantool.write_text(
        "#!/bin/sh\n"
        "echo 'Tarantool 3.3.99-0-gabcdef'\n"
        "echo 'Target: Linux-x86_64-RelWithDebInfo'\n"
        f"echo 'Build options: cmake . -DCMAKE_INSTALL_PREFIX={built} "
        "-DENABLE_BACKTRACE=TRUE'\n",
    )
    tarantool.chmod(0o755)
    return tarantool


@pytest.mark.skipif(shutil.which("cc") is None, reason="no C compiler")
def test_lua_c_takes_the_headers_beside_the_tarantool(tt_cmd, tmp_path):
    """A lua-c component compiles against the headers beside the tarantool.

    The tarantool is an Enterprise SDK, the executable and include/tarantool
    side by side, whose build names a prefix that has the headers of another
    Tarantool, as /usr of a host with a Tarantool package installed. Without
    the headers beside it the build fails before anything is built, naming
    the directories tt looked into, why the headers of the other Tarantool
    were not taken, and TT_CLI_TARANTOOL_PREFIX.
    """
    project = make_project(tmp_path / "project", dependency=False)
    (project / "VERSION").write_text("1.0.0\n")
    (project / "native").mkdir()
    (project / "native" / "fast.c").write_text(
        "#include <lua.h>\n#include <module.h>\n"
        "int luaopen_app_fast(void *L) { (void)L; return 0; }\n",
    )
    manifest = project / "app.manifest.toml"
    manifest.write_text(
        manifest.read_text().replace("components = ['lua']", "components = ['lua', 'native']")
        + LUA_C_COMPONENT,
    )

    system = tmp_path / "system"
    (system / "include" / "tarantool").mkdir(parents=True)
    (system / "include" / "tarantool" / "lua.h").write_text("/* lua.h */\n")
    (system / "include" / "tarantool" / "module.h").write_text(
        '#define PACKAGE_VERSION "3.9.0-0-g123456"\n',
    )

    sdk = tmp_path / "sdk"
    stub_tarantool(sdk, system)
    env = bare_host_env(
        tmp_path / "home",
        PATH=f"{sdk}:{os.path.dirname(shutil.which('cc'))}:/usr/bin:/bin",
    )
    registry = ("--registry", str(ROCKS_REPO))

    result = run(tt_cmd, project, "package", "build", *registry, env=env)
    assert result.returncode == 2
    assert "tarantool development headers not found" in result.stderr
    assert f"no module.h in {tmp_path}/include/tarantool, {sdk}/include/tarantool" in (
        result.stderr
    )
    assert (
        f"{system}/include/tarantool: headers of 3.9.0-0-g123456, the tarantool is 3.3.99-0-gabcdef"
        in result.stderr
    )
    assert "set TT_CLI_TARANTOOL_PREFIX" in result.stderr
    assert not (project / ".rocks" / "lib").exists()

    headers = sdk / "include" / "tarantool"
    headers.mkdir(parents=True)
    (headers / "lua.h").write_text("/* lua.h */\n")
    (headers / "module.h").write_text(
        "#define PACKAGE_VERSION_MAJOR 3\n#define PACKAGE_VERSION_MINOR 3\n"
        '#define PACKAGE_VERSION_PATCH 99\n#define PACKAGE_VERSION "3.3.99-0-gabcdef"\n',
    )

    result = run(tt_cmd, project, "package", "build", *registry, env=env)
    assert result.returncode == 0, result.stderr
    assert "the headers of Tarantool" not in result.stderr
    # A module Tarantool loads on macOS is a .dylib.
    module = "fast.dylib" if platform.system() == "Darwin" else "fast.so"
    assert (project / ".rocks" / "lib" / "tarantool" / "my-app" / module).is_file()


@pytest.mark.parametrize("formats", [("rock",), ("tt,rock", "--without-deps")], ids=["rock", "tt"])
def test_pack_rock_into_the_default_output_dir(tt_cmd, tmp_path, formats):
    """With no --out the rock lands in _build/pack, and stays there.

    _build/pack is where the rock is packed before it is redated, too; the
    packed one used to be written over the rock and removed with it, leaving
    the rockspec alone beside the path pack printed.
    """
    project = make_project(tmp_path / "project", dependency=False)
    (project / "VERSION").write_text("1.0.0\n")

    registry = ("--registry", str(ROCKS_REPO))
    result = run(tt_cmd, project, "package", "pack", "--format", *formats, *registry)
    assert result.returncode == 0, result.stderr

    out = project / "_build" / "pack"
    rock = out / "my-app-1.0.0-1.all.rock"
    assert str(Path("_build") / "pack" / rock.name) in result.stdout + result.stderr
    assert rock.is_file()
    assert (out / "my-app-1.0.0-1.rockspec").is_file()

    with zipfile.ZipFile(rock) as archive:
        infos = archive.infolist()
    assert infos
    assert {info.date_time for info in infos} == {(1980, 1, 1, 0, 0, 0)}

    # The rock leaves out the rocks the application was built with: a project
    # installing it resolves its own. The archive, which runs it, has them.
    names = {info.filename for info in infos}
    assert "lua/my-app/_version.lua" in names
    assert "lua/my-app/_rocks.lua" not in names
    if "tt,rock" in formats:
        archives = list(out.glob("*.tt"))
        assert len(archives) == 1, archives
        packed = archive_names(archives[0])
        assert any(name.endswith(".rocks/share/tarantool/my-app/_rocks.lua") for name in packed)

    assert not [entry.name for entry in out.iterdir() if entry.is_dir()]


def pack(tt_cmd, project: Path) -> Path:
    """Pack the project without dependencies and return the archive path."""
    result = run(
        tt_cmd,
        project,
        "package",
        "pack",
        "--without-deps",
        "--registry",
        str(ROCKS_REPO),
    )
    assert result.returncode == 0, result.stderr

    archives = list((project / "_build" / "pack").glob("*.tt"))
    assert len(archives) == 1, archives
    return archives[0]


def test_pack_without_deps_builds_a_portable_archive(tt_cmd, tmp_path):
    """The archive carries the package and its metadata, and nothing foreign."""
    project = make_project(tmp_path / "project")

    archive = pack(tt_cmd, project)
    # No native component and no bundled runtime, so the archive fits any
    # platform and says so in its name instead of naming one.
    assert archive.name.startswith("my-app-")
    assert archive.name.endswith("-any.tt")

    names = archive_names(archive)

    assert "app.manifest.toml" in names
    assert "app.manifest.lock" in names
    assert "VERSION" in names
    assert "README.md" in names, "[package].include must reach the archive"
    assert any(name.endswith(".rocks/share/tarantool/my-app/init.lua") for name in names), names

    # --without-deps: no runtime and no foreign rock travels along.
    assert not any(name.startswith("_runtime") for name in names), names
    assert not any(f"/{DEPENDENCY}/" in name for name in names), names

    # The fields pack fills only for a with-deps archive stay empty.
    lock = (project / "app.manifest.lock").read_text()
    assert "bundled_tarantool_version" not in lock


def host_token(tt_cmd, cwd: Path) -> str:
    """The platform token of the host, which tt version reports as <os>/<arch>."""
    result = run(tt_cmd, cwd, "version")
    assert result.returncode == 0, result.stderr

    match = re.search(r"\b(linux|darwin)/(\w+)", result.stdout)
    assert match, result.stdout
    return f"{match[1]}-{match[2]}"


def test_pack_without_deps_with_a_native_include_names_the_host(tt_cmd, tmp_path):
    """An executable in [package].include pins the archive to the host platform.

    A compiled module is not the only native file: a binary shipped beside the
    Lua carries no .so in its name, and an archive labeled any would install it
    on a platform it cannot run on.
    """
    project = make_project(tmp_path / "project")
    include = "include = ['README.md']"
    assert include in MANIFEST
    (project / "app.manifest.toml").write_text(
        MANIFEST.replace(include, "include = ['README.md', 'bin']"),
    )

    # Any small executable of the host does; true is one everywhere.
    native = shutil.which("true")
    assert native, "no true on PATH"
    (project / "bin").mkdir()
    shutil.copy(native, project / "bin" / "helper")

    archive = pack(tt_cmd, project)
    assert archive.name.endswith(f"-{host_token(tt_cmd, tmp_path)}.tt"), archive.name
    assert "bin/helper" in archive_names(archive)


def test_install_refetches_the_closure(tt_cmd, tmp_path):
    """Installing a --without-deps archive pulls its pins from the registry."""
    project = make_project(tmp_path / "project")
    archive = pack(tt_cmd, project)

    target = tmp_path / "target"
    target.mkdir()

    result = run(
        tt_cmd,
        target,
        "package",
        "install",
        str(archive),
        env=registry_env(ROCKS_REPO),
    )
    assert result.returncode == 0, result.stderr

    share = target / ".rocks" / "share" / "tarantool"
    assert (share / "my-app" / "init.lua").exists()
    assert (share / DEPENDENCY).is_dir(), "the lock's pins must be refetched"
    # The fixture's stat is a stub, where the public one is the real module: the
    # stub is what tells the rock came from the registry install was given.
    assert (share / DEPENDENCY / "init.lua").read_text() == 'return "Hello, world!"\n'

    # The metadata install records is what list and uninstall then read.
    meta = target / ".rocks" / "manifests" / "my-app"
    assert (meta / "manifest.toml").exists()
    assert (meta / "lock.toml").exists()
    assert (meta / "VERSION").exists()

    listed = run(tt_cmd, target, "package", "list", "-o", "yaml")
    assert listed.returncode == 0, listed.stderr
    assert "my-app" in listed.stdout
    assert DEPENDENCY_VERSION in listed.stdout


@pytest.mark.parametrize("given_by", ["flag", "environment"])
def test_install_refetches_from_the_given_registry(tt_cmd, tmp_path, given_by):
    """The pins are refetched from the registry the install is given, not from
    the defaults: one that serves no stat fails the install.

    Install used to drop both --registry and TT_REGISTRIES and refetch from the
    public servers, where stat is found, so every test above passed that way.
    """
    project = make_project(tmp_path / "project")
    archive = pack(tt_cmd, project)

    empty = tmp_path / "empty-registry"
    empty.mkdir()
    (empty / "manifest").write_text("commands = {}\nmodules = {}\nrepository = {}\n")

    target = tmp_path / "target"
    target.mkdir()

    if given_by == "flag":
        result = run(tt_cmd, target, "package", "install", str(archive), "--registry", str(empty))
    else:
        result = run(tt_cmd, target, "package", "install", str(archive), env=registry_env(empty))

    assert result.returncode == 1
    assert f'no version of "{DEPENDENCY}"' in result.stderr


def test_install_refuses_a_collision_without_a_flag(tt_cmd, tmp_path):
    """A second install of the same package stops instead of overwriting.

    The package has no dependency, so each install is an extraction: what is
    tested is the collision, not three refetches of the same closure.
    """
    project = make_project(tmp_path / "project", dependency=False)
    archive = pack(tt_cmd, project)

    target = tmp_path / "target"
    target.mkdir()

    first = run(tt_cmd, target, "package", "install", str(archive))
    assert first.returncode == 0, first.stderr

    again = run(tt_cmd, target, "package", "install", str(archive))
    assert again.returncode == 1
    assert "my-app" in again.stderr

    forced = run(tt_cmd, target, "package", "install", str(archive), "--force")
    assert forced.returncode == 0, forced.stderr


def git(cwd: Path, *args: str) -> str:
    result = subprocess.run(
        [
            "git",
            "-c",
            "user.name=Test",
            "-c",
            "user.email=test@example.com",
            "-c",
            "commit.gpgsign=false",
            "-c",
            "tag.gpgsign=false",
            *args,
        ],
        cwd=cwd,
        capture_output=True,
        text=True,
    )
    assert result.returncode == 0, result.stderr
    return result.stdout


@pytest.mark.parametrize("lock_tracked", [False, True], ids=["ignored", "tracked"])
@pytest.mark.parametrize("with_deps", [False, True], ids=["without-deps", "with-deps"])
def test_pack_of_a_tagged_commit_is_clean(tt_cmd, tmp_path, lock_tracked, with_deps):
    """Packing a committed and tagged project leaves its tree as it was and
    names the archive by the tag.

    The dependency is added with tt package add, so the lock is current. The
    project lock of tt, _build/tt.lock, which every command that builds
    writes its pid into, is committed in the tracked case, as it is in a
    project whose first commit came before its .gitignore: that used to mark
    every version of the project +dirty. A with-deps archive stamps the
    bundled runtime versions into its own copy of the lock, never into the
    lock of the project.
    """
    if with_deps and shutil.which("tarantool") is None:
        pytest.skip("a with-deps archive bundles the tarantool on PATH")

    project = make_project(tmp_path / "kv", dependency=False)
    manifest = project / "app.manifest.toml"
    manifest.write_text(manifest.read_text().replace("tt = '>=3.1.0'", "tt = '>=3.0.0'"))

    git(project, "init", "-q")
    ignored = ".rocks/\n_build/\n.tarantool/\n"
    if not lock_tracked:
        (project / ".gitignore").write_text(ignored)

    added = run(tt_cmd, project, "package", "add", DEPENDENCY, "--registry", str(ROCKS_REPO))
    assert added.returncode == 0, added.stderr
    assert (project / "app.manifest.lock").is_file()

    if lock_tracked:
        assert (project / "_build" / "tt.lock").is_file()
        git(project, "add", "app.manifest.toml", "app.manifest.lock", "src", "README.md")
        git(project, "add", "-f", "_build/tt.lock")
        (project / ".gitignore").write_text(ignored)
    git(project, "add", "-A")
    git(project, "commit", "-q", "-m", "kv")
    git(project, "tag", "v1.0.0")
    assert git(project, "status", "--porcelain") == ""

    args = ["package", "pack", "--registry", str(ROCKS_REPO)]
    if not with_deps:
        args.append("--without-deps")
    result = run(tt_cmd, project, *args)
    assert result.returncode == 0, result.stderr

    assert git(project, "status", "--porcelain") == ""
    archives = list((project / "_build" / "pack").glob("*.tt"))
    assert len(archives) == 1, archives
    assert archives[0].name.startswith("my-app-1.0.0-"), archives[0].name
    assert "+dirty" not in archives[0].name
    assert "bundled_" not in (project / "app.manifest.lock").read_text()


@pytest.mark.skipif(shutil.which("tarantool") is None, reason="bundles the tarantool on PATH")
def test_install_takes_the_tt_pack_bundled(tt_cmd, tmp_path):
    """What pack bundles to satisfy [platform].tt, install accepts for the same
    requirement of the project it installs into, and lays it as a tt binary
    installation tt binary lists.

    The tt under test is bundled, since no runtime cache holds one. A tt
    built from a prerelease tag, 3.0.0-alpha.2, satisfies ">=3.0.0" by its
    core version, with a warning on both sides: pack bundled it and install
    refused it, and once allowed in, it named no installation tt binary list
    could read.
    """
    project = make_project(tmp_path / "project", dependency=False)
    manifest = project / "app.manifest.toml"
    manifest.write_text(manifest.read_text().replace("tt = '>=3.1.0'", "tt = '>=3.0.0'"))

    result = run(tt_cmd, project, "package", "pack", "--registry", str(ROCKS_REPO))
    assert result.returncode == 0, result.stderr
    archives = list((project / "_build" / "pack").glob("*.tt"))
    assert len(archives) == 1, archives

    lock = archive_member(archives[0], "app.manifest.lock")
    match = re.search(r"^bundled_tt_version = '([^']+)'$", lock, re.MULTILINE)
    assert match, lock
    bundled = match[1]
    prerelease = "-" in bundled or "+" in bundled
    warning = f"tt {bundled}, a prerelease build"
    assert (warning in result.stderr) == prerelease, result.stderr

    host = tmp_path / "host"
    host.mkdir()
    (host / "app.manifest.toml").write_text(
        MANIFEST.replace("name = 'my-app'", "name = 'host'")
        .replace("tt = '>=3.1.0'", "tt = '>=3.0.0'")
        .replace("include = ['README.md']\n", "")
        .replace("[dependencies]\nstat = '>=0.3.0'\n", ""),
    )

    result = run(tt_cmd, host, "package", "install", str(archives[0]))
    assert result.returncode == 0, result.stderr
    assert "does not satisfy" not in result.stderr
    assert "cannot name a tt binary installation" not in result.stderr
    assert (warning in result.stderr) == prerelease, result.stderr

    installation = host / ".tarantool" / "versions" / "tt" / f"tt_{bundled}"
    assert (installation / "tt").is_file()

    listed = run(tt_cmd, host, "binary", "list")
    assert listed.returncode == 0, listed.stderr
    assert bundled in listed.stdout


def test_pack_hints_name_commands_that_exist(tt_cmd, tmp_path):
    """The hint of a pack that found no [ee] runtime names the command that
    installs one, and that command is one tt binary install has."""
    project = make_project(tmp_path / "project", dependency=False)
    manifest = project / "app.manifest.toml"
    manifest.write_text(
        manifest.read_text().replace("tarantool = '>=3.0.0'", "tarantool = '>=3.0.0[ee]'"),
    )
    env = bare_host_env(tmp_path / "home", PATH="/nonexistent")

    result = run(tt_cmd, project, "package", "pack", "--registry", str(ROCKS_REPO), env=env)
    assert result.returncode == 1
    assert "install one with tt binary install tarantool <version>ee," in result.stderr
    assert "tarantool-ee" not in result.stderr

    for program in ("tarantool", "tt"):
        result = run(tt_cmd, tmp_path, "binary", "install", f"{program}-ee")
        assert result.returncode != 0
        assert "unknown command" in result.stdout + result.stderr, program

        result = run(tt_cmd, tmp_path, "binary", "install", program, "--help")
        assert result.returncode == 0, result.stderr
        assert "--local-dir <dir>" in result.stdout
    assert "2.15ee --local-dir <dir>" in result.stdout


def make_template_project(root: Path, name: str, instances: str) -> Path:
    """Write a project without dependencies, which packs offline, whose
    template name has the instance description instances and no config."""
    (root / "src").mkdir(parents=True)
    (root / "src" / "init.lua").write_text("return {}\n")
    (root / "app.manifest.toml").write_text(
        MANIFEST.replace("include = ['README.md']\n", "").replace(
            "[dependencies]\nstat = '>=0.3.0'\n",
            "",
        ),
    )
    template = root / ".templates" / name
    template.mkdir(parents=True)
    (template / "instances.yaml").write_text(instances)
    return root


def test_pack_carries_a_template_without_config(tt_cmd, tmp_path):
    """A template of instances that run their scripts and of external
    processes alone needs no config.yaml, as the pair it makes needs none: it
    is packed as it is."""
    project = make_template_project(
        tmp_path / "project",
        "default",
        "legacy-1:\n  script: init.lua\nworker-1:\n  binary: ./bin/worker\n",
    )

    names = archive_names(pack(tt_cmd, project))

    assert any(name.endswith(".templates/default/instances.yaml") for name in names), names
    assert not any(name.endswith(".templates/default/config.yaml") for name in names), names


def test_pack_refuses_a_template_missing_its_config(tt_cmd, tmp_path):
    """A template with a Tarantool instance of the cluster config needs
    config.yaml next to its description."""
    project = make_template_project(
        tmp_path / "project",
        "default",
        "storage-1:\nlegacy-1:\n  script: init.lua\n",
    )

    result = run(
        tt_cmd,
        project,
        "package",
        "pack",
        "--without-deps",
        "--registry",
        str(ROCKS_REPO),
    )

    assert result.returncode == 1
    assert ".templates/default" in result.stderr
    assert 'missing config.yaml to configure its Tarantool instances "storage-1"' in result.stderr
    assert not list((project / "_build" / "pack").glob("*.tt"))


def test_pack_warns_about_an_app_file_it_does_not_carry(tt_cmd, tmp_path):
    """A template whose config loads app.file: init.lua runs in the project,
    and not from the package installed from its archive, which carries no
    init.lua of the root: pack says so, and how to fix it. Once init.lua is
    in [package].include, the archive carries it, and the warning is gone."""
    project = make_template_project(tmp_path / "project", "default", "instance-001:\n")
    (project / "init.lua").write_text("return {}\n")
    (project / ".templates" / "default" / "config.yaml").write_text(
        "app:\n  file: init.lua\n"
        "groups:\n  g:\n    replicasets:\n      r:\n        instances:\n"
        "          instance-001: {}\n",
    )
    warning = (
        ".templates/default/config.yaml: app.file init.lua is not in the archive, so the "
        "package installed from it cannot load it; load the code from .rocks/ with "
        'app.module: my-app, or add "init.lua" to [package].include'
    )

    args = ["package", "pack", "--without-deps", "--registry", str(ROCKS_REPO)]
    result = run(tt_cmd, project, *args)
    assert result.returncode == 0, result.stderr
    assert warning in result.stderr
    archive = next((project / "_build" / "pack").glob("*.tt"))
    assert "init.lua" not in archive_names(archive)

    manifest = project / "app.manifest.toml"
    manifest.write_text(
        manifest.read_text().replace("[platform]", "include = ['init.lua']\n\n[platform]"),
    )
    result = run(tt_cmd, project, *args)
    assert result.returncode == 0, result.stderr
    assert "app.file" not in result.stderr
    assert "init.lua" in archive_names(next((project / "_build" / "pack").glob("*.tt")))
