# Examples

This file contains various examples of working with tt.

## Contents

- [Working with a set of instances](#working-with-a-set-of-instances)
- [Migrating from instances.enabled](#migrating-from-instancesenabled)
- [Working with application templates](#working-with-application-templates)
- [Working with tt cluster (experimental)](#working-with-tt-cluster-experimental)
- [Packaging applications](#packaging-applications)
- [Working with tt daemon (experimental)](#working-with-tt-daemon-experimental)
- [Transition from tarantoolctl to tt](#transition-from-tarantoolctl-to-tt)
  + [Commands difference](#commands-difference)

## Working with a set of instances

For example, we want to launch two instances based on one `init.lua`
file and one instance based on the `router.init.lua` file. In order to
do this, we create an application directory called `demo` with the content:

`init.lua`:

``` lua
local inst_name = os.getenv('TARANTOOL_INSTANCE_NAME')
local app_name = os.getenv('TARANTOOL_APP_NAME')

while true do
    if app_name ~= nil and inst_name ~= nil then
        print(app_name .. ":" .. inst_name)
    else
        print("unknown instance")
    end
    require("fiber").sleep(1)
end
```

`router.init.lua`:

``` lua
local inst_name = os.getenv('TARANTOOL_INSTANCE_NAME')
local app_name = os.getenv('TARANTOOL_APP_NAME')

while true do
    print("custom init file...")
    if app_name ~= nil and inst_name ~= nil then
        print(app_name .. ":" .. inst_name)
    else
        print("unknown instance")
    end
    require("fiber").sleep(1)
end
```

`instances.yml` (The dot character in instance names is
reserved for system use):

``` yaml
router:

master:

replica:
```

Run the commands from the application root:

```console
cd demo
```

Now we can run all instances at once:

``` console
$ tt instance start demo:*
• Starting an instance [demo:router]...
• Starting an instance [demo:master]...
• Starting an instance [demo:replica]...
```

Or just one of them:

``` console
$ tt instance start demo:master
• Starting an instance [demo:master]...
```

To start all instances of the current application without specifying its name,
run:

``` console
$ tt instance start
• Starting an instance [demo:router]...
• Starting an instance [demo:master]...
• Starting an instance [demo:replica]...
```

## Migrating from instances.enabled

See the [2.x to 3.0 migration guide](migration_from_older_versions.md#2x---300)
for the legacy layout and the complete upgrade procedure.

## Working with application templates

For example, we want to create an application template. In order to do
this, create a directory for the template:

``` sh
mkdir -p ./templates/simple
```

with the content:

`init.lua.tt.template`:

``` lua
local app_name = {{.name}}
local login = {{.user_name}}

require("fiber").sleep(1)
```

`MANIFEST.yaml`:

``` yaml
description: Simple app
vars:
    - prompt: User name
      name: user_name
      default: admin
      re: ^\w+$
```

`init.lua.tt.template` in this example contains an application code.
After instantiation, `.tt.template` suffix is removed from the file
name.

Here is how the current directory structure looks like:

``` text
    ./
    └── templates
        └── simple
            ├── init.lua.tt.template
            └── MANIFEST.yaml
```

The path of the template directory can now be given to the create command.
Create an application from the `simple` template and type `user1` in
`User name` prompt:

``` console
$ tt create ./templates/simple --name simple_app
• Creating application in <current_directory>/simple_app
• Using template from <current_directory>/templates/simple
User name (default: admin): user1
```

Your application will appear in the `simple_app` directory with the
following content:

``` text
    simple_app/
    └── init.lua
```

Instantiated `init.lua` content:

``` lua
local app_name = simple_app
local login = user1

require("fiber").sleep(1)
```

## Working with tt cluster (experimental)

`tt cluster` module is used to manage a Tarantool 3 cluster configuration.
Since Tarantool 3 has not yet been released, this module may still change
in the future.

The module has following commands:

- `tt cluster show SOURCE` - to show a cluster configuration from the
    `SOURCE`.
- `tt cluster publish SOURCE config.yaml` - to publish a cluster
    configuration to the `SOURCE`.

The `SOURCE` could be:

- An application name or application:instance name.
- For `tt cluster show`, a path to a cluster configuration file, or a path
  and an instance name: `./config.yaml`, `./config.yaml:instance2`. A
  `SOURCE` is a path when it has a slash or ends in `.yaml` or `.yml`.
- An etcd URI. In this case you could specify an instance name as an URI
  argument `name`.

The simplest logic in case of the etcd `SOURCE`. `tt cluster` just shows or
publishes a cluster from etcd configuration within a specified prefix.

`tt cluster publish` replaces a configuration, so it asks for a confirmation
first, naming the file or the config storage it writes into, and says what it
wrote where once it has. The confirmation is asked on a terminal only: in a
script, without a terminal on the standard input, the command fails with code
1 unless it is given `--yes` (`-y`):

```sh
tt cluster publish --yes "http://localhost:2379/tt" cluster.yaml
```

A Tarantool config storage takes writes on its leader only and does not
forward them there from a replica. For an application whose `config.yaml`
points to such a storage, `tt cluster publish` asks all the endpoints of
`config.storage` and publishes to the leader, so list every instance of the
storage there. While the storage elects a leader, tt waits for it for up to 15
seconds.

A URI names one instance, and it may be a replica. When the instance refuses a
write as one, tt asks it for the instances it replicates from and writes to the
leader among them, with the same user, password and TLS settings. This works
for every command that writes by a URI: `tt cluster publish`, `tt cluster
replicaset`, `tt cluster failover switch` and `tt cluster worker`. The user
needs the right to call `box.info` for that:

```yaml
privileges:
  - permissions: [execute]
    lua_call: [config.storage.txn, box.info]
```

The instances give the addresses they reach each other at
(`iproto.advertise.peer`), so these addresses must be reachable from where tt
runs. Otherwise, give the URI of the leader.

When the connection breaks in the middle of a write, or the storage loses its
quorum, tt fails with `it is unknown whether the write was applied`. Check what
the storage holds with `tt cluster show`, and publish again if needed.

As an example, let's assume we are running etcd on `localhost:2379` (the
default host and port). We also has two files with a cluster and an instance
configuration:

`cluster.yaml`:

```yaml
groups:
  group_name:
    replicasets:
      replicaset_name:
        instances:
          instance1:
            iproto:
              listen:
              - uri: 127.0.0.1:3384
          instance2:
            iproto:
              listen:
              - uri: 127.0.0.1:3385
```

`instance.yaml`:

```yaml
iproto:
  listen:
  - uri: 127.0.0.1:3389
  threads: 10
```

Let's publish and show the configurations with a prefix `/tt`:

```text
$ tt cluster publish "http://localhost:2379/tt" cluster.yaml
Confirm publish of cluster.yaml, which replaces the cluster config in etcd http://localhost:2379, prefix "/tt" [y/n]: y
   • Published cluster.yaml as the cluster config in etcd http://localhost:2379, prefix "/tt".
$ tt cluster show "http://localhost:2379/tt"
groups:
  group_name:
    replicasets:
      replicaset_name:
        instances:
          instance1:
            iproto:
              listen:
              - uri: 127.0.0.1:3384
          instance2:
            iproto:
              listen:
              - uri: 127.0.0.1:3385
$ tt cluster show "http://localhost:2379/tt?name=instance2"
iproto:
  listen:
  - uri: 127.0.0.1:3385
```

At now we could update an instance configuration and show the result:

```text
$ tt cluster publish "http://localhost:2379/tt?name=instance2" instance.yaml
Confirm publish of instance.yaml, which sets the config of the instance "instance2" in etcd http://localhost:2379, prefix "/tt" [y/n]: y
   • Published instance.yaml as the config of the instance "instance2" in etcd http://localhost:2379, prefix "/tt".
$ tt cluster show "http://localhost:2379/tt"
groups:
  group_name:
    replicasets:
      replicaset_name:
        instances:
          instance1:
            iproto:
              listen:
              - uri: 127.0.0.1:3384
          instance2:
            iproto:
              listen:
              - uri: 127.0.0.1:3389
              threads: 10
$ tt cluster show "http://localhost:2379/tt?name=instance2"
iproto:
  listen:
  - uri: 127.0.0.1:3389
  threads: 10
```

You could see the configuration in etcd with the command:

```sh
etcdctl get --prefix "/tt/"
```

The same works for an application configuration. The following commands are
run from the `test_app` project directory:

```text
$ tt cluster publish --yes test_app cluster.yaml
   • Published cluster.yaml as the cluster config in /home/user/test_app/.templates/default/config.yaml.
$ tt cluster publish --yes test_app:instance2 instance.yaml
   • Published instance.yaml as the config of the instance "instance2" in /home/user/test_app/.templates/default/config.yaml.
$ tt cluster show test_app
groups:
  group_name:
    replicasets:
      replicaset_name:
        instances:
          instance1:
            iproto:
              listen:
              - uri: 127.0.0.1:3384
          instance2:
            iproto:
              listen:
              - uri: 127.0.0.1:3389
              threads: 10
$ tt cluster show test_app:instance2
iproto:
  listen:
  - uri: 127.0.0.1:3389
  threads: 10
```

The configuration is published to `config.yaml` in the application directory.

But `tt cluster show` is a little more complicated for the application. It
collects configuration from all data sources (environment variables, etcd) and
shows a combined configuration with the same logic as Tarantool:

```text
$ TT_APP_FILE=init.lua tt cluster show test_app:instance2
app:
  file: init.lua
iproto:
  listen:
  - uri: 127.0.0.1:3389
  threads: 10
```

This is done to help the user see the actual configuration that will be used
by Tarantool.

A configuration file that is not a part of an application is shown the same
way, by its path:

```text
$ TT_APP_FILE=init.lua tt cluster show ./.templates/default/config.yaml:instance2
iproto:
  listen:
    - uri: 127.0.0.1:3389
  threads: 10
app:
  file: init.lua
```

To view all available options for the commands, use the help command:

```sh
tt cluster show --help
tt cluster publish --help
```

## Packaging applications

`tt package pack` builds a manifest-based application and writes a
reproducible `.tt` archive. The application root must contain
`app.manifest.toml`; for example:

```toml
manifest_version = '0.1'

[package]
name = 'my-app'

[platform]
tarantool = '>=3.0.0,<4.0.0'
tt = '>=2.11.0'

[components.app]
path = '.'
include = ['*.lua']

[products.default]
components = ['app']
default = true
```

Run the command from the application root:

```console
$ tt package pack
.../my-app/_build/pack/my-app-1.0.0-linux-amd64.tt
```

The command performs the same dependency resolution and component build as
`tt package build`; a separate build is not required.

## Working with tt daemon (experimental)

`tt daemon` module is used to manage `tt` running on the background on a
given machine. This way instances can be operated remotely. Daemon can
be configured with `tt_daemon.yaml` config.

You can manage TT daemon with following commands:

- `tt daemon start` - launch of a daemon
- `tt daemon stop` - terminate of the daemon
- `tt daemon status` - get daemon status
- `tt daemon restart` - daemon restart

Work scenario:

First, TT daemon should be started on the server side:

``` console
$ tt daemon start
• Starting tt daemon...
```

After daemon launch you can check its status on the server side:

``` console
$ tt daemon status
• RUNNING. PID: 6189.
```

To send request to daemon you can use CURL. The daemon runs
`tt <command_name> <params...>`: in this example the client sends a request to
start the instances of the `test_app` application,
`tt instance start test_app:*`. The daemon is started in the `test_app` project
directory.

``` sh
curl --header "Content-Type: application/json" --request POST \
--data '{"command_name":"instance", "params":["start", "test_app:*"]}' \
http://127.0.0.1:1024/tarantool
{"res":"   • Starting an instance [test_app:instance001]...\n   • The instance test_app:instance001 is up.\n"}
```

Below is an example of running a command with flags.

Flag with argument:

``` sh
curl --header "Content-Type: application/json" --request POST \
--data '{"command_name":"instance", "params":["status", "-o", "yaml", "test_app:*"]}' \
http://127.0.0.1:1024/tarantool
{"res":"test_app:instance001:\n    status: RUNNING\n    pid: 3612745\n    watchdog_pid: 3612730\n    started_at: 2026-11-23T14:41:15.923692176+08:00\n    restarts: 0\n    mode: RW\n    config: ready\n    box: running\n    upstream: --\n    alerts: []\n\n"}
```

Flag without argument:

``` sh
curl --header "Content-Type: application/json" --request POST \
--data '{"command_name":"instance", "params":["stop", "--yes", "test_app:*"]}' \
http://127.0.0.1:1024/tarantool
{"res":"   • The instance test_app:instance001 (PID = 3612745) has been terminated.\n"}
```

The daemon runs the command without a terminal, so a command that asks for a
confirmation, such as `tt instance stop`, needs `--yes`.

## Transition from tarantoolctl to tt

### Commands difference

`tarantoolctl enter/connect/eval` functionality is covered by
`tt connect` command.

`tarantoolctl`:

```text
    $ tarantoolctl enter app1
    connected to unix/:./run/tarantool/app1.control
    unix/:./run/tarantool/app1.control>

    $ tarantoolctl connect localhost:3301
    connected to localhost:3301
    localhost:3301>

    $ tarantoolctl eval app1 eval.lua
    connected to unix/:./run/tarantool/app1.control
    ---
    - 42
    ...

    $ cat eval.lua | tarantoolctl eval app1
    connected to unix/:./run/tarantool/app1.control
    ---
    - 42
    ...
```

`tt` analog follows. The name-based commands are run from the `app1` project
directory; URI-based connections do not require application discovery:

```text
    $ tt connect app1
    • Connecting to the instance...
    • Connected to /home/user/run/tarantool/app1/app1.control

    /home/user/run/tarantool/app1/app1.control>

    $ tt connect localhost:3301
    • Connecting to the instance...
    • Connected to localhost:3301

    localhost:3301>

    $ tt connect app1 -f eval.lua
    ---
    - 42
    ...

    $ cat eval.lua | tt connect app1 -f -
    ---
    - 42
    ...
```
