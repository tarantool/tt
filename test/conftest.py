import itertools
import os
import platform
import shutil
import signal
import subprocess
from pathlib import Path

import etcd_helper
import psutil
import pytest
import tt_helper
import yaml
from external_service import OutageCheck
from pytest import TempPathFactory
from vshard_cluster import VshardCluster

import utils

pytest_plugins = ["tls_helper"]


# ######## #
# Fixtures #
# ######## #
_outage = pytest.StashKey[OutageCheck]()


@pytest.fixture
def check_outage(request):
    # The item survives a rerun, unlike the fixtures of the failed attempt.
    check = request.node.stash.setdefault(_outage, OutageCheck())

    def confirm(service, output):
        if not os.getenv("TT_CI_RESULTS"):
            return
        reason = check.confirm(service, output, getattr(request.node, "execution_count", 1))
        if reason:
            request.node.user_properties.append(("outage", reason))
            pytest.skip(f"External service unavailable: {reason}")

    return confirm


@pytest.fixture(scope="session", autouse=True)
def sigterm_handler():
    # pytest finalizers don't run on SIGTERM.
    # Intercept SIGTERM and send SIGINT instead.
    # https://github.com/pytest-dev/pytest/issues/5243
    original = signal.signal(signal.SIGTERM, signal.getsignal(signal.SIGINT))
    yield
    signal.signal(signal.SIGTERM, original)


@pytest.fixture(autouse=True)
def stop_leftover_instances(tt_cmd, tmp_path):
    """Stop the instances the test left running under its tmp_path, also
    when it failed before it stopped them, so that their ports are free for
    the tests after it. It is torn down after the fixtures of the test."""
    yield
    targets = utils.stop_leftover_instances(tt_cmd, tmp_path)
    if targets:
        print(f"stopped the instances the test left running: {', '.join(targets)}")


@pytest.fixture(scope="session", autouse=True)
def stop_leftover_session_instances(tt_cmd, tmp_path_factory):
    """Stop the instances that the fixtures of a module or the session left
    running under the base temporary directory."""
    yield
    utils.stop_leftover_instances(tt_cmd, tmp_path_factory.getbasetemp())


def pytest_addoption(parser) -> None:
    parser.addoption(
        "--tt-cmd",
        metavar="TT_CMD",
        type=Path,
        help="Use precompiled `tt` version (don't build from source)",
    )
    parser.addoption(
        "--update-testdata",
        metavar="TEST_PATH",
        type=Path,
        help='Update "golden" data files for specified test(s)',
    )


@pytest.fixture(scope="session")
def tmp_path_factory(request: pytest.FixtureRequest) -> TempPathFactory:
    """Root the temporary directory where a unix socket path still fits.

    Overrides pytest's own fixture on macOS only. Tests that boot an instance
    have it listen on <tmp_path>/<app>/var/run/<instance>/tarantool.sock, and
    macOS caps a socket path at 104 bytes (sun_path) where Linux allows 108.
    pytest builds tmp_path as
    $TMPDIR/pytest-of-<user>/pytest-<n>/<test name cut to 30 chars>, and on
    macOS $TMPDIR alone is a ~50 byte path under /var/folders, so the socket
    overruns the cap and the test fails in two ways that name neither the cap
    nor the path: the instance dies binding it with EADDRINUSE, because what is
    left after the truncation is a directory that already exists, and tt fails
    to dial it with EINVAL.

    /tmp/tt-<pid> leaves the whole path under 90 bytes and stays unique between
    concurrent runs. An explicit --basetemp still wins, and Linux keeps pytest's
    own directory: its default is short enough and its cap is higher, so CI runs
    exactly as before.
    """
    config = request.config
    if platform.system() != "Darwin" or config.option.basetemp is not None:
        return config._tmp_path_factory

    config.option.basetemp = Path("/tmp") / f"tt-{os.getpid()}"

    return TempPathFactory.from_config(config, _ispytest=True)


