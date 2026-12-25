import os
import pty
import re
import shutil
import signal
import subprocess
import time

import pytest
import tarantool
import yaml

from utils import (
    cluster_config_file,
    env_with,
    find_ports,
    is_tarantool_ee,
    run_command_and_get_output,
    run_command_with_tty,
    wait_event,
)


def copy_app(tmpdir, app_name):
    """Copy the project app_name into tmpdir."""
    app_path = os.path.join(tmpdir, app_name)
    shutil.copytree(os.path.join(os.path.dirname(__file__), app_name), app_path)


def app_cmd(tt_cmd, _tmpdir, _app_name):
    """Return the start of a command acting on the project app_name: it
    runs in the project directory, where the application is found."""
    return [tt_cmd]


def published_line(source, where, instance=None):
    """Return what tt cluster publish says once it has published source into
    where, a file or a config storage: as the cluster config, or as the
    config of instance."""
    target = f"the cluster config in {where}"
    if instance is not None:
        target = f'the config of the instance "{instance}" in {where}'
    return f"   • Published {source} as {target}.\n"


def config_file(path):
    """Return how tt cluster publish names the cluster config file at path."""
    return os.path.realpath(path)


def config_storage(instance_name, instance, key=None):
    """Return how tt cluster publish names the config storage instance runs,
    "etcd" or "tcs" as instance_name says, under the prefix /prefix."""
    kind = "etcd" if instance_name == "etcd" else "Tarantool config storage"
    where = f'{kind} http://{instance.host}:{instance.port}, prefix "/prefix"'
    if key is not None:
        where += f', key "{key}"'
    return where


valid_cluster_cfg = r"""groups:
  group-001:
    replicasets:
      replicaset-001:
        instances:
          master:
            database:
              mode: rw
            iproto:
              listen:
                - uri: 127.0.0.1:3301
"""

invalid_cluster_cfg = r"""groups:
  group-001:
    replicasets:
      replicaset-001:
        instances:
          master:
            database:
              mode: any
            iproto:
              listen:
                - uri: 127.0.0.1:3301
"""

# The second instance test_simple_app describes: a config published into its
# pair keeps every instance of the description.
storage_instance_cfg = r"""          storage:
            iproto:
              listen:
                - uri: 127.0.0.1:3302
"""

valid_instance_cfg = r"""database:
  mode: rw
iproto:
  listen:
    - uri: 127.0.0.1:3303
"""

invalid_instance_cfg = r"""database:
  mode: any
iproto:
  listen:
    - uri: 127.0.0.1:3303
"""