@pytest.fixture(scope="module")
def update_testdata(request: pytest.FixtureRequest) -> bool:
    """
    True if test module should update test data files.
    This fixture depends on the value of `--update-testdata` path specified.
    If current test module is relative to the path, it should rebuild own test data files.
    """
    val = request.config.getoption("--update-testdata")
    if val is None or not isinstance(val, Path):
        return False
    return request.node.path.is_relative_to(val.resolve())


@pytest.fixture(scope="session")
def tt_cmd(tmp_path_factory: TempPathFactory, request: pytest.FixtureRequest) -> Path:
    tt_path = request.config.getoption("--tt-cmd")
    if tt_path is not None:
        if tt_path.is_file() and os.access(tt_path, os.X_OK):
            return tt_path.resolve()
        pytest.fail(
            f"Invalid '--tt-cmd' option: {tt_path}. "
            "It should be a path to the precompiled `tt` binary.",
        )

    tt_build_dir = tmp_path_factory.mktemp("tt_build")
    tt_base_path = os.path.realpath(os.path.join(os.path.dirname(__file__), ".."))
    tt_path = tt_build_dir / "tt"

    build_env = os.environ.copy()
    build_env["TTEXE"] = str(tt_path)  # spell-checker:ignore TTEXE

    process = subprocess.run(["mage", "-v", "build"], cwd=tt_base_path, env=build_env, text=True)
    assert process.returncode == 0, "Failed to build Tarantool CLI executable"

    process = subprocess.run([tt_path, "version"], cwd=tt_base_path, text=True)
    assert process.returncode == 0, "Failed to check Tarantool CLI version"

    return tt_path


@pytest.fixture()
def tmpdir_with_cfg(tmp_path):
    """The temporary directory of the test, as a string. It held the tt.yaml
    of a tt environment once; tt reads none now, and the directory is just
    where the test puts its projects."""
    return tmp_path.as_posix()


@pytest.fixture(scope="session")
def tmpdir_with_tarantool(tt_cmd, tmp_path_factory):
    """A directory with a Tarantool and its headers in its project scope.

    The tests that take it are about finding a tarantool that is not on PATH,
    not about building one: a release with a prebuilt archive is installed
    where there is one, and a dynamic build from source, the quicker one,
    elsewhere. The build took 107 s in CI."""
    tmpdir = tmp_path_factory.mktemp("tarantool_env")

    prebuilt = (
        platform.system() == "Linux"
        and platform.machine().lower() in ("x86_64", "amd64", "aarch64", "arm64")
        and platform.libc_ver()[0] == "glibc"
    )
    cmd = [tt_cmd, "binary", "--scope", "project", "install", "-f", "tarantool"]
    cmd += ["3.7.1"] if prebuilt else ["--source-build", "--dynamic"]
    p = subprocess.run(cmd, cwd=tmpdir)
    assert p.returncode == 0

    return tmpdir


@pytest.fixture(scope="session")
def tarantool_prefix(tmpdir_with_tarantool):
    return tmpdir_with_tarantool / ".tarantool"


@pytest.fixture(scope="session")
def etcd_session(request, tmp_path_factory):
    tmpdir = tmp_path_factory.mktemp("etcd")
    host = "localhost"
    port = 12388
    etcd_instance = etcd_helper.EtcdInstance(host, port, tmpdir)

    def stop_etcd_children():
        etcd_instance.stop()

        # Additionally, we stop all etcd children;
        # Finalizer may execute while etcd is starting.
        me = psutil.Process()
        utils.kill_procs(list(filter(lambda p: p.name() == "etcd", me.children())))

    request.addfinalizer(stop_etcd_children)
    etcd_instance.start()

    return etcd_instance


@pytest.fixture(scope="function")
def etcd(etcd_session):
    etcd_session.truncate()
    return etcd_session


@pytest.fixture
def tcs_params():
    return utils.make_tcs_params(dict())


@pytest.fixture(scope="function")
def tcs(request, tmp_path, tcs_params):
    if not utils.is_tarantool_ee():
        pytest.skip()

    test_app_dir = request.path.parent / "test_tcs_app"

    inst = utils.TarantoolTestInstance(
        test_app_dir / "config.yaml",
        test_app_dir,
        "",
        tmp_path,
    )
    inst.start(
        connection_test=tcs_params.get("connection_test"),
        connection_test_user=tcs_params.get("connection_test_user"),
        connection_test_password=tcs_params.get("connection_test_password"),
        instance_name=tcs_params.get("instance_name"),
        instance_host=tcs_params.get("instance_host"),
        instance_port=tcs_params.get("instance_port"),
    )
    request.addfinalizer(lambda: inst.stop())

    # The listener comes up before the config.storage role defines its
    # functions, which takes a while longer on older Enterprise releases.
    def storage_ready():
        try:
            conn = inst.conn()
            try:
                conn.call("config.storage.get", "/")
            finally:
                conn.close()
        except Exception:
            return False
        return True

    assert utils.wait_event(10, storage_ready), "config.storage did not start"
    return inst


# Creates tt environment with tnt 3 vshard cluster app.
@pytest.fixture(scope="session")
def vshard_app_session(tt_cmd, tmp_path_factory) -> VshardCluster:
    tmpdir = tmp_path_factory.mktemp("vshard_tt_env_session")
    cluster_app = VshardCluster(tt_cmd, tmpdir, "vshard_app")
    cluster_app.build()
    return cluster_app


@pytest.fixture
def vshard_app(tt_cmd, tmp_path, vshard_app_session) -> VshardCluster:
    copied_env = shutil.copytree(
        vshard_app_session.env_dir,
        tmp_path,
        symlinks=True,
        dirs_exist_ok=True,
    )
    app = VshardCluster(tt_cmd, copied_env, vshard_app_session.app_name)
    yield app
    # Stop the cluster also when the test failed before it stopped it.
    app.stop(check=False)


@pytest.fixture(scope="function")
def tt(tt_cmd, tmpdir_with_cfg):
    tt_ = tt_helper.Tt(tt_cmd, Path(tmpdir_with_cfg))
    yield tt_
    tt_.run("instance", "stop", "-y")


@pytest.fixture(scope="function")
def tt_path(tmp_path, request):
    """Copy the project the tt_app mark names into the test directory, as a
    directory named app_name, the name of the application when the project
    has no manifest, and return its path."""
    mark_app = request.node.get_closest_marker("tt_app")
    app_path = mark_app.kwargs["app_path"]
    if not os.path.isabs(app_path):
        app_path = os.path.join(os.path.dirname(request.path), app_path)
    assert os.path.isdir(app_path), f"{app_path}: a project is a directory"
    app_name = mark_app.kwargs.get("app_name", os.path.basename(app_path))
    return shutil.copytree(app_path, tmp_path / app_name)


@pytest.fixture(scope="function")
def tt_instances(tt_path, request):
    mark_app = request.node.get_closest_marker("tt_app")
    instances = mark_app.kwargs.get("instances")
    app_name = os.path.basename(tt_path)
    assert instances is not None
    return list(map(lambda x: f"{app_name}:{x}", instances))


@pytest.fixture(scope="function")
def tt_running_targets(request):
    mark_app = request.node.get_closest_marker("tt_app")
    return mark_app.kwargs.get("running_targets", [])


@pytest.fixture(scope="function")
def tt_post_start(request):
    mark_app = request.node.get_closest_marker("tt_app")
    return mark_app.kwargs.get("post_start")


@pytest.fixture(scope="function")
def tt_app(tt, tt_path, tt_instances, tt_running_targets, tt_post_start):
    app = tt_helper.TtApp(tt, tt_path, tt_instances)
    tt.work_dir = app.work_dir
    if tt_running_targets:
        # One start for all the targets: it waits for its instances to be
        # up, and the instances of a replica set bootstrap together.
        p = tt.run("instance", "start", *tt_running_targets)
        assert p.returncode == 0, p.stdout
    app.running_instances = app.instances_of(*tt_running_targets)
    assert tt_helper.wait_status(5, app, app.running_instances, ["RUNNING"])
    if tt_post_start is not None:
        tt_post_start(app)
    yield app