def test_cluster_publish_in_place(tt_cmd, tmp_path):
    # Publishing to the application of the project replaces the cluster
    # config of its pair.
    env_path = tmp_path / "app"
    pair_dir = env_path / os.path.dirname(cluster_config_file)
    pair_dir.mkdir(0o755, parents=True)

    with open(pair_dir / "instances.yaml", "w") as f:
        f.write("master:\n")
    with open(env_path / cluster_config_file, "w") as f:
        f.write(valid_cluster_cfg)

    cfg = valid_cluster_cfg.replace("3301", "3311")
    with open(env_path / "cfg.yml", "w") as f:
        f.write(cfg)

    publish_cmd = [tt_cmd, "cluster", "publish", "--yes", "app", "cfg.yml"]
    publish_process = subprocess.Popen(
        publish_cmd,
        cwd=env_path,
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = publish_process.stdout.read()
    assert published_line("cfg.yml", config_file(env_path / cluster_config_file)) == publish_output

    with open(env_path / cluster_config_file) as f:
        assert f.read() == cfg


@pytest.mark.parametrize("target", ["app", "app:master"])
def test_cluster_publish_confirmation(tt_cmd, tmp_path, target):
    """tt cluster publish asks before it writes a config, naming the file
    it writes into: without a terminal and without --yes it fails, pointing
    at --yes, and writes nothing; a no on the terminal writes nothing and is
    no failure; a yes writes the config, and says what went where."""
    env_path = tmp_path / "app"
    pair_dir = env_path / os.path.dirname(cluster_config_file)
    pair_dir.mkdir(0o755, parents=True)
    (pair_dir / "instances.yaml").write_text("master:\n")
    config = env_path / cluster_config_file
    config.write_text(valid_cluster_cfg)
    instance = None if target == "app" else "master"
    source = valid_cluster_cfg if instance is None else valid_instance_cfg
    (env_path / "cfg.yml").write_text(source)
    publish_cmd = [tt_cmd, "cluster", "publish", target, "cfg.yml"]

    rc, out = run_command_and_get_output(publish_cmd, cwd=env_path, input="y\n")
    assert rc == 1, out
    assert "the standard input is not a terminal; pass --yes" in out
    assert "[y/n]" not in out
    assert config.read_text() == valid_cluster_cfg

    question = (
        f"Confirm publish of cfg.yml, which replaces the cluster config in {config_file(config)}"
        if instance is None
        else f'Confirm publish of cfg.yml, which sets the config of the instance "master" in '
        f"{config_file(config)}"
    )
    rc, out = run_command_with_tty(publish_cmd, "n\n", cwd=env_path)
    assert rc == 0, out
    assert out == f"{question} [y/n]:    • Publish is cancelled.\n"
    assert config.read_text() == valid_cluster_cfg

    rc, out = run_command_with_tty(publish_cmd, "y\n", cwd=env_path)
    assert rc == 0, out
    assert out == f"{question} [y/n]: " + published_line("cfg.yml", config_file(config), instance)
    if instance is None:
        assert config.read_text() == source
    else:
        assert "127.0.0.1:3303" in config.read_text()


def test_cluster_publish_uri_confirmation(tt_cmd, tmp_path, etcd):
    """tt cluster publish to a config storage by its URI asks as well: without
    a terminal and without --yes nothing goes into the storage; with --yes the
    config goes there, and the storage is named."""
    conn = etcd.conn()
    (tmp_path / "src.yaml").write_text(valid_cluster_cfg)
    uri = f"{etcd.endpoint}/prefix?timeout=5"

    rc, out = run_command_and_get_output(
        [tt_cmd, "cluster", "publish", uri, "src.yaml"],
        cwd=tmp_path,
        input="y\n",
    )
    assert rc == 1, out
    assert "the standard input is not a terminal; pass --yes" in out
    assert conn.get("/prefix/config/all")[0] is None

    rc, out = run_command_and_get_output(
        [tt_cmd, "cluster", "publish", "--yes", uri, "src.yaml"],
        cwd=tmp_path,
    )
    assert rc == 0, out
    assert published_line("src.yaml", config_storage("etcd", etcd)) == out
    assert conn.get("/prefix/config/all")[0].decode() == valid_cluster_cfg


@pytest.mark.parametrize("scope", ["user", "system"])
def test_cluster_publish_installed(tt_cmd, tmp_path, scope):
    # tt cluster publish does not write into the installed version of an
    # application: it points at the pair of the host, which it writes into
    # once there is one.
    root = tmp_path / scope
    version = root / "versions" / "myapp" / "myapp_1.0.0"
    template = version / os.path.dirname(cluster_config_file)
    template.mkdir(parents=True)
    (template / "instances.yaml").write_text("master:\n")
    (version / cluster_config_file).write_text(valid_cluster_cfg)
    (root / "apps").mkdir()
    os.symlink(version, root / "apps" / "myapp")

    other = "user" if scope == "system" else "system"
    env = dict(
        os.environ,
        **{
            f"TT_{scope.upper()}_ROOT": str(root),
            f"TT_{other.upper()}_ROOT": str(tmp_path / other),
        },
    )
    cfg = valid_cluster_cfg.replace("3301", "3311")
    (tmp_path / "cfg.yml").write_text(cfg)
    publish_cmd = [tt_cmd, "cluster", "publish", "--yes", "--scope", scope, "myapp", "cfg.yml"]

    rc, out = run_command_and_get_output(publish_cmd, cwd=tmp_path, env=env)
    assert rc == 1
    assert "tt does not write into an installed version" in out
    assert str(root / "etc" / "myapp") in out
    assert "publish to a config storage by its URI" in out
    assert (version / cluster_config_file).read_text() == valid_cluster_cfg

    host = root / "etc" / "myapp"
    host.mkdir(parents=True)
    (host / "instances.yaml").write_text("master:\n")
    (host / "config.yaml").write_text(valid_cluster_cfg)

    rc, out = run_command_and_get_output(publish_cmd, cwd=tmp_path, env=env)
    assert rc == 0, out
    assert (host / "config.yaml").read_text() == cfg
    assert (version / cluster_config_file).read_text() == valid_cluster_cfg


@pytest.mark.parametrize("app_name", ["test_simple_app"])
def test_cluster_publish_no_configuration(tt_cmd, tmpdir_with_cfg, app_name):
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    publish_cmd = [
        *app_cmd(tt_cmd, tmpdir, app_name),
        "cluster",
        "publish",
        "--yes",
        app_name,
        "not_exist.yaml",
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    expected = (
        r'   ⨯ failed to read path "not_exist.yaml": '
        + "open not_exist.yaml: no such file or directory"
    )
    assert expected in publish_output


def test_cluster_publish_no_app(tt_cmd, tmpdir_with_cfg):
    tmpdir = tmpdir_with_cfg

    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_cluster_cfg)

    publish_cmd = [tt_cmd, "cluster", "publish", "--yes", "non_exist", "src.yaml"]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=tmpdir,
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    assert 'unable to resolve the application "non_exist": application not found' in (
        publish_output
    )


@pytest.mark.parametrize(
    "app_name",
    ["test_simple_app"],
)
def test_cluster_publish_valid_cluster(tt_cmd, tmpdir_with_cfg, app_name):
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_cluster_cfg + storage_instance_cfg)

    app_path = os.path.join(tmpdir, app_name)
    dst_cfg_path = os.path.join(app_path, cluster_config_file)

    publish_cmd = [
        *app_cmd(tt_cmd, tmpdir, app_name),
        "cluster",
        "publish",
        "--yes",
        app_name,
        src_cfg_path,
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    assert published_line(src_cfg_path, config_file(dst_cfg_path)) == publish_output

    with open(dst_cfg_path, "r") as f:
        uploaded = f.read()

    assert valid_cluster_cfg + storage_instance_cfg == uploaded


def test_cluster_publish_app_to_its_storage(tt_cmd, tmp_path, etcd):
    """The pair of an application whose config.yaml points to etcd gets a
    published config in etcd, under the prefix of the reference, the first
    one into the empty storage included, and the file keeps its reference;
    the config is checked against the description all the same."""
    app_name = "test_simple_app"
    copy_app(tmp_path, app_name)
    app_path = tmp_path / app_name
    config = app_path / cluster_config_file
    reference = f"config:\n  etcd:\n    endpoints:\n      - {etcd.endpoint}\n    prefix: /myapp\n"
    config.write_text(reference)

    conn = etcd.conn()
    stored = valid_cluster_cfg + storage_instance_cfg
    src = tmp_path / "src.yaml"
    src.write_text(stored)
    rc, out = run_command_and_get_output(
        [tt_cmd, "cluster", "publish", "--yes", app_name, str(src)],
        cwd=app_path,
    )
    assert rc == 0, out
    where = f'etcd {etcd.endpoint}, prefix "/myapp" (config.etcd of {config_file(config)})'
    assert published_line(str(src), where) == out
    assert conn.get("/myapp/config/all")[0].decode() == stored
    assert config.read_text() == reference

    published = stored + "          replica: {}\n"
    src.write_text(published)
    rc, out = run_command_and_get_output(
        [tt_cmd, "cluster", "publish", "--yes", app_name, str(src)],
        cwd=app_path,
    )
    assert rc == 0, out
    assert conn.get("/myapp/config/all")[0].decode() == published
    assert config.read_text() == reference

    src.write_text(valid_cluster_cfg)
    rc, out = run_command_and_get_output(
        [tt_cmd, "cluster", "publish", "--yes", app_name, str(src)],
        cwd=app_path,
    )
    assert rc == 1
    assert '"storage" from ' in out
    assert conn.get("/myapp/config/all")[0].decode() == published


@pytest.fixture
def tcs_cluster(tmp_path):
    """Run a Tarantool config storage of three instances and return the port
    of its leader, the ports of its replicas and the processes by port."""
    if not is_tarantool_ee():
        pytest.skip("Tarantool Enterprise required")

    names = ["instance-001", "instance-002", "instance-003"]
    ports = dict(zip(names, find_ports(len(names), 4410)))
    work_dir = tmp_path / "tcs"
    work_dir.mkdir()

    with open(os.path.join(os.path.dirname(__file__), "test_tcs_app", "config.yaml")) as f:
        config = yaml.safe_load(f)
    # client has the rights tt needs to publish and no others, and operator has
    # the right to look for the leader through a replica as well.
    spaces = {"permissions": ["read", "write"], "spaces": ["config_storage", "config_storage_meta"]}
    for user, functions in [
        ("client", ["config.storage.txn"]),
        ("operator", ["config.storage.txn", "box.info"]),
    ]:
        config["credentials"]["users"][user] = {
            "password": "secret",
            "privileges": [{"permissions": ["execute"], "lua_call": functions}, spaces],
        }
    config["groups"]["group-001"]["replicasets"]["replicaset-001"]["instances"] = {
        name: {"iproto": {"listen": [{"uri": f"127.0.0.1:{port}"}]}} for name, port in ports.items()
    }
    (work_dir / "config.yaml").write_text(yaml.safe_dump(config))

    def is_read_only(port):
        """Return whether the instance is read-only, or None if it is not a
        part of the config storage yet."""
        try:
            conn = tarantool.connect("127.0.0.1", port, user="client", password="secret")
        except tarantool.Error:
            return None
        try:
            conn.call("config.storage.txn", {"on_success": [["get", "/"]]})
            conn.call("config.storage.txn", {"on_success": [["delete", "/tt-test-probe"]]})
        except tarantool.Error as err:
            return True if "read-only" in str(err) else None
        finally:
            conn.close()
        return False

    states = {}

    def is_ready():
        states.update({port: is_read_only(port) for port in ports.values()})
        return sorted(map(str, states.values())) == ["False", "True", "True"]

    processes = {}
    try:
        for name, port in ports.items():
            with open(work_dir / f"{name}.log", "w") as log:
                processes[port] = subprocess.Popen(
                    ["tarantool", "--name", name, "--config", "config.yaml"],
                    cwd=work_dir,
                    stdin=subprocess.DEVNULL,
                    stdout=log,
                    stderr=log,
                )

        assert wait_event(60, is_ready), f"the config storage did not start: {states}"
        leader = next(port for port, read_only in states.items() if not read_only)

        yield leader, [port for port in states if port != leader], processes
    finally:
        for process in processes.values():
            process.kill()
        for process in processes.values():
            process.wait()


def point_app_to_storage(app_path, prefix, ports, timeout):
    """Point config.yaml of the project in app_path to the Tarantool config
    storage at ports, and return how tt cluster publish names the storage."""
    endpoints = [
        {"uri": f"127.0.0.1:{port}", "login": "client", "password": "secret"} for port in ports
    ]
    storage = {"prefix": prefix, "timeout": timeout, "endpoints": endpoints}
    config = app_path / cluster_config_file
    config.write_text(yaml.safe_dump({"config": {"storage": storage}}))

    uris = ",".join(f"tcp://127.0.0.1:{port}" for port in ports)
    return (
        f'Tarantool config storage {uris}, prefix "{prefix}" '
        f"(config.storage of {config_file(config)})"
    )


def stored_config(tt_cmd, port, prefix):
    """Return the cluster config the config storage at port keeps under
    prefix."""
    rc, out = run_command_and_get_output(
        [tt_cmd, "cluster", "show", f"http://client:secret@127.0.0.1:{port}{prefix}"],
    )
    assert rc == 0, out
    return yaml.safe_load(out)


def test_cluster_publish_app_to_the_leader_of_its_storage(tt_cmd, tmp_path, tcs_cluster):
    """A config published into the pair of an application whose config.yaml
    points to a Tarantool config storage goes to the leader of the storage,
    wherever it stands among the endpoints; with no leader among them the
    error names every endpoint."""
    leader, replicas, _ = tcs_cluster
    app_name = "test_simple_app"
    copy_app(tmp_path, app_name)
    app_path = tmp_path / app_name
    src = tmp_path / "src.yaml"
    stored = valid_cluster_cfg + storage_instance_cfg
    src.write_text(stored)
    publish_cmd = [tt_cmd, "cluster", "publish", "--yes", app_name, str(src)]

    for prefix, ports in [
        ("/leader-first", [leader, *replicas]),
        ("/leader-last", [*replicas, leader]),
    ]:
        where = point_app_to_storage(app_path, prefix, ports, timeout=5)
        rc, out = run_command_and_get_output(publish_cmd, cwd=app_path)
        assert rc == 0, out
        assert published_line(str(src), where) == out
        assert stored_config(tt_cmd, leader, prefix) == yaml.safe_load(stored)

    point_app_to_storage(app_path, "/no-leader", replicas, timeout=5)
    rc, out = run_command_and_get_output(publish_cmd, cwd=app_path)
    assert rc == 1
    assert "no leader of the config storage among the endpoints" in out
    for port in replicas:
        assert f"tcp://127.0.0.1:{port}: the instance is read-only" in out


def test_cluster_writes_through_a_replica(tt_cmd, tmp_path, tcs_cluster):
    """The commands that write to a config storage by the URI of a replica
    find its leader and write there. Without the right to call box.info they
    fail and say what to do."""
    leader, replicas, _ = tcs_cluster
    src = tmp_path / "src.yaml"
    src.write_text(valid_cluster_cfg + storage_instance_cfg)
    host = f"127.0.0.1:{replicas[0]}"
    uri = f"http://operator:secret@{host}/replica"
    worker = f"{uri}/host/worker"

    def run(*args):
        rc, out = run_command_and_get_output([tt_cmd, "cluster", *args], cwd=tmp_path)
        assert rc == 0, out
        return out

    run("publish", "--yes", uri, str(src))
    assert stored_config(tt_cmd, leader, "/replica") == yaml.safe_load(src.read_text())

    run("replicaset", "roles", "add", "-f", "-G", uri, "my.role")
    assert stored_config(tt_cmd, leader, "/replica")["roles"] == ["my.role"]
    run("replicaset", "roles", "remove", "-f", "-G", uri, "my.role")
    assert not stored_config(tt_cmd, leader, "/replica").get("roles")

    out = run("failover", "switch", uri, "master")
    task = re.search(r"[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}", out).group()
    assert "new_master: master" in run("failover", "switch-status", uri, task)

    run("worker", "publish", worker, str(src))
    assert yaml.safe_load(run("worker", "show", worker)) == yaml.safe_load(src.read_text())
    run("worker", "delete", worker)

    rc, out = run_command_and_get_output(
        [tt_cmd, "cluster", "publish", "--yes", uri.replace("operator", "client"), str(src)],
        cwd=tmp_path,
    )
    assert rc == 1
    assert "Can't modify data on a read-only instance" in out
    assert "give the URI of the leader, or let the user call box.info on this instance" in out


def test_cluster_publish_app_past_a_frozen_endpoint(tt_cmd, tmp_path, tcs_cluster):
    """An instance of the storage of an application that hangs holds up
    neither the publication nor a command that reads the cluster config, even
    when it is the first endpoint."""
    leader, replicas, processes = tcs_cluster
    app_name = "test_simple_app"
    copy_app(tmp_path, app_name)
    app_path = tmp_path / app_name
    src = tmp_path / "src.yaml"
    stored = valid_cluster_cfg + storage_instance_cfg
    src.write_text(stored)
    timeout = 20
    where = point_app_to_storage(app_path, "/frozen", [*replicas, leader], timeout=timeout)

    processes[replicas[0]].send_signal(signal.SIGSTOP)

    # The first publication finds the storage empty, the second one does not.
    for _ in range(2):
        started = time.monotonic()
        rc, out = run_command_and_get_output(
            [tt_cmd, "cluster", "publish", "--yes", app_name, str(src)],
            cwd=app_path,
        )
        assert rc == 0, out
        assert out.endswith(published_line(str(src), where))
        assert time.monotonic() - started < timeout / 2

    started = time.monotonic()
    rc, out = run_command_and_get_output([tt_cmd, "cluster", "show", app_name], cwd=app_path)
    assert rc == 0, out
    assert yaml.safe_load(out)["groups"] == yaml.safe_load(stored)["groups"]
    assert time.monotonic() - started < timeout / 2


@pytest.mark.parametrize(
    "failure",
    [
        pytest.param(signal.SIGKILL, id="killed"),
        pytest.param(signal.SIGSTOP, id="frozen"),
    ],
)
def test_cluster_publish_app_when_the_leader_changes(tt_cmd, tmp_path, tcs_cluster, failure):
    """The leader of the storage of an application is lost while tt cluster
    publish waits for the confirmation: the config goes to the instance that
    is elected instead."""
    leader, replicas, processes = tcs_cluster
    app_name = "test_simple_app"
    copy_app(tmp_path, app_name)
    app_path = tmp_path / app_name
    src = tmp_path / "src.yaml"
    stored = valid_cluster_cfg + storage_instance_cfg
    src.write_text(stored)
    where = point_app_to_storage(app_path, "/failover", [leader, *replicas], timeout=2)

    master, slave = pty.openpty()
    try:
        with subprocess.Popen(
            [tt_cmd, "cluster", "publish", app_name, str(src)],
            cwd=app_path,
            stdin=slave,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
        ) as publish:
            out = b""
            while b"[y/n]" not in out:
                chunk = os.read(publish.stdout.fileno(), 4096)
                assert chunk, f"tt has not asked for a confirmation: {out.decode()}"
                out += chunk

            processes[leader].send_signal(failure)
            # tt writes to a leader it found a moment ago, 0.1 seconds, without
            # looking for it again. A user takes longer to answer.
            time.sleep(1)
            os.write(master, b"y\n")
            out = publish.communicate(timeout=60)[0].decode()
    finally:
        os.close(slave)
        os.close(master)

    assert publish.returncode == 0, out
    assert published_line(str(src), where) in out
    for port in replicas:
        assert stored_config(tt_cmd, port, "/failover") == yaml.safe_load(stored)


def test_cluster_publish_keeps_the_description(tt_cmd, tmp_path):
    """A config published into the pair of an application keeps every
    Tarantool instance of its description: one that drops master, or that
    gives the name of a script instance to an instance of the cluster, is
    refused, and the config of the pair stays as it was."""
    app_name = "test_simple_app"
    copy_app(tmp_path, app_name)
    app_path = tmp_path / app_name
    config = app_path / cluster_config_file
    original = config.read_text()
    (app_path / ".templates" / "default" / "instances.yaml").write_text(
        "master:\nlegacy:\n  script: init.lua\n",
    )

    src = tmp_path / "src.yaml"
    for cfg, err in [
        (valid_cluster_cfg.replace("master:", "replica:"), '"master" from '),
        (
            valid_cluster_cfg + "          legacy: {}\n",
            '"legacy" of ',
        ),
    ]:
        src.write_text(cfg)
        rc, out = run_command_and_get_output(
            [tt_cmd, "cluster", "publish", "--yes", app_name, str(src)],
            cwd=app_path,
        )
        assert rc == 1
        assert err in out
        assert config.read_text() == original

    src.write_text(valid_cluster_cfg + "          replica: {}\n")
    rc, out = run_command_and_get_output(
        [tt_cmd, "cluster", "publish", "--yes", app_name, str(src)],
        cwd=app_path,
    )
    assert rc == 0, out
    assert config.read_text() == valid_cluster_cfg + "          replica: {}\n"


@pytest.mark.parametrize(
    "app_name",
    ["test_simple_app"],
)
def test_cluster_publish_valid_cluster_without_app_config(
    tt_cmd,
    tmpdir_with_cfg,
    app_name,
):
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_cluster_cfg)

    app_path = os.path.join(tmpdir, app_name)
    dst_cfg_path = os.path.join(app_path, cluster_config_file)
    os.remove(dst_cfg_path)
    publish_cmd = [
        *app_cmd(tt_cmd, tmpdir, app_name),
        "cluster",
        "publish",
        "--yes",
        app_name,
        src_cfg_path,
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    # An application whose pair lost its cluster config is no application
    # to publish to: the description alone is an incomplete pair.
    assert "incomplete pair" in publish_output
    assert not os.path.exists(dst_cfg_path)


@pytest.mark.skip(
    reason="jsonschema error messages have unsubstituted {property}/{received}/{expected} "
    "placeholders; awaiting go-config release with "
    "https://github.com/tarantool/go-config/pull/60",
)
@pytest.mark.parametrize("app_name", ["test_simple_app"])
def test_cluster_publish_invalid_cluster(tt_cmd, tmpdir_with_cfg, app_name):
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(invalid_cluster_cfg)

    publish_cmd = [
        *app_cmd(tt_cmd, tmpdir, app_name),
        "cluster",
        "publish",
        "--yes",
        app_name,
        src_cfg_path,
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    expected = (
        '   ⨯ an invalid instance "master" configuration:'
        + ' invalid path "database.mode":'
        + ' value "any" should be one of [ro rw]\n'
    )
    assert expected == publish_output


@pytest.mark.parametrize(
    "app_name",
    ["test_simple_app"],
)
def test_cluster_publish_invalid_cluster_force(tt_cmd, tmpdir_with_cfg, app_name):
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(invalid_cluster_cfg + storage_instance_cfg)

    app_path = os.path.join(tmpdir, app_name)
    dst_cfg_path = os.path.join(app_path, cluster_config_file)
    publish_cmd = [
        *app_cmd(tt_cmd, tmpdir, app_name),
        "cluster",
        "publish",
        "--yes",
        "--force",
        app_name,
        src_cfg_path,
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    assert published_line(src_cfg_path, config_file(dst_cfg_path)) == publish_output

    with open(dst_cfg_path, "r") as f:
        uploaded = f.read()

    assert invalid_cluster_cfg + storage_instance_cfg == uploaded


@pytest.mark.parametrize(
    "app_name",
    ["test_simple_app"],
)
def test_cluster_publish_instance_without_app_config(
    tt_cmd,
    tmpdir_with_cfg,
    app_name,
):
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_instance_cfg)

    app_path = os.path.join(tmpdir, app_name)
    cfg_path = os.path.join(app_path, cluster_config_file)
    os.remove(cfg_path)
    publish_cmd = [
        *app_cmd(tt_cmd, tmpdir, app_name),
        "cluster",
        "publish",
        "--yes",
        f"{app_name}:master",
        src_cfg_path,
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    # The description alone is an incomplete pair.
    assert "incomplete pair" in publish_output


@pytest.mark.parametrize(
    "app_name",
    ["test_simple_app"],
)
def test_cluster_publish_valid_instance(tt_cmd, tmpdir_with_cfg, app_name):
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_instance_cfg)

    app_path = os.path.join(tmpdir, app_name)
    cfg_path = os.path.join(app_path, cluster_config_file)
    publish_cmd = [
        *app_cmd(tt_cmd, tmpdir, app_name),
        "cluster",
        "publish",
        "--yes",
        f"{app_name}:master",
        src_cfg_path,
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    assert published_line(src_cfg_path, config_file(cfg_path), "master") == publish_output

    with open(cfg_path, "r") as f:
        uploaded = f.read()

    assert (
        """groups:
  group-001:
    replicasets:
      replicaset-001:
        instances:
          master:
            database:
              mode: rw
            iproto:
              listen:
                - uri: 127.0.0.1:3303
          storage:
            database:
              mode: rw
            iproto:
              listen:
                - uri: 127.0.0.1:3302\n"""
        == uploaded
    )


@pytest.mark.parametrize("app_name", ["test_simple_app"])
def test_cluster_publish_wrong_replicaset_name(tt_cmd, tmpdir_with_cfg, app_name):
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_instance_cfg)

    publish_cmd = [
        *app_cmd(tt_cmd, tmpdir, app_name),
        "cluster",
        "publish",
        "--yes",
        "--replicaset",
        "noexist",
        f"{app_name}:master",
        src_cfg_path,
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    expected = ' ⨯ wrong replicaset name, expected "replicaset-001", have "noexist"'
    assert expected in publish_output


@pytest.mark.parametrize("app_name", ["test_simple_app"])
def test_cluster_publish_wrong_group_name(tt_cmd, tmpdir_with_cfg, app_name):
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_instance_cfg)

    publish_cmd = [
        *app_cmd(tt_cmd, tmpdir, app_name),
        "cluster",
        "publish",
        "--yes",
        "--group",
        "noexist",
        f"{app_name}:master",
        src_cfg_path,
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    expected = ' ⨯ wrong group name, expected "group-001", have "noexist"'
    assert expected in publish_output


@pytest.mark.parametrize(
    "app_name",
    ["test_simple_app"],
)
@pytest.mark.parametrize("specify_replicaset", [True, False])
def test_cluster_publish_new_instance_config(
    tt_cmd,
    tmpdir_with_cfg,
    specify_replicaset,
    app_name,
):
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_instance_cfg)

    app_path = os.path.join(tmpdir, app_name)
    cfg_path = os.path.join(app_path, cluster_config_file)
    publish_cmd = [*app_cmd(tt_cmd, tmpdir, app_name), "cluster", "publish", "--yes"]
    if specify_replicaset:
        publish_cmd.extend(["--replicaset", "replicaset-001"])
    publish_cmd.extend([f"{app_name}:router", src_cfg_path])
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    if not specify_replicaset:
        expected = '   ⨯ replicaset name is not specified for "router" instance configuration'
        assert expected in publish_output
        return

    assert published_line(src_cfg_path, config_file(cfg_path), "router") == publish_output

    with open(cfg_path, "r") as f:
        uploaded = f.read()

    assert (
        """groups:
  group-001:
    replicasets:
      replicaset-001:
        instances:
          master:
            database:
              mode: rw
            iproto:
              listen:
                - uri: 127.0.0.1:3301
          storage:
            database:
              mode: rw
            iproto:
              listen:
                - uri: 127.0.0.1:3302
          router:
            database:
              mode: rw
            iproto:
              listen:
                - uri: 127.0.0.1:3303\n"""
        == uploaded
    )


@pytest.mark.parametrize("specify_group", [True, False])
def test_cluster_publish_valid_new_instance_config_new_replicaset(
    tt_cmd,
    tmpdir_with_cfg,
    specify_group,
):
    app_name = "test_simple_app"
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    app_path = os.path.join(tmpdir, app_name)
    cfg_path = os.path.join(app_path, cluster_config_file)
    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_instance_cfg)

    publish_cmd = [
        *app_cmd(tt_cmd, tmpdir, app_name),
        "cluster",
        "publish",
        "--yes",
        "--replicaset",
        "replicaset-002",
    ]
    if specify_group:
        publish_cmd.extend(["--group", "group-002"])
    publish_cmd.extend([f"{app_name}:router", src_cfg_path])
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    if not specify_group:
        expected = '   ⨯ failed to determine the group of the "replicaset-002" replicaset'
        assert expected in publish_output
        return

    assert published_line(src_cfg_path, config_file(cfg_path), "router") == publish_output

    with open(cfg_path, "r") as f:
        uploaded = f.read()

    assert (
        """groups:
  group-001:
    replicasets:
      replicaset-001:
        instances:
          master:
            database:
              mode: rw
            iproto:
              listen:
                - uri: 127.0.0.1:3301
          storage:
            database:
              mode: rw
            iproto:
              listen:
                - uri: 127.0.0.1:3302
  group-002:
    replicasets:
      replicaset-002:
        instances:
          router:
            database:
              mode: rw
            iproto:
              listen:
                - uri: 127.0.0.1:3303\n"""
        == uploaded
    )


@pytest.mark.skip(
    reason="jsonschema error messages have unsubstituted {property}/{received}/{expected} "
    "placeholders; awaiting go-config release with "
    "https://github.com/tarantool/go-config/pull/60",
)
@pytest.mark.parametrize("app_name", ["test_simple_app"])
def test_cluster_publish_invalid_instance(tt_cmd, tmpdir_with_cfg, app_name):
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(invalid_instance_cfg)

    publish_cmd = [
        *app_cmd(tt_cmd, tmpdir, app_name),
        "cluster",
        "publish",
        "--yes",
        f"{app_name}:master",
        src_cfg_path,
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    expected = (
        '   ⨯ an invalid instance "master" configuration:'
        + ' invalid path "database.mode":'
        + ' value "any" should be one of [ro rw]\n'
    )
    assert expected == publish_output


@pytest.mark.parametrize(
    "app_name",
    ["test_simple_app"],
)
def test_cluster_publish_invalid_instance_force(tt_cmd, tmpdir_with_cfg, app_name):
    tmpdir = tmpdir_with_cfg
    copy_app(tmpdir, app_name)

    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(invalid_instance_cfg)

    app_path = os.path.join(tmpdir, app_name)
    dst_cfg_path = os.path.join(app_path, cluster_config_file)
    publish_cmd = [
        *app_cmd(tt_cmd, tmpdir, app_name),
        "cluster",
        "publish",
        "--yes",
        "--force",
        f"{app_name}:master",
        src_cfg_path,
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=os.path.join(tmpdir, app_name),
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    assert published_line(src_cfg_path, config_file(dst_cfg_path), "master") == publish_output

    with open(dst_cfg_path, "r") as f:
        uploaded = f.read()

    assert (
        """groups:
  group-001:
    replicasets:
      replicaset-001:
        instances:
          master:
            database:
              mode: any
            iproto:
              listen:
                - uri: 127.0.0.1:3303
          storage:
            database:
              mode: rw
            iproto:
              listen:
                - uri: 127.0.0.1:3302\n"""
        == uploaded
    )


def test_cluster_publish_config_not_exist(tt_cmd, tmpdir_with_cfg):
    tmpdir = tmpdir_with_cfg
    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_cluster_cfg)

    publish_cmd = [
        tt_cmd,
        "cluster",
        "publish",
        "--yes",
        "https://localhost:12344/prefix?timeout=0.1",
        "src.yaml",
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=tmpdir,
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    expected = r"   ⨯ failed to establish a connection to tarantool or etcd:"
    assert expected in publish_output


def test_cluster_publish_config_key_not_exist(tt_cmd, tmpdir_with_cfg):
    tmpdir = tmpdir_with_cfg
    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_cluster_cfg)

    publish_cmd = [
        tt_cmd,
        "cluster",
        "publish",
        "--yes",
        "https://localhost:12344/prefix?key=foo&timeout=0.1",
        "src.yaml",
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=tmpdir,
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    expected = r"   ⨯ failed to establish a connection to tarantool or etcd:"
    assert expected in publish_output


@pytest.mark.parametrize(
    "instance_name, expected_err_msg",
    [
        pytest.param(
            "etcd",
            "etcdserver: user name is empty",
        ),
        pytest.param(
            "tcs",
            "denied for user 'guest' (AccessDeniedError, code 0x2a)",
        ),
    ],
)
def test_cluster_publish_config_no_auth(
    instance_name,
    tt_cmd,
    tmpdir_with_cfg,
    request,
    expected_err_msg,
):
    instance = request.getfixturevalue(instance_name)
    tmpdir = tmpdir_with_cfg
    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_cluster_cfg)

    if instance_name == "etcd":
        instance.enable_auth()

    try:
        publish_cmd = [
            tt_cmd,
            "cluster",
            "publish",
            "--yes",
            f"{instance.endpoint}/prefix?timeout=5",
            "src.yaml",
        ]
        instance_process = subprocess.Popen(
            publish_cmd,
            cwd=tmpdir,
            stderr=subprocess.STDOUT,
            stdout=subprocess.PIPE,
            text=True,
        )
        publish_output = instance_process.stdout.read()
    finally:
        if instance_name == "etcd":
            instance.disable_auth()

    assert expected_err_msg in publish_output


@pytest.mark.parametrize("instance_name", ["etcd", "tcs"])
def test_cluster_publish_config_bad_auth(
    tt_cmd,
    tmpdir_with_cfg,
    instance_name,
    request,
):
    instance = request.getfixturevalue(instance_name)
    tmpdir = tmpdir_with_cfg
    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_cluster_cfg)

    publish_cmd = [
        tt_cmd,
        "cluster",
        "publish",
        "--yes",
        f"http://invalid_user:invalid_pass@{instance.endpoint}/prefix?timeout=5",
        "src.yaml",
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=tmpdir,
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    expected = r"   ⨯ failed to establish a connection to tarantool or etcd:"
    assert expected in publish_output


@pytest.mark.parametrize(
    "auth, instance_name",
    [
        pytest.param(False, "etcd"),
        pytest.param("url", "etcd"),
        pytest.param("flag", "etcd"),
        pytest.param("env", "etcd"),
        pytest.param("url", "tcs"),
        pytest.param("flag", "tcs"),
        pytest.param("env", "tcs"),
    ],
)
def test_cluster_publish_cluster(
    tt_cmd,
    tmpdir_with_cfg,
    auth,
    instance_name,
    request,
):
    instance = request.getfixturevalue(instance_name)
    tmpdir = tmpdir_with_cfg
    src_cfg_path = os.path.join(tmpdir, "src.yaml")
    with open(src_cfg_path, "w") as f:
        f.write(valid_cluster_cfg)

    try:
        if auth and instance_name == "etcd":
            instance.enable_auth()

        if not auth:
            env = None
            url = f"{instance.endpoint}/prefix?timeout=5"
            publish_cmd = [tt_cmd, "cluster", "publish", "--yes", url, "src.yaml"]
        elif auth == "url":
            env = None
            url = (
                f"http://{instance.connection_username}:{instance.connection_password}@"
                f"{instance.host}:{instance.port}/prefix?timeout=5"
            )
            publish_cmd = [tt_cmd, "cluster", "publish", "--yes", url, "src.yaml"]
        elif auth == "flag":
            env = None
            url = f"{instance.endpoint}/prefix?timeout=5"
            publish_cmd = [
                tt_cmd,
                "cluster",
                "publish",
                "--yes",
                url,
                "src.yaml",
                "-u",
                instance.connection_username,
                "-p",
                instance.connection_password,
            ]
        elif auth == "env":
            env = env_with(
                {
                    (
                        "TT_CLI_ETCD_USERNAME" if instance_name == "etcd" else "TT_CLI_USERNAME"
                    ): instance.connection_username,
                    (
                        "TT_CLI_ETCD_PASSWORD" if instance_name == "etcd" else "TT_CLI_PASSWORD"
                    ): instance.connection_password,
                },
            )
            url = f"{instance.endpoint}/prefix?timeout=5"
            publish_cmd = [tt_cmd, "cluster", "publish", "--yes", url, "src.yaml"]

        instance_process = subprocess.Popen(
            publish_cmd,
            env=env,
            cwd=tmpdir,
            stderr=subprocess.STDOUT,
            stdout=subprocess.PIPE,
            text=True,
        )
        publish_output = instance_process.stdout.read()

        if auth and instance_name == "etcd":
            instance.disable_auth()
        conn = instance.conn()
        content = ""
        if instance_name == "etcd":
            content, _ = conn.get("/prefix/config/all")
            content = content.decode("utf-8")
        else:
            content = conn.call("config.storage.get", "/prefix/config/all")
            # We need first selected value with field 'value' which is 1st index.
            if len(content) > 0:
                content = content[0]["data"][0]["value"]
        assert published_line("src.yaml", config_storage(instance_name, instance)) == publish_output
        if auth == "url":
            assert instance.connection_password not in publish_output
        assert valid_cluster_cfg == content
    finally:
        if instance_name == "etcd":
            instance.disable_auth()


@pytest.mark.parametrize("instance_name", ["etcd", "tcs"])
def test_cluster_publish_instance(tt_cmd, tmpdir_with_cfg, instance_name, request):
    instance = request.getfixturevalue(instance_name)
    tmpdir = tmpdir_with_cfg
    cluster_cfg_path = os.path.join(tmpdir, "cluster.yaml")
    with open(cluster_cfg_path, "w") as f:
        f.write(valid_cluster_cfg)
    instance_cfg_path = os.path.join(tmpdir, "instance.yaml")
    with open(instance_cfg_path, "w") as f:
        f.write(valid_instance_cfg)

    conn = instance.conn()
    creds = (
        f"{instance.connection_username}:{instance.connection_password}@"
        if instance_name == "tcs"
        else ""
    )
    publish_cmd = [
        tt_cmd,
        "cluster",
        "publish",
        "--yes",
        "http://" + creds + f"{instance.host}:{instance.port}/prefix?timeout=5",
        "cluster.yaml",
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=tmpdir,
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()
    where = config_storage(instance_name, instance)
    assert published_line("cluster.yaml", where) == publish_output

    publish_cmd = [
        tt_cmd,
        "cluster",
        "publish",
        "--yes",
        "http://" + creds + f"{instance.host}:{instance.port}/prefix?timeout=5&name=master",
        "instance.yaml",
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=tmpdir,
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    content = ""
    if instance_name == "etcd":
        content, _ = conn.get("/prefix/config/all")
        content = content.decode("utf-8")
    else:
        content = conn.call("config.storage.get", "/prefix/config/all")
        if len(content) > 0:
            content = content[0]["data"][0]["value"]

    assert published_line("instance.yaml", where, "master") == publish_output
    assert valid_cluster_cfg.replace("3301", "3303") == content


@pytest.mark.parametrize("instance_name", ["etcd", "tcs"])
def test_cluster_publish_key(tt_cmd, tmpdir_with_cfg, instance_name, request):
    instance = request.getfixturevalue(instance_name)
    tmpdir = tmpdir_with_cfg
    cluster_cfg_path = os.path.join(tmpdir, "cluster.yaml")
    with open(cluster_cfg_path, "w") as f:
        f.write(valid_cluster_cfg)
    instance_cfg_path = os.path.join(tmpdir, "instance.yaml")
    with open(instance_cfg_path, "w") as f:
        f.write(valid_instance_cfg)

    conn = instance.conn()
    creds = (
        f"{instance.connection_username}:{instance.connection_password}@"
        if instance_name == "tcs"
        else ""
    )
    publish_cmd = [
        tt_cmd,
        "cluster",
        "publish",
        "--yes",
        "http://" + creds + f"{instance.host}:{instance.port}/prefix?key=anykey&timeout=5",
        "cluster.yaml",
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=tmpdir,
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()
    where = config_storage(instance_name, instance, key="anykey")
    assert published_line("cluster.yaml", where) == publish_output

    publish_cmd = [
        tt_cmd,
        "cluster",
        "publish",
        "--yes",
        "http://"
        + creds
        + f"{instance.host}:{instance.port}/prefix?key=anykey&timeout=5&name=master",
        "instance.yaml",
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=tmpdir,
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()
    content = ""
    if instance_name == "etcd":
        content, _ = conn.get("/prefix/config/anykey")
        content = content.decode("utf-8")
    else:
        content = conn.call("config.storage.get", "/prefix/config/anykey")
        if len(content) > 0:
            content = content[0]["data"][0]["value"]

    assert published_line("instance.yaml", where, "master") == publish_output
    assert valid_cluster_cfg.replace("3301", "3303") == content


@pytest.mark.parametrize(
    "specify_replicaset, instance_name",
    [pytest.param(True, "etcd"), pytest.param(False, "etcd")],
)
def test_cluster_publish_instance_not_exist(
    tt_cmd,
    tmpdir_with_cfg,
    specify_replicaset,
    instance_name,
    request,
):
    instance = request.getfixturevalue(instance_name)
    tmpdir = tmpdir_with_cfg
    cluster_cfg_path = os.path.join(tmpdir, "cluster.yaml")
    with open(cluster_cfg_path, "w") as f:
        f.write(valid_cluster_cfg)
    instance_cfg_path = os.path.join(tmpdir, "instance.yaml")
    with open(instance_cfg_path, "w") as f:
        f.write(valid_instance_cfg)

    creds = (
        f"{instance.connection_username}:{instance.connection_password}@"
        if instance_name == "tcs"
        else ""
    )
    publish_cmd = [
        tt_cmd,
        "cluster",
        "publish",
        "--yes",
        "http://" + creds + f"{instance.host}:{instance.port}/prefix?timeout=5",
        "cluster.yaml",
    ]
    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=tmpdir,
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()
    where = config_storage(instance_name, instance)
    assert published_line("cluster.yaml", where) == publish_output

    publish_cmd = [tt_cmd, "cluster", "publish", "--yes"]
    if specify_replicaset:
        publish_cmd.extend(["--replicaset", "replicaset-001"])
    publish_cmd.extend(
        [
            "http://" + creds + f"{instance.host}:{instance.port}/prefix?timeout=5&name=router",
            "instance.yaml",
        ],
    )

    instance_process = subprocess.Popen(
        publish_cmd,
        cwd=tmpdir,
        stderr=subprocess.STDOUT,
        stdout=subprocess.PIPE,
        text=True,
    )
    publish_output = instance_process.stdout.read()

    if not specify_replicaset:
        expected = '   ⨯ replicaset name is not specified for "router" instance configuration'
        assert expected in publish_output
        return

    assert published_line("instance.yaml", where, "router") == publish_output
    conn = instance.conn()
    content = ""
    if instance_name == "etcd":
        content, _ = conn.get("/prefix/config/all")
        content = content.decode("utf-8")
    else:
        content = conn.call("config.storage.get", "/prefix/config/all")
        if len(content) > 0:
            content = content[0]["data"][0]["value"]
    assert (
        """groups:
  group-001:
    replicasets:
      replicaset-001:
        instances:
          master:
            database:
              mode: rw
            iproto:
              listen:
                - uri: 127.0.0.1:3301
          router:
            database:
              mode: rw
            iproto:
              listen:
                - uri: 127.0.0.1:3303\n"""
        == content
    )