# Fixture to be used to avoid port collision in different tarantool instances.
@pytest.fixture(scope="session")
def port_factory():
    # It is expected that step by step existent tests with hardcoded ports
    # are adapted to use this fixture. It is also planned that the new tests
    # are able to be run in parallel so for now let's start far beyond the
    # default 3301 that is widely used in existent tests to avoid collision.
    ports = itertools.count(5501)

    def _port_factory():
        return next(ports)

    return _port_factory


@pytest.fixture
def cluster_params():
    return tt_helper.make_cluster_params(dict())


@pytest.fixture
def cluster(request, tt, cluster_params, port_factory):
    input_params = [
        cluster_params["num_replicasets"],
        cluster_params["num_replicas"],
        cluster_params["username"],
        cluster_params["password"],
    ]
    app = tt_helper.TtCluster(tt, cluster_params["app_name"], input_params)
    request.addfinalizer(lambda: app.stop("--yes"))
    app.update_ports(cluster_params["host"], port_factory)

    return app


@pytest.fixture
def config_storage_type():
    return None


@pytest.fixture
def config_storage(request, config_storage_type):
    assert config_storage_type is not None, "'config_storage_type' parameter is missing"
    cs = request.getfixturevalue(config_storage_type)
    if config_storage_type == "etcd":
        cs.enable_auth()
    yield cs
    if config_storage_type == "etcd":
        cs.disable_auth()


@pytest.fixture
def cluster_supervised(request, tt, cluster, config_storage):
    if not utils.is_tarantool_ee():
        pytest.skip("supervised failover requires Tarantool Enterprise")

    creds = f"{config_storage.connection_username}:{config_storage.connection_password}@"
    uri = f"http://{creds}{config_storage.host}:{config_storage.port}/prefix"

    # Setup supervised cluster.
    cluster.update_config_leaves(
        {
            "credentials": {
                "users": {
                    "replicator": {
                        "privileges": [
                            {
                                "permissions": ["execute"],
                                "lua_call": ["failover.execute"],
                            },
                        ],
                    },
                },
            },
            # Remove leader option (to be managed by coordinator).
            "groups": {
                group_name: {
                    "replicasets": {rs_name: {"leader": None} for rs_name in group["replicasets"]},
                }
                for group_name, group in cluster.config["groups"].items()
            },
            "replication": {"failover": "supervised"},
            "failover": {
                "probe_interval": 1,
                "renew_interval": 1,
                "lease_interval": 5,
                "stateboard": {"renew_interval": 1},
            },
        },
    )
    # Provide more information in case of test failure.
    print(f"cluster.config:\n{yaml.dump(cluster.config)}")

    p = tt.run("cluster", "publish", "--yes", uri, cluster.config_path)
    assert p.returncode == 0

    cluster.config = {"config": config_storage.cconfig}
    # Provide more information in case of test failure.
    print(f"cluster.config:\n{yaml.dump(cluster.config)}")

    # Start cluster.
    p = cluster.start()
    assert p.returncode == 0
    assert cluster.wait_for_running(10)

    cluster.config_storage = config_storage

    # Launch failover coordinator.
    coordinator = subprocess.Popen(["tarantool", "--failover", "--config", cluster.config_path])
    request.addfinalizer(lambda: coordinator.kill())

    return cluster


@pytest.fixture(scope="session", autouse=True)
def docker_cleanup():
    yield
    if shutil.which("docker") is not None and os.getenv("TT_ENABLE_DOCKER_CLEANUP") is not None:
        cmd = ["docker", "system", "prune", "--all", "--force", "--volumes"]
        try:
            subprocess.run(cmd, check=True)
            print("Docker system pruned (containers, images, volumes, networks).")
        except subprocess.CalledProcessError as e:
            print(f"Docker prune failed: {e}")
