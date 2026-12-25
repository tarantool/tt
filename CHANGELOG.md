# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](http://keepachangelog.com/en/1.0.0/)
and this project adheres to [Semantic Versioning](http://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed

- `tt connect` shares the Tarantool console’s history file. It uses
  `~/.tarantool_history` if present, then looks for a `tarantool` directory
  under `$XDG_STATE_HOME` or `~/.local/state` before creating one.
- In `tt connect`, Up and Ctrl-R recall each command once, in order of
  last use. The history file and `\history` omit only consecutive repeats.
- `tt binary uninstall` accepts the same full or abbreviated commit hash
  as `tt binary install` for tt and Tarantool Community Edition. If no
  installation matches, the error names the requested version.
- `tt cluster show <APP> --validate` reports what is wrong with the cluster
  config, such as a misspelled `group:` key, before it checks the instances
  of the application against the topology. A pair without a `config.yaml`
  that its instances need is reported as an incomplete pair.
- `tt cluster publish <APP>` writes to the leader of the Tarantool config
  storage the `config.yaml` of the application points to, instead of failing
  when the first endpoint of `config.storage` is a replica. It asks the
  endpoints before a write and takes the writable one with the quorum and the
  latest election term, as soon as a majority has answered: an instance that
  hangs is not waited for. If the leader changes, it waits for the new one for
  up to 15 seconds and writes there. `NewTCSLeaderStorage` of `sdk/cluster`
  does it for a module.
- `tt cluster publish` replaces a whole configuration in a Tarantool config
  storage in one transaction, as tt 2 does. A failure between the removal of
  the old configuration and the write of the new one left the storage empty.
- The commands that read the cluster config of an application from a Tarantool
  config storage, such as `tt instance start` and `tt cluster show`, do not
  wait for an endpoint that hangs: they ask the next one after 0.3 seconds.
- The `tt cluster` commands that write to a Tarantool config storage by a URI
  accept the URI of a replica: they find the leader through it and write there.
  The user needs the right to call `box.info`, which the `config_storage`
  template of `tt create` grants now.

## [3.0.0] - 2026-12-14

The first stable release of tt 3. The watchdog of an instance publishes its
state, and the PID `tt instance status` shows is the one of the process it
runs. `tt coredump`, a standard module now, packs, lists and inspects the
crashes of the instances. `tt data cat` and `tt data play` read snapshots,
write-ahead logs and vinyl runs. A project builds offline from a mirror
`tt package download` makes, and `--target` builds and packs it for another
platform. `c` and `lua-c` builds take C++ and pkg-config and compile only
what changed, `cmake` and `zig` backends join `cargo`, and a package is
released as a rock too, `tt package pack --format rock` and `rock-src`.
TCM runs as an instance of its project. The SDK goes with the release, as
major version 0 under its paths without a major suffix,
`github.com/tarantool/tt/sdk` and `github.com/tarantool/tt/sdk/<name>`:
every module of it is `v0.300.0`, tagged `sdk/v0.300.0` and
`sdk/<name>/v0.300.0`, and `v0.300.*` is the SDK of tt 3.0. tt 3 is for new
installations: a project of tt 2 is built anew rather than moved in place.

### Added

- The modules of the SDK are released with Go tags of their own, and the
  release of tt requires them at those tags. The push of the tag of tt is
  the whole release: the release workflow tags the SDK on the commit of
  that tag first, then builds tt on it. The SDK is major version 0, and its module paths stay without a
  major suffix, `github.com/tarantool/tt/sdk` and
  `github.com/tarantool/tt/sdk/<name>`. For tt `vX.Y.Z` a module is
  `v0.XYY.P`: tt 3.0 has `v0.300.P`, tt 3.12 `v0.312.P`, and the patch `P`
  grows only with a change of the module; the tags are `sdk/v0.300.0`,
  `sdk/cluster/v0.300.0` and so on. Within one minor of tt the SDK stays
  compatible, and a patch release that breaks its API fails; a new minor of
  tt may change it incompatibly. A module written outside tt requires the
  SDK of the minor of tt it is built for, `v0.3YY.*` for tt 3.YY, rather
  than a commit of tt.
- The watchdog of an instance publishes its live state in `watchdog.json`
  in the run directory of the instance, `<root>/var/run/<app>/<instance>/`,
  while it holds `tt.pid`: its PID and when it started, the PID of the
  process it runs and when that started, `null` while none runs, how many
  times the restart policy had it start the process again, and the last
  periodic integrity check, when it ran and whether it passed or with what
  error. The file has a `version`, 1, and is written whole, through a file
  renamed into place, when the watchdog takes `tt.pid`, at every start and
  exit of the process and after every check; the watchdog removes it before
  it gives up `tt.pid`, and the one a watchdog that died left goes with its
  other leftovers. A file whose watchdog does not hold `tt.pid` counts for
  nothing. `tt instance status --details` prints, for a running instance,
  the PID of its watchdog, the PID of its process and when it started, or
  that none runs now, the count of restarts and the last integrity check,
  in red when it failed; `-o json` and `-o yaml` give them as `started_at`,
  `restarts` and `last_integrity_check`, left out when they are not known.
  It is the same for a Tarantool instance, an external process, TCM and an
  instance a systemd unit manages. The watchdog names the process in
  `tt.log` as well, at every start, `(INFO): started tarantool, PID 123.`,
  and at every exit, with how it exited, as `last_exit.json` records it,
  `(WARN): tarantool, PID 123, has ended: it was killed by signal 9
  (killed).`, before it publishes either; an external process is named by
  its program, `the program /…/worker.sh`, and TCM as `TCM`. That one line
  tells an exit, a warning when the process failed: the `(WARN): "exit
  status 1"` line that told it again in the words of Go is gone.
- The watchdog of an instance records every exit of its process by a
  signal, a crash, in `crashes.json` in the run directory of the instance:
  when it was, the PID of the process, the signal and whether the kernel
  dumped a core, `{"at": …, "pid": 123, "signal": 11, "core_dumped":
  true}`, the last 10 of them, written whole through a file renamed into
  place. A `crashes.json` the watchdog cannot read, as one a newer tt
  wrote, which a downgrade finds, or a broken one, is moved aside to
  `crashes.json.<time>`, with a warning in `tt.log`, and the crashes are
  recorded anew. `last_exit.json` is the last exit alone, which every exit
  replaces and the next start removes: a crash the restart policy, or
  `Restart=on-failure` of a systemd unit, followed with a start, and a
  stop later, was gone from it, and the crashes keep it. `tt instance
  status --details` tells the last crash of every instance, running or
  not, `Last crash of app:inst: PID 123, it was killed by signal 11
  (segmentation fault), core dumped, at 2026-11-24 10:00:00`, and `-o
  json` and `-o yaml` give it as `last_crash`. An exit with a core says
  so in `tt.log` and in `last_exit.json`, `it was killed by signal 11
  (segmentation fault), core dumped`, and `last_exit.json` has the `pid`
  of the process and `core_dumped` as well.
- `tt coredump list [TARGET...]` lists the crashes of the instances `tt
  instance status` would show, the newest first, with when, the PID, the
  signal and where the core is now, with its size, or why it is not found:
  no core was dumped, the file is gone, coredumpctl has none, or
  `kernel.core_pattern` pipes the cores to a program tt does not know.
  The core is looked for where the pattern puts it now: a file of the
  pattern, its `%p`, `%P`, `%s` and `%h` filled in, the other specifiers
  matching anything, `.PID` of `core_uses_pid` appended, relative to the
  working directory of the process, and written last before the crash;
  the cores of `systemd-coredump`, by what `coredumpctl --json=short list
  PID` says of the PID nearest the time of the crash; the core and the
  archive `tt coredump pack`, the pipe of the pattern, made in its `-d`
  directory; and the core `apport` keeps in `/var/lib/apport/coredump`,
  `core.<executable>.<UID>.<boot ID>.<PID>.<start time>`, or, of an older
  `apport`, in the working directory of the process, or else its report in
  `/var/crash`. A core file of another process, by the PID its
  `NT_PRPSINFO` records, as that of another instance of the application
  that crashed then with a pattern without `%p`, is not the core of the
  crash, and the list says so. Crashes that cannot be read, as those of an
  instance of another user, or written by a newer tt, are warned of, with
  why. `-o json` and `-o yaml` give each crash with `pid`, `signal`,
  `signal_name`, `core_dumped` and `core` (`source`, `path`, `size`) or
  `missing`, and an instance with `crashes_error`. `tt instance status
  --details` points at it for a crash with a core.
- `tt coredump pack <APP>:<INSTANCE>`, of a target that is no file, packs
  the core of the last crash of the instance that dumped one, found as
  `tt coredump list` finds it, with `--scope` and `--template`, and names
  the archive by the PID and the time of the crash:
  `Packing the core of the crash of app:inst, PID 123, SIGABRT, at
  2026-11-24 10:00:00, from the file of kernel.core_pattern, /…/core.123.`
  A core `systemd-coredump` keeps is dumped by `coredumpctl dump` into a
  file of `--dir`, which goes once it is packed: the core of the entry of
  the crash, pinned by its `COREDUMP_PID` and `COREDUMP_TIMESTAMP`, as
  `dump` takes the last entry of its matches, through the standard output
  with the holes of the core, so the file takes the space of its data
  alone. A core file of another process than the crash, by the PID it
  records, is refused. SIGINT or SIGTERM stops `tt coredump pack`, which
  removes the dumped core, its temporary directory and the archive begun,
  and tt exits 130 or 143; they stayed. A later crash that dumped
  no core is warned of; an instance with no crash, crashes with no core
  and a core that is not found are errors that say why and point at `tt
  coredump list`, and a target of several instances is refused. The core
  the `kernel.core_pattern` pipe packed already, whose own file is gone,
  is not packed again: pack says where its archive is. `tt coredump pack
  COREDUMP` and the pipe are as they were.
- `tt coredump pack <APP>:<INSTANCE>` puts the tails of the logs of the
  instance into `logs/` of the archive, the last MiB of each from the
  start of a line: `logs/tt.log`, which has what tarantool wrote to its
  standard error as it crashed, and `logs/tarantool.log`, the file of an
  instance whose config logs with `log.to: file`. Pack says what it packed
  of each, `Packing the lines of the last 1.0 MiB of the log /…/tt.log as
  logs/tt.log of the archive.`, and a log that is not there is left out.
  `--no-logs` packs none. The config of the instance, which may hold
  passwords, is not packed. `tt coredump
  unpack` keeps the logs, and `tt coredump inspect` says where they are,
  in the directory it is given or in the archive.
- The SDK connects a module to an instance and runs Lua on it, where only
  the core could: `Services.Connect(ctx, target, opts)` returns a
  `sdk.Conn` as `tt connect` reaches the target without `--binary`, an
  `app:inst` of this host at its console socket, as the admin, found with
  `--scope` and `--template`, or a URI over iproto, with the credentials of
  the URI, of the options or of `TT_CLI_USERNAME` and `TT_CLI_PASSWORD` and
  the transport, `auth_type` and TLS settings of its query. A bare
  application, credentials with an `app:inst`, an instance that is not
  running and a conflict of the URI and the options fail as for `tt
  connect`; an application or an instance not found wraps
  `sdk.ErrNotFound`. `sdk.AddConnectFlags` declares the flags of `tt
  connect` bound to `sdk.ConnectOptions`: `-u`, `-p`, `--auth-type`, the
  `--ssl*` settings, `--connect-timeout`, `--scope` and `--template`.
  `Conn.Eval(ctx, expr, args)` is the same over the console and iproto:
  `expr` is the body of a chunk, comments included, whose `...` are the
  arguments; every value it returns comes back, nils included, as `int64`
  (`uint64` above the range), `float64`, `bool`, a `string` byte for byte,
  `[]byte`, `[]any` or `map[any]any`; a Lua error is an error that wraps
  `sdk.ErrEval` and reads as its message, without its position in the
  chunk; the context bounds the wait for the answer, and a `Conn` it ends
  is closed. `sdktest` fakes it: `WithInstance` answers the `Eval`s of a
  target with a function, `WithConnectError` fails one, `EvalError` is a
  Lua error, and `Connects`, `Evals` and `Conns` record the calls. A
  module such as one of `tt perf` needed the code of `tt connect`, which a
  module cannot import. `Services` has a method more, which a module that
  implemented it, as it must not, has to add.
- The SDK gives a module the instances of this host:
  `Services.LocalInstances(ctx, targets, lookup)` selects them as `tt
  instance status` does, `app:inst`, `app:*` and comma-separated lists,
  every instance of the project for no target and every instance of the
  user or the system scope with `--scope`, the config read as far as it
  can be, and returns an `sdk.LocalInstance` of each, running or not: its
  name, the working directory of its process, where a core of a relative
  `kernel.core_pattern` goes (the application directory, or the
  `process.work_dir` of the config, or `TT_WORK_DIR` of the record of a
  script, the workdir of an external process), its run directory, its
  `tt.log`, the file Tarantool logs into of its own with `log.to: file`,
  and its crashes, `sdk.Crash` of `crashes.json` with the time, the PID,
  the signal and whether a core was dumped, or `CrashesErr`, why they
  cannot be read: a file of another user, a broken one, or one a newer tt
  wrote. A bare application is refused, and an application or an instance
  not found wraps `sdk.ErrNotFound`. `sdktest` fakes it:
  `WithLocalInstances` gives the instances it selects among, in the order
  and with the refusals of the core, and `LocalInstancesCalls` records the
  calls. `Services` has a
  method more, which a module that implemented it, as it must not, has to
  add.
- `tt package resolve` pins the exact tarantool, tt and, with
  `[platform].tcm`, TCM the project runs on in `app.manifest.lock`:
  `tarantool_version`, `tt_version` and `tcm_version` at its top, the
  version as `tt binary` names the installation of it, of the product the
  edition of the constraint names (`tarantool-ee` and `tt-ee` for `[ee]`).
  A pin that still satisfies `[platform]` is kept; a missing one is the
  installation of the project that satisfies the constraint, the active one
  first, else the Community tarantool and tt this tt runs with, else the
  newest release the sources of prebuilt archives of `tt binary install`
  have for the machine, the customer zone only when its credentials are in
  the environment. A program none of them has a version of is left
  unpinned with a warning and the resolution succeeds, as it did. `tt
  package update` without a name chooses the pins afresh; a build, `tt
  package add` and `tt package remove` keep those that still satisfy
  `[platform]`, drop the others with a warning and pin nothing new. A
  project whose active tarantool is another version than the pinned one
  warns as it did for one the lock bundles. The lock recorded only the
  versions an archive bundles, `bundled_*_version`, in the copy inside the
  archive, so nothing said which tarantool, tt and TCM a project was
  resolved for; the lock format is unchanged otherwise, and a tt that does
  not know the keys reads the lock as before.
- `tt package download` with no arguments puts the tarantool, the tt and,
  with `[platform].tcm`, the TCM the lock pins into the mirror too, for the
  machine it runs on: `DIR/binaries/<product>[-<flavor>]-<version>-<os>-<arch>.tar.gz`,
  listed with product, version, flavours, platform, file, sha256 and size
  in `DIR/binaries/tt-binaries-index.json`. The installation of exactly
  that version in the project is repacked, with no network, into the
  archive the product is installed from - tarantool and tt in the format
  of the Community products `sdk/bundle` defines, with the headers, the
  Lua files of `share/tarantool` and the license files of a tarantool, TCM
  and tt-ee as the archive of the customer zone with the executable at its
  root; else the archive is downloaded from the source `tt binary install`
  takes the product from, checked against the sha256 the source lists, and
  tarantool-ee always so, since an installation does not say whether it is
  a gc64 build. A tarantool archive without `include/tarantool/module.h` is
  refused, one of Tarantool 3.9 or later without its EmmyLua stubs is a
  warning, and a program the lock pins no version of, or one `[platform]`
  no longer allows, fails the download saying that `tt package resolve`
  pins it and `--no-binaries` skips the programs, after the others are
  downloaded. With `--no-binaries` no programs are downloaded, and the lock
  need not pin them. A second
  download replaces the archive of the same build and keeps the rest of
  the mirror. The mirror held the rocks and what the build backends
  download, and a machine with no network had no way to get the programs
  the project runs on.
- `tt binary install` installs from a mirror `tt package download` made,
  with no network: a directory among the rock servers of `--registry`, new
  to it and repeatable, else of `TT_REGISTRIES`, else of
  `[platform].registries` of the project, whose `binaries/` has a build of
  the version asked for is asked before the sources of tt, for every
  product, the Community tarantool and tt as prebuilt ones rather than
  builds from source, and each archive is checked against the sha256 of
  the index of the mirror; a version no mirror has is installed as without
  one. In the project scope of a project, `tt binary install tarantool`,
  `tt` or `tcm` given no version installs the version `app.manifest.lock`
  pins, tarantool-ee and tt-ee for an `[ee]` project, and says so; it
  installed the latest release. A tarantool installed from the mirror
  keeps its headers and its EmmyLua stubs, so `tt package build` and `tt
  emmylua` work offline after it. `tt package resolve` and `tt package
  update` pin a missing version from the mirrors of their rock servers
  too.
- `tt package pack` bundles the tarantool, the tt and the TCM the lock
  pins at exactly those versions, and its archive records them as the
  bundled ones: from the runtime cache, the installation of the project of
  that version, the archive of it a mirror among the rock servers of
  `--registry` or `TT_REGISTRIES` has - unpacked with its headers and
  `share/tarantool`, offline - or the active binary when it is that
  version. A pinned version none of them has fails the pack with exit code
  1, naming it and the `tt binary install` command that installs it; it
  bundled the highest version that satisfied `[platform]`, whatever the
  project was resolved for. A program the lock pins no version of is
  bundled as before.
- `tt package build --target OS/ARCH` and `tt package pack --target
  OS/ARCH` build the components of the package for another platform than
  the machine tt runs on: `linux/amd64`, `linux/arm64`, `darwin/amd64` or
  `darwin/arm64`, also spelled `linux-arm64`, with `aarch64` and `x86_64`
  for the architecture; another one is a usage error. The builds get the
  platform in `TT_PLATFORM_OS` and `TT_PLATFORM_ARCH`: `cargo` builds for
  the Rust target of it and links one of Linux with zig cc, `go` sets
  `GOOS` and `GOARCH`, `zig` passes `-Dtarget=<arch>-linux-gnu`, the musl
  one for a static program and `<arch>-macos` for darwin, to a build.zig
  that takes it, and `make` and `shell` read the variables. A `c`, `lua-c`
  or `cmake` component, which compiles with the toolchain of the machine,
  fails the build with exit code 1 before a hook or anything else runs,
  naming the component, the backend and both platforms, and so do a `go`
  build with `cgo = true`, a `zig` one whose build.zig takes no `-Dtarget`
  or whose `options` name a target, and a `cargo` one for darwin off
  macOS. The native modules a build made are checked against the platform
  of the build, as its programs were, for the machine too: a module of
  another platform fails the build with exit code 2 rather than where
  Tarantool loads it. A build for another platform keeps its state in
  `_build/target/<os>-<arch>/` - the stage, the records of the components
  and of the incremental builds, `TT_BUILD_DIR` of each component and the
  target directory of cargo - so that it neither takes what a build for
  the machine made as up to date nor removes it, and installs the package
  into `_build/target/<os>-<arch>/tree/` rather than into `.rocks/`, whose
  rocks are those of the machine; the dependencies and the path
  dependencies are installed into `.rocks/` and built for the machine as
  for any build. `tt package pack --target` makes the binary rock of the
  platform, `<rock>-<version>.linux-aarch64.rock` for `linux/arm64`, and
  the `.tt` archive labeled with it, `<package>-<version>-linux-arm64.tt`,
  with `--without-deps` alone: the archive with its dependencies, which
  would carry the Tarantool, the tt and the rocks of the machine, is
  refused before the build. `--debuginfo strip` of such a pack strips with
  `llvm-strip`. `tt package clean COMPONENT` cleans what the builds for
  every platform made of it. Every build was for the machine tt runs on:
  the SDK could ask a backend for another platform, the commands could not.
- A build backend of the SDK says whether its builds are made for another
  platform than the machine tt runs on, `build.Backend.Cross`: such a
  build gets that platform in `build.Context.Target`, and
  `build.Backend.CheckTarget` refuses a build for another platform of a
  backend without it, wrapping `build.ErrTarget`, which a `Preflight` that
  cannot build for the target wraps too. `make`, `shell` and `cargo` are
  such backends; `c`, `lua-c` and `cmake` are not, since they compile with
  the toolchain of the machine. `build.HostTarget` is the platform of the
  machine, `build.Target.String` names a platform `<os>-<arch>` and
  `build.Target.Cross` tells another one, and
  `buildtest.Harness.SetTarget` sets the target of a test with
  `TT_PLATFORM_OS` and `TT_PLATFORM_ARCH`. The target was always the
  machine, and a backend had no way to say it built for another one.
- A `cargo` build checks that the Rust targets it names are installed
  before anything is built, asking `rustc --print target-libdir --target
  <triple>` of the toolchain cargo runs, and fails with exit code 2 naming
  `rustup target add <triple>`: the musl target of a static program, which
  cargo reported as a missing `std` after it had compiled the module. A
  build for another Linux platform than the machine tt runs on, which
  `--target` asks for (`build.Context.Target`), builds the module for the
  gnu target of that platform and a static program for the musl one, and
  links them with `zig cc -target <arch>-linux-<abi>`, as cargo-zigbuild
  does, through a script tt writes into `cargo-zig/` of the state of the
  build, `_build/target/<os>-<arch>/cargo-zig/`, and names with
  `--config target.<triple>.linker`; the build scripts that compile C get
  it as `CC_<triple>`, with `zig ar` as `AR_<triple>`. A linker or a
  compiler the environment names for the target is kept, zig not on `PATH`
  fails the build, and a build for macOS on another system is refused. The
  C toolchain of the machine linked for the machine alone, so such a build
  failed at the link.
- `tt package download` with no arguments fetches, with zig 0.17 or later,
  the packages of every `zig` component of the project and of its path
  dependencies too, those its `build.zig.zon` pins by their `.hash`, of its
  dependencies and the lazy ones among them, with `zig build --fetch=all`
  into `DIR/zig/<hash>/`, which the components share and a second download
  extends. A `.url` dependency without a `.hash` fails the download, and
  so does zig 0.16 for a `build.zig.zon`. A build whose rock servers have
  the mirror, `TT_REGISTRIES=DIR tt package build`, checks with `zig build
  --fetch=all --system DIR/zig` that the mirror has every package, then
  builds with `--pkg-dir DIR/zig`, over a `ZIG_LOCAL_PKG_DIR` too, and
  fetches nothing; the build itself gets no `--system`, which would enable
  every system integration of the `build.zig`. A package the mirror lacks
  fails the build before zig builds, naming the mirror and `tt package
  download`. The first build of a zig component with dependencies on a
  machine needed the network to fetch its packages.
- `tt package download` with no arguments downloads the modules of every
  `go` component of the project and of its path dependencies too, those its
  `go.mod` requires and `go.sum` pins, with `go mod download` as a build
  downloads them - `GOPROXY`, `GOPRIVATE`, the module cache first - into
  `DIR/go/<module>/@v/<version>.{info,mod,zip,ziphash}`, the layout of a Go
  module proxy, which the components share and a second download extends;
  `go.mod` and `go.sum` are not written. A build whose rock servers have the
  mirror, `TT_REGISTRIES=DIR tt package build`, builds with
  `GOPROXY=file://DIR/go` alone, `GOSUMDB=off`, no private module and
  `-mod=readonly`, and downloads nothing: every module is checked against
  `go.sum`, and a module the mirror lacks fails the build, naming the mirror
  and `tt package download`. A component with requirements and no `go.sum`
  fails the download; one with a `vendor` directory downloads nothing and
  builds from it. The Go toolchain a `go` or `toolchain` line asks for is
  not mirrored. The first build of a go component on a machine needed the
  network to download its modules.
- `tt package download` with no arguments downloads the crates of every
  `cargo` component of the project and of its path dependencies too, those
  their `Cargo.lock` pins, of crates.io and of git, with `cargo vendor
  --locked --versioned-dirs --no-delete` into `DIR/cargo/<name>-<version>/`,
  which the components share and a second download extends. A build whose
  rock servers have the mirror, `TT_REGISTRIES=DIR tt package build`,
  builds the crates from it with `cargo --offline`, crates.io and the git
  repositories of `Cargo.lock` replaced by `DIR/cargo` through `--config`,
  and downloads nothing; nothing is written into the sources or the cargo
  configuration of the project. A crate the mirror lacks fails the build,
  naming the mirror and `tt package download`. The first build of a cargo
  component on a machine needed the network to download its crates.
- A build backend whose tool downloads what it builds with can download it
  ahead into the mirror `tt package download` makes: a build of the SDK
  that is a `build.Vendorer` is asked, by `tt package download` with no
  arguments, after the rocks of the lock, to download what the build of its
  component would into `DIR/<backend>`, for every component of the project
  and of the path dependencies of its lock, and a build whose rock servers have
  that mirror gets the directory in `build.Context.Vendored`, of the first
  server that is a directory and has one, to build from it offline.
  `buildtest.Harness.Vendor` runs it in a test. A mirror held the rocks
  alone, and a component whose tool downloads needed the network.
- `tt binary install --yes` (`-y`) answers yes to the questions of the
  installation: whether to build Tarantool from source on an OS whose
  packages tt does not know without checking the dependencies, and whether
  to look for newer commits of an installed `master` and rebuild it. They
  are asked on a terminal only, as the confirmations of `tt instance stop`
  are: an answer piped into the standard input is not read any more, and
  `--yes` takes its place.
- A build of Tarantool from source checks its dependencies on Gentoo, Arch
  Linux and Alpine Linux, and on the distributions `ID_LIKE` of
  `/etc/os-release` derives from them, such as Manjaro, EndeavourOS and
  postmarketOS, and names what is missing with the command that installs
  it: `emerge --ask --noreplace dev-build/cmake dev-vcs/git`, `pacman -S
  --needed cmake git`, `apk add cmake git linux-headers`. Portage is asked
  through its package database, `/var/db/pkg`, pacman with `pacman -Q` and
  apk with `apk info -e`. Alpine Linux, whose musl the prebuilt Tarantool
  does not run on, builds Tarantool from source. tt asked `Unknown OS,
  can't check if dependencies are installed. Proceed without checking?` on
  all of them.
- `tt instance check`, `tt instance start` and `tt instance restart`
  validate the cluster config of the instances against the schema of the
  Tarantool config that `tt cluster show --validate` uses. `check` fails
  with exit code 1 and `start` and `restart` start nothing and stop
  nothing, and the error names the config file and every problem on a line
  of its own, a key the schema does not know as `unknown option
  memtx.memroy`. A typo in `config.yaml` passed `check` with exit code 0 and
  showed only in the log of the instance once it failed to start.
  `--no-validate` of `start` and `restart` starts the instances all the
  same. The configs of the built-in templates pass.
- `tt instance status --scope user` and `--scope system` with no target show
  every instance of every application installed in the scope, the answer to
  "what runs for me, or on this host", warning of an application whose
  description cannot be read; with nothing installed they say so and exit
  with 0. They failed with `--scope user needs a target`.
- `tt instance status --details` of an instance that does not run tells how
  its last process ended and when: `it exited with code 1, at 2026-11-17
  00:39:27`, `stopped, it exited with code 0`, `it was killed by tt
  instance kill`, or the failure its watchdog ended with, and, unless it was
  stopped cleanly, the last lines of its `tt.log`. The watchdog records the
  exit in `var/run/<app>/<inst>/last_exit.json`, and forgets it when it
  starts the instance again; `-o json` and `-o yaml` give it as `last_exit`,
  and the plain status says when some instances ended without a stop. A
  crashed instance showed a bare `NOT RUNNING`, the same as one never
  started.
- `tt package switch NAME VERSION --scope user|system` makes another
  installed version of an application active, as `tt binary switch` does for
  a binary, so a rollback no longer needs the old archive, `--force` and a
  stop of the instances. It points `<root>/apps/<name>` at the version in one
  rename while the instances run; they keep the version they started from
  until `tt instance restart`, as after an upgrade, and the units of
  `tt service systemd` need no change. It refuses a version that is not
  installed, naming those that are, and one whose bundled Tarantool is gone
  from the scope; without a version it offers the installed ones on a
  terminal and lists them otherwise.
- `tt package install` and `tt package switch` in the user and system scopes
  name the running instances that do not run the version they made active,
  with the `tt instance restart` or `systemctl restart` that moves them.
  `tt instance status --details` shows the version of the application every
  running instance runs, with "restart pending" when another one is active,
  and `-o json` and `-o yaml` give it as `version` and `restart_pending`. The
  watchdog records the directory it started the instance from in
  `var/run/<app>/<inst>/app.dir`.
- The documentation has a how-to page on running an application in a Docker
  container: an image that installs the archive into the system scope and
  runs `tt instance start --foreground --scope system`, `docker exec` for
  the other instance commands, a volume for the data, and the pair of the
  host that publishes a port and takes a password from the environment.
- The documentation has a how-to page for support engineers on a crash of
  Tarantool: where the kernel puts the core, packing it on the customer's
  host with `tt coredump pack`, from a core file or as the pipe of
  `kernel.core_pattern`, a hung instance and `tt instance kill --dump`,
  gcore and `gcore-pages`, a tarantool without debugging information and
  the static deb, what the archive holds and how to handle it, and an
  archive of tt 2; on the support host, a Docker image of Ubuntu 26.04 with
  gdb 17.1 that runs `tt coredump inspect --experimental`, the warnings
  before gdb starts and what to do of each, and `lj-bt`, the fibers, the
  Lua stack, tuples and the Lua heap in gdb.
- Rock servers that publish a `tt-rocks-index.json`, an index that names
  every file of a rock version by URL with its sha256, so the rocks may live
  on release pages and the index in git. Resolving reads the rockspec the
  index lists, checked against its sha256, without downloading a rock, and
  `app.manifest.lock` pins the sha256 of every file of the version, the rock
  of each platform and the rockspec, as
  `artifacts = {linux-x86_64 = 'sha256:…', rockspec = 'sha256:…'}`. Every
  install of such a rock - `tt package build`, `tt package fetch`, `tt test`,
  `tt package install` of an archive packed `--without-deps` - checks the
  file of its platform against the lock before unpacking it, and fails on a
  file that differs or a platform the lock pins none for, telling how to pin
  them anew (`tt package resolve`). The lock format stays `0.1`: a lock
  without `artifacts` installs as before.
- A version a rock index marks `"yanked": true` is passed over when tt
  resolves afresh (`tt package add`, `tt package update`, a first build),
  while a lock that pins it keeps resolving to it and installs it; a
  constraint only yanked versions satisfy fails saying so.
- tt writes the rock index. `tt package pack --out`, `tt package download
  --dir` and `tt wasm rock --out` write `tt-rocks-index.json` beside the
  LuaRocks manifests, made from every rock and rockspec of the directory with
  URLs relative to it, so a project that depends on a rock from such a
  directory pins the sha256 of its files in the lock and every install checks
  them. `tt package index DIR` writes it for a directory filled otherwise,
  with the rocks of the jobs of a CI matrix say, and with `--index FILE` and
  `--base-url URL` an index kept apart from the rocks, for rocks on release
  pages and the index in a git branch. An index that is there is updated: the
  versions of the directory are listed anew, keeping `"yanked": true`, those
  whose files are gone are dropped, those listed with files elsewhere are
  kept, and a version of the directory listed elsewhere fails the command.
  The registry `tt wasm prepare --from` packs into gets no index, and one
  that is there is kept current.
- `tt emmylua prepare` declares the `emmylua` rock from the rock index of
  tarantool-contrib/rocks-repo
  (`https://raw.githubusercontent.com/tarantool-contrib/rocks-repo/index/`,
  the default of `--rock-server`), which serves the rock of every platform,
  so the lock pins them all; `--from` packs a local build into
  `.tarantool/registry` as before. A rock server takes any `--version`;
  only `--from` and `tt emmylua rock` need a release tt knows.
- `tt emmylua check`, `doc`, `fmt`, `ls` and `config` work outside every
  project, with no `prepare`: the programs are those of the `emmylua` rock
  of the rock index (`--rock-server`, `--version`), fetched on the first run
  into `<user cache>/tt/emmylua/programs/<sha256>/`, checked against the
  sha256 of the index and said so on stderr, and taken from there offline
  after. The configuration is written into the cache too, one file for each
  directory, with the stubs of the Tarantool tt finds and the modules of
  `.rocks/` of the directory: an editor can run `tt emmylua ls` in any
  folder, and `config` no longer writes `.tarantool/emmylua/` into a
  directory that is not a project. `--library DIR` adds a directory of
  modules to the libraries, in a project as well. A rock server out of reach
  is named, with how to work offline: in a project, or with `--rock-server`
  naming a directory of rocks. `tt emmylua prepare` outside a project says
  that the other commands need none.
- `[products.NAME].rock`: release a product as a rock of its own name, so a
  package is several rocks, a module and its tools say. The default product
  is the rock of the package; products of two rocks share no component, and
  the `_version.lua` of a product with a rock of its own goes under its name.
  `tt package pack --format rock` packs a product as its rock, and a `path`
  dependency named after the rock of a product builds that product.
- A rock's dependency on `tarantool` is checked against `[platform].tarantool`
  instead of looked for as a rock no server has, which failed the resolution:
  a rock no version of it meets fails it, and one its lowest version does not
  meet is a warning to raise the lower bound. The rock `tt package pack
  --format rock` packs declares `[platform].tarantool` as its dependency on
  `tarantool`.
- `tt package pack --format rock`: pack the package as a rock for other
  projects to depend on, the binary rock of the platform or an `.all` rock
  of a package with no native file, with its rockspec beside it. The
  rockspec is made from the manifest, so a project needs none: the
  dependencies are the ranges it declares and the source is
  `[package].repository` at the tag of the version. `--out` is indexed as a
  rock server, keeping the rocks already there, `--revision` sets the
  revision of the rock, and `--format tt,rock` packs the archive and the
  rock from one build. A path dependency and a product with no rock of its
  own fail a pack of a rock or a source rock before the build.
- `tt package pack --format rock-src`: pack the source rock of the package,
  the same rockspec with the files git tracks, submodules included, and a
  `VERSION` file of the version, reproducibly.
- LuaRocks with no tt, `tt rocks` of tt 2 included, builds the source rock
  of a tt package, `tt package pack --format rock-src`, and its bare
  rockspec from the repository, into the files of the binary rock of the
  same pack: `lua/`, `lib/` and `bin/` alike, `doc/` with more. LuaRocks
  installed such a source rock with no module in it. The rockspec installs,
  by `build.install`, the files of the layout the source rock holds where
  the binary rock has them, and its `_version.lua` from `build.extra_files`,
  the bytes of the binary rock, so neither the source rock nor the
  repository holds a generated file. A package with build blocks builds by
  `tt-rock.sh`, a script of sh the rockspec carries in `build.extra_files`,
  which a build table of type `command` runs with `CC`, `CFLAGS`, `LIBFLAG`
  and `LUA_INCDIR` of LuaRocks, given on its stdin, so that the shell runs
  nothing of the name of a tree, one with a quote say: the script sets the
  `TT_*` variables of a build of tt, for the machine `uname` names, a
  module `.so` or `.dylib`, looks for the tools of every build with
  `command -v`, runs `pre_build`, each component in the order of the
  product, in its working directory with the `env` of its block, by the
  commands tt runs, copies what `output` lists, and runs `post_build`, all
  into `.tt-rock/stage/`, which its install copies into `LUADIR`, `LIBDIR`
  and `BINDIR`, given so too. The builds of
  `make`, `shell`, `cmake`, `go`, `cargo` and `zig` are made so, and those
  of `c` and `lua-c` but for `static = true` and `bundle`; the pack warns
  once of what a script lacks against a build of tt, such as the cache of
  the objects of `c`, and writes it into the comments of `tt-rock.sh`. The
  script lays out the files of `output` and of the source rock that
  `build.install` cannot install, and no other file a build makes, so the
  rockspec is the same whether the project was built or not; the pack that
  built the package warns of a file its layout took that neither is. A
  package with a build that is made with tt alone - of another backend, of
  `static = true` or `bundle`, built out of the project, or with an `env` sh
  cannot set - has a rockspec that fails under LuaRocks, naming the
  components and hooks that need tt, their backends and the field, and the
  pack of its source rock warns so. tt builds a source rock from its
  manifest as ever. A file at a path of the layout `build.install` cannot
  say, a directory with a dot in its name or a Lua file with one before
  `.lua`, is laid out by `tt-rock.sh`, which runs no build for a package
  with no build block, and a file of the source
  rock at `tt-rock-version.lua`, `tt-rock.sh`, `.tt-rock/` or
  `.luarocks.patches.applied` of the root fails the pack of either rock. A
  file of the layout git ignores is left out of the source rock with a
  warning, as one it does not track is.
- A build backend of the SDK says whether its builds are made without tt
  too, `build.Backend.Exports`: each build of such a backend is a
  `build.Exporter`, whose `Export`, given a `build.ExportContext`, returns
  a `build.Export`, the script of sh that makes what `Run` makes, the tools
  it runs and what it lacks against `Run`; the doc of `build.Export` is the
  contract of the variables the script sees. `build.Backend.ValidateBuild`
  refuses a build of a backend that says so and is no `Exporter`, or has an
  `Export` of another signature, and an `Exporter` of a backend that does
  not, whose own `Export` of another signature it leaves alone. A build
  whose field has no counterpart in a script fails its
  `Export` with `build.ErrNoExport` and the `FieldError` of the field,
  `build.NoExportf`, and `build.ShellQuote` quotes a literal as one word of
  sh. `buildtest.CheckExport` and `buildtest.CheckExportHook` run `Run` and
  the script on two copies of one project and compare what they made, by
  path, by mode and by bytes but for a native file, and
  `buildtest.Harness.Export` and `buildtest.Harness.RunExport` run an
  export in a test. Each backend of the module `build` that exports is
  checked so.
- A registry dependency whose servers have no rock of the platform, but the
  source rock of a tt package, is built from it with its manifest, in
  `_build/src/` of the project, and installed at the version and revision
  the lock pins.
- A `path` dependency on a directory holding `app.manifest.toml` is built
  from its manifest: the components of its default product, their layout and
  `_version.lua`, in `_build/path/<name>/` of the project, and installed into
  `.rocks/` as the rock of its package, which the dependency is named after.
  Its version is the one tt derives in its directory, and its dependencies,
  those of its default product, are resolved with the project's; its
  `[dev_dependencies]` and its lock are not used, and its hooks are not run
  and a rockspec beside the manifest is ignored, each with a warning when the
  lock is resolved. Its content hash leaves out
  `.git/`, `_build/`, `.rocks/`, `_runtime/`, its lock and what its
  `.gitignore` files ignore, so building it does not make the lock out of
  date; a new version of it does.
- `tt wasm rock --from <module> --arch <arch>`: pack a local build of the
  tarantool-wasm module as the rock of a platform, for a release with no
  build of it to download; the rocks already in `--out` stay, so a run for
  each build fills one rock server.
- `tt data cat` and `tt data play`: read snapshots, write-ahead logs and
  vinyl logs in Go, without a local Tarantool. The files are read the way
  Tarantool recovers: the newest snapshot within the bounds, then the logs in
  the order of their vclocks without the transactions the snapshot already
  contains. `--from-vclock` and `--to-vclock` bound the range by vclock,
  `--from` and `--to` the LSNs of one replica, both ends included, and a
  bound inside a transaction takes the whole of it. `--space` takes a name
  the snapshot defines, `--skip-corrupt` skips a damaged block.
- `tt data cat -o yaml|json|lua`: JSON is JSON Lines, an object a row with
  the `HEADER` and `BODY` of the xlog module; the bodies of RAFT, synchronous
  replication (`RAFT_PROMOTE`, `RAFT_DEMOTE`, `RAFT_CONFIRM`,
  `RAFT_ROLLBACK`) and vinyl log rows are decoded, and `-o lua` writes
  statements that remake binary values, 64-bit integers, decimals, UUIDs,
  datetimes and intervals as they were.
- `tt data cat` reads vinyl runs: the `.run` and `.index` files named, and
  those of a directory with `-r`, after the journals. A statement has the
  `space_id` and `index_id` of its path, its flags (`deferred_delete`,
  `skip_read`) and, for an UPSERT, a list of operations for each UPSERT
  squashed into it; the `RUNINFO`, `PAGEINFO` and `ROWINDEX` rows are
  decoded. The bounds take the statements by their LSN, the vclock signature
  of their transaction, `--space` by the path, and `--timestamp` leaves the
  runs out. `-o lua` writes the statements of a run of a primary index, which
  are in key order and remake no space; `tt data play` refuses a `.run` or
  `.index` file.
- `tt data play` applies the changes in one IPROTO stream, in order and
  `--batch` requests in flight, a transaction of several rows in a stream
  transaction (`--txn-mode auto|stream|row`; `auto`, the default, goes on row
  by row from the first transaction a target without
  `memtx_use_mvcc_engine` cannot take whole). `--on-error stop|skip`,
  `--dry-run`, which checks the spaces of the target, a summary of what was
  applied, exit code 3 when only some transactions were, and
  `--sslpassword`/`--sslpasswordfile`. A request keeps the index and the
  index base of its row, so an UPDATE or DELETE of a secondary index and
  the operations of an UPDATE or UPSERT from Lua apply as they did; an
  `INSERT_ARROW` of Tarantool Enterprise is applied as one too, and
  `-o lua` names it in a comment, having no Lua form for it.
- `sdk/tuple`: a module that decodes the MessagePack values of Tarantool and
  renders them as text, JSON, YAML and Lua, for `tt data` and the modules
  that print tuples. It writes them with no loss as well: JSON that tags the
  values JSON has no type for (`AppendTaggedJSON`, `ParseTaggedJSON`), the
  text of a field of a space by its type, as a cell of CSV holds it
  (`AppendField`, `ParseField`), and the MessagePack Tarantool writes
  (`AppendMsgpack`). Decimals, datetimes and intervals are printed as
  Tarantool prints them: a datetime keeps the name of its time zone.
- `sdk/fetch`: a module that downloads files over HTTP with the standard
  library only, for tt and the modules that download release assets: a
  client with a timeout and a bound on the size of a body, a fetcher that
  checks the SHA-256 of a file and keeps it in a cache directory named by
  it, and the unpacking of one file of a `.tar.gz` archive (`UnpackFile`).
- `sdk/scope`: the rule of what a project is and where it is looked for -
  `FindProject`, which climbs to the nearest directory with an
  `app.manifest.toml` or an instance template and finds none inside an
  installed version - and the roots of the project, user and system scopes,
  which tt binary, tt package and tt instance share. It was internal to tt;
  in the SDK, a module finds its project by the rule the core follows. It
  depends on the standard library only.
- `sdk/bundle`: the contract of a source of prebuilt archives - list the
  builds of a product for a platform, fetch one - and
  `core.WithBundleSources`, with `[distribution] bundle_sources` in
  `tt.manifest.toml`: a distribution of tt chooses where `tt binary install`
  and `tt binary search` find Tarantool Enterprise, the SDK, TCM and tt-ee,
  and where `tt binary install` takes the prebuilt Tarantool Community and
  tt of a release. tt has, as before, the customer zone of tarantool.io
  (`customer-zone`, `core.CustomerZone`), the static deb packages of
  rws.tarantool.org (`rws`, `core.RWS`) and the releases of tt on GitHub
  (`github`, `core.GitHubReleases`); with `bundle_sources = []` it has none,
  and no `--credentials-file`, installs the Enterprise products from
  `--local-dir` only and builds Tarantool Community and tt from source. A
  source that lists the SHA-256 of an archive has it checked; one that has
  no build of a Community release, or reports `bundle.ErrNotFound` for its
  archive, makes tt build it from source.
- `backend = "cmake"` builds the CMake project of `cwd` for a module or an
  executable component, out of the source in `TT_BUILD_DIR`,
  `_build/component/<component>/`, which stays between builds: `cmake -S -B`
  with `-DCMAKE_BUILD_TYPE` of `build_type` (`RelWithDebInfo` by default) and
  `-D<name>=<value>` of `variables`, then `cmake --build --parallel` of
  `targets`, all by default.
  The files `output` lists, relative to the build tree, are copied into
  `TT_OUTPUT_DIR`, and one the build did not make fails it; on macOS a `.so`
  of a module is copied as `.dylib`. The prefix of Tarantool is added to
  `CMAKE_PREFIX_PATH`, so `FindTarantool.cmake` finds its headers.
  `--rebuild` configures a new build tree, and so does a build of a moved
  project. A missing `cmake` fails the build before anything is built.
- A component build and a hook get `TT_TARANTOOL_PREFIX`, the install prefix
  of the Tarantool tt builds for, and `TT_TARANTOOL_INCLUDE_DIR`, the
  directory of its `module.h` and `lua.h`, when tt knows them: a `make` or
  `shell` build of a C module compiles against the headers the `c` and
  `lua-c` backends do.
- `static = true` on the build of a module component, of every backend:
  each native file the build writes into `TT_OUTPUT_DIR`, or the layout
  takes from the component, needs no shared library but those of the C
  library - `libc`, `libm`, `libdl`, `libpthread`, `librt`, the loader and
  `libgcc_s` on Linux, `libSystem` on macOS - which Tarantool has loaded
  itself, so the binary rock of the module loads wherever Tarantool runs. A
  file that needs another, `libsasl2.so.2` say, fails the build with exit
  code 2, naming the file and the library, to be linked in statically or
  loaded with `dlopen`; one that needs a newer glibc than the Tarantool it
  is built for builds with a warning. On an executable component of
  `cmake`, `make` or `shell`, `static = true` checks its programs as it
  does those of `go` and `cargo`.
- A component build gets `TT_BUILD_DIR`, `_build/component/<component>/`, a
  directory of its own for what it makes on the way - object files, a build
  tree - which is there when the build starts, stays between builds and is
  emptied by `--rebuild`: a `make` or `shell` build can build out of its
  sources, and leave those of a path dependency, another checkout, alone.
- `tt -V package build` logs the command line of every build and hook it
  runs, and the directory it runs in, before what the command prints: the
  `cc` line of a `c` or `lua-c` component, the `make`, `cmake`, `go` and
  `cargo` lines, the command of a `shell` build. Only a failure showed it.
- `cflags` and `ldflags` of a `c` or `lua-c` build, and of its
  `platforms.<os>`, appended to those of the build: flags of the compiler and
  of the link, one per entry, where a project could only pass them through
  `CFLAGS` of the environment. The `cc` line is
  `$CC [-O2] -fPIC <cflags> <$CFLAGS> -I<headers of Tarantool> -D… -I… -shared
  <ldflags> -o <module>.so <sources> -L… -l… <$LDFLAGS>`: tt's flags, then
  the project's, then the user's, so `CFLAGS="-O0 -g"` or `-Wno-error` of
  the environment wins over the project's flags, and `-O2` is left out when
  `CFLAGS` is set, even to nothing. `ldflags` is the field of `go` it was,
  shared by the three backends.
- `--auth-type auto|chap-sha1|pap-sha256` and the `auth_type` parameter of
  the query of a URI choose the authentication method of a binary
  connection, as `security.auth_type` of Tarantool names it, for
  `tt connect`, `tt data play`, `tt replicaset`, `tt cluster topology` and
  the `tt backup` commands that dial an instance (#1434). `auto`, the
  default, is what tt did: over TLS the method the server names, over a
  plain connection chap-sha1. pap-sha256 sends the password as it is, so it
  needs TLS (`transport=ssl` or the `--ssl*` flags) and Tarantool Enterprise
  or Community 3.9 and newer; asked for over a plain connection it is refused
  before anything is dialed, as `net.box` refuses it. A flag and the query
  both setting it is an error, as for the TLS settings. Over a plain
  connection to a server whose `auth_type` is pap-sha256, a refusal of the
  credentials says that the user's method needs the ssl transport: a user
  whose password was set before the `auth_type` changed still logs in with
  chap-sha1, and over TLS with `--auth-type chap-sha1`. `sdk/dial` takes the
  method on the plain transport too and has `ParseAuth`.
- A module of tt may provide build backends of its own
  (`github.com/tarantool/tt/sdk/build`), which build the components whose
  block names them as those of tt do: the module gives each its fields, its
  checks of them and what it builds, and tt runs it in the same pipeline -
  the preflight before anything is built, the environment of the build, the
  layout, the stage, `incremental`, the modules, data files and programs it
  makes - and lets a hook name one that says it runs hooks. The backends of
  tt are written against the same contract, and are a module too: `build` (`github.com/tarantool/tt/modules/build`), a standard module,
  which `tt version --modules` lists. The core has no backend of its own: a
  distribution that excludes `build` builds no component with a build block,
  `building component "<name>": no module of this tt provides backend
  "<backend>"`, and runs no hook, `hooks.pre_build: backend "shell" is not
  supported: no module of this tt provides a backend that runs hooks`.
  A module may provide checks of the files of a package by their suffix as
  well, which every build runs on the files the components lay out and the
  data files their builds make, whatever backend made them. The preflight,
  the inputs of an incremental build and a file check are given the context
  of the build, and a build whose method of one of them has another
  signature, which tt would never call, fails the check of the manifest.
  `LockedVersion` of the Context answers during the preflight, which runs
  before the lock is resolved, from `app.manifest.lock` when it is fresh,
  and pins nothing when it is stale or missing. A
  build that leaves a file of a type its backend does not produce - a
  module of a backend of data files - fails with exit code 2, where the
  file was installed and recorded as made. The contract carries no fact of
  one language or of a deprecated manifest form: a backend is told what a
  component wants (`Component.Wants`), the `kind` of `manifest_version
  0.1` staying the core's, and which Tarantool it builds for, while the C
  toolchain is that of `c` and `lua-c`. The result types, module, data and
  program, are a closed set on purpose, the places of a rock; the
  directory of the modules is `Dirs.Modules`. `build.Typed` makes the `New`
  of a backend of a function of its own configuration type, and
  `sdktest.RunModule` runs the commands of a module of backends and checks
  them as tt does when it starts. `sdk.RegistryFlagUsage` and
  `DependencyMove.String` give a module the help of `--registry` and the
  lines of the moves of a lock that `tt package` prints.
- The SDK gives a module the project it works on as tt package works on it,
  where only the core could: `Project().Root()`, the project the directory
  of the command is in, as the project commands of tt find it;
  `Project().Manifest()`, what its manifest declares, the package, the
  dependencies and the components with their build blocks whole - the
  common fields and those of the backend, which `ManifestBuild.Decode`
  decodes into the configuration of the backend as the core does;
  `Project().AddComponent()`, which appends a component to the manifest,
  every other line kept, and checks it with the backends of the tt,
  `UpdateComponent()`, which changes its fields where they are written, and
  `RemoveComponent()`, none of which resolves the lock or needs a Tarantool;
  `Project().Resolve()`, which resolves the lock as `tt package resolve`
  does, without a Tarantool as a build does when there is none;
  `Project().ReadLock()`, what the lock pins and whether it is fresh;
  `Project().RemoveDependency()`, as `tt package remove`;
  `Project().Build()`, which builds the package or the components it names
  with the code of `tt package build`, arguments passed through to the
  build of one component (`Context.Args`), and says what each made and
  whether it was up to date; and `Project().BuildContext()`, the Context a
  build of a component runs in, with nothing built, for a command that runs
  the tools of its backend; `Project().ScopeDir()`, its
  `.tarantool`, the project scope; `Project().PrepareEnvironment()`, which writes
  `.env/activate.sh` as the first `tt binary install` into the project
  does; and `Rocks().Index()`, which makes a directory a rock server with
  the rock index of tt, as `tt package index` does. `sdk/execfile` writes a
  program with no fork of the process in between, so that it does not fail
  to start with `text file busy` while tt starts another process; the
  core writes its programs through it. `Project().AddDependency()` and
  `Install()` work on `Root()`, where they worked on the directory of the
  command and failed below the root of a project; `tt emmylua prepare`,
  which runs in the root, is as it was. `AddDependency()` of a dependency
  with a registry over a declaration there sets its version and its
  registry, where it left the declaration as it was, and reports the
  registry it had; `tt wasm prepare` and `tt emmylua prepare` keep a
  declaration there as before, reading the manifest first. `tt wasm new`
  needs no Tarantool any more. `sdk/sdktest` fakes all of it.
- A component makes what its build makes, any of a module, a data file and
  a program at once, where a component was of one kind: one `cargo`
  component of a package with a library and a binary builds both,
  `module = "fast"` the module and `bin = "fastctl"` the program, into
  `.rocks/lib/tarantool/<namespace>/` and `.rocks/bin/`. An entry of
  `output` of `make`, `shell` and `cmake` may be a table that says where
  the file goes, `{ path = "build/tool", to = "bin" }`, `to` being `lib`,
  `share` or `bin`; a string is a module, as before, but of a backend that
  makes one type of file only, which it is then: a data file of a backend of
  data files. One file may be written alone, `output = "dist/calc.wasm"`,
  for `output = ["dist/calc.wasm"]`, and a value of another type is told
  in the terms of the manifest, `output must be a file, a table { path =
  ..., to = ... } or an array of them, got integer`. A program of `output`
  is a program of the component, found by `tt instance` and checked as
  every program is. A `go` component lays out what its `include` names,
  where an executable component could have no `include`: only the default
  include, the Lua of the sources of a Go program, is off for `go`.
- `backend = "zig"` builds a component with `zig build` of its `build.zig`:
  `module = "hello"` takes the module it installed, `lib/hello.so` as
  `installModule` of zig-tarantool installs it or `lib/libhello.so` as
  `b.installArtifact` does, into `.rocks/lib/tarantool/<namespace>/`, and
  `bin = "hello-client"` the program, into `.rocks/bin/`; one block may name
  both. zig build installs into `_build/component/<component>/zig-out/`
  and keeps its cache beside it, out of the sources; `steps` are the steps
  run, `optimize` the mode, `ReleaseSafe` by default, passed as
  `--release=<mode>`, and `options` the `-D<name>=<value>` of the
  `build.zig`. `incremental` is allowed, and `static = true` builds a
  program of a block without a module for musl when the `build.zig` takes
  `-Dtarget`. The backend is one of the standard module `build`, written
  against the SDK alone; see the how-to "Build a module in Zig". zig, 0.16
  or 0.17, is the user's to install.
- `[distribution] standard` and `exclude` in `tt.manifest.toml`: a
  distribution of tt takes the standard modules of its core - the ones the
  official tt is built with, `aeon`, `build`, `coredump`, `emmylua` and
  `wasm` now, which the package `github.com/tarantool/tt/v3/standard` lists -
  at the commit of the core, without listing them in `[dependencies]`, and
  gets the ones a newer core adds. `standard` is on by default;
  `exclude = ["aeon"]` leaves modules out, their code too, and `"builtin"`
  in it is `builtin = false`. A module of `[dependencies]` named as a
  standard one takes its place, and the build warns of it unless `exclude`
  names it too. `tt.manifest.lock` names the standard modules the binary
  has, `standard = ['aeon', 'build', 'coredump', 'emmylua', 'wasm']` in
  `[core]`. A core before 3.0.0-alpha.3 has no such package: a
  distribution built on it needs `standard = false`.
- `tt package clean [COMPONENT]` removes what the builds made, and nothing
  else: `_build/` but its lock - the build trees, the records of the
  incremental builds and of what the components made, the stages, the
  builds of path dependencies, the archives of `tt package pack` in
  `_build/pack/` - and the rock of the package in `.rocks/`, by the files
  its rock manifest lists. The dependencies, the guest packages, the
  manifest, the lock and the sources stay. A component named is cleaned
  alone: its build tree, its records and its files in the stage, and the
  rock of the package, which the next build installs again with the
  component built, incremental or not. `--dry-run` prints what would go;
  `-V` lists the files of the rock. A build backend cleans what its tool
  leaves beside the sources (`build.Cleaner`, `Clean(ctx, c)` of a build,
  run first, which `buildtest.Harness.Clean` runs in a test), and
  `[hooks.clean]` of the manifest runs on a clean of the whole package for
  what the project generates itself. `Project().Clean()` of the SDK is the
  same, for `tt wasm clean NAME`.
- The commands that change a project hold its lock, an flock of
  `_build/tt.lock`: `tt package build`, `fetch`, `pack`, `clean`, `add`,
  `remove`, `update`, `resolve`, `install` and `uninstall` in the project
  scope, `tt test` while it builds, and the methods of `Project()` of the
  SDK that change the project. Two of them on one project, which raced on
  `_build/`, `.rocks/` and the lock, run one after the other: the second
  waits, `waiting for another tt working on the project DIR (pid N)`, until
  the first is done or Ctrl-C. The commands that only read, `tt package
  deps` and `list`, wait for nothing. The lock goes when tt exits, however
  it exits. A tt that a hook or a build runs on the same project works
  under the lock of the tt that runs it, named in `TT_PROJECT_LOCK`, rather
  than wait for it. `Project().Lock()` takes it for an operation of a
  module of several steps; the methods of `Project()` given the context it
  returns work under it.
- `tt binary workspace` writes the Go workspace for developing the local tt
  modules of a distribution together with a checkout of the core, the one
  of `[core].path` or `--core`: a `go.work` that uses every
  `[dependencies]` module given by a path and replaces the core, every
  module of its repository and every `go.mod` under its `sdk/` - and the
  directories of `[replace]` - with their directories, with no version, so
  `go test` and gopls build the modules on the SDK of the checkout even
  while their `go.mod` requires a commit that is not pushed. The
  `go work init . ../tt/sdk ...` the docs gave fails then with `unknown
  revision`. The file goes beside the manifest for the modules in its
  directory and into the directory of every other module; tt rewrites a
  `go.work` it wrote, overwrites another only with `--force`, and
  `--remove` deletes only its own, with `go.work.sum`; `--dry-run` prints
  what it would write. The content hash of a local module, and its copy in
  a bundle, leave `go.work` and `go.work.sum` out: the build does not read
  them.
- C++ in `c` and `lua-c` builds: a source of `.cc`, `.cpp`, `.cxx` or `.c++`
  is compiled with `CXX` of the environment, `c++` by default, with
  `cxxflags` of the block (and of `platforms.<os>`) and `CXXFLAGS` of the
  environment, and the module is linked with `CXX` when a source is C++. On
  Linux a build with `static = true` links `libstdc++` into the module,
  `-static-libstdc++ -Wl,--exclude-libs,ALL`, as Tarantool has it linked in;
  without `static` the module needs the `libstdc++.so.6` of the machine, as
  the static one of a new gcc needs a new glibc. `zig c++` links its own
  `libc++` in anyway, and its link gets neither flag. On macOS
  `static = true` allows `/usr/lib/libc++.1.dylib`, which Tarantool needs
  itself. `CXX` and
  `CXXFLAGS` in `env` of the block are refused, as `CC` and `CFLAGS` are.
- `c` and `lua-c` builds compile only what changed: an object is compiled
  again when its command line, the compiler, an environment variable the
  compiler reads, its source or a header its last compile read changed, and
  the module is linked again when an object or the link changed or the
  module is gone; the cache is in `_build/component/<component>/`, and
  `--rebuild` drops it. Every build writes
  `_build/component/<component>/compile_commands.json` there too, for
  clangd and other tools.
- `pkg_config = ["openssl", "libsasl2 >= 2.1"]` of a `c` or `lua-c` build
  (and of `platforms.<os>`) takes the flags of the packages from
  pkg-config: those of `--cflags` go to every compile, C and C++, after
  `defines` and `include_dirs`, those of `--libs` to the link, after
  `libraries`, both with `--static` for a build with `static = true`. The
  program is `PKG_CONFIG` of the environment tt runs in, `pkg-config` by
  default, split into words as `CC` is, and looked up in the `PATH` of the
  build; `PKG_CONFIG` in `env` of the block is refused, while
  `PKG_CONFIG_PATH` there reaches it, as pkg-config runs with the
  environment of the build. A program that is not there, or a package it
  does not know, fails the build before anything is built, naming the entry
  and what pkg-config printed. The flags, and `PKG_CONFIG_PATH`,
  `PKG_CONFIG_LIBDIR` and `PKG_CONFIG_SYSROOT_DIR`, are of the cache of the
  objects and of the link.
- An entry of `libraries` of a `c` or `lua-c` build that has a `/` or ends
  in `.a` is a library file, relative to `cwd`: `libraries =
  ["vendor/libfoo.a"]` links it as it is, in its place among the `-l`, and
  a change of the file links the module again. A build with
  `static = true` links each library of `libraries` and of `pkg_config`
  from its static library, `lib<name>.a`, found in `library_dirs`, the `-L`
  of pkg-config or where the compiler finds it (`-print-file-name`), with
  GNU ld, lld, ld64 and `zig cc` alike: `-lfoo` no longer takes
  `libfoo.so` when `libfoo.a` is beside it. The libraries of the C library,
  `c`, `m`, `dl`, `pthread`, `rt`, `gcc_s` and `System` on macOS, are linked
  as they are, and so is a library with no static one, which the static
  check then reports. A link that fails because a static library was not
  built with `-fPIC` - `libz.a` of Debian and Ubuntu is not - says so,
  naming the library.
- A `c` or `lua-c` module links a library another component of the package
  builds: the build of that component sends it to `to = "link"` of its
  `output` (`make`, `shell`, `cmake`), with its headers, which tt copies
  into `_build/link/<product>/<component>/`, a header into `include/` of it,
  out of the package; `link = ["foo"]` of the `c` or `lua-c` block adds
  `-I` of that `include/` to the compiles and `-L` of the directory and
  `-l<name>` of each `lib<name>.a`, `.so` or `.dylib` there to the link,
  after `libraries` (one `libraries` names keeps its place), and a change
  of them links the module again. Every product of the component has to
  build the named component before it, which `tt` checks with the
  manifest: `products.<p>.components: component "mod" links the libraries
  of component "foo", and the product builds it after "mod": list "foo"
  before "mod"`; a manifest without `[products]` builds its components in
  the order of their names. The directory is emptied before each build of
  the component, and `tt package clean <component>` removes it. The SDK of
  build backends has the result type `Link`, `Dirs.Link`, `Dirs.LinkOf`,
  `Dirs.OutputPath` and the optional interface `Linker`; `Results()` lists
  `Link` last.
- `bundle = ["foo"]` of a `lua-c` build ships a shared library the module
  links beside it: the build finds the library it links, `libfoo.so` (a
  file of `libraries`, in `library_dirs`, of `link` or of `pkg_config`, or
  where the compiler finds it), follows its links and copies it into the
  directory of the module under its SONAME, `libfoo.so.1`, and the module
  gets `-Wl,-rpath,$ORIGIN` unless `rpath` has it, so it loads the copy
  wherever the package is installed: tt installs it beside the module, into
  `.rocks/lib/tarantool/<namespace>/`, and packs it. A bundled library is
  linked shared under `static = true` too, and `static = true` allows what
  a module finds beside itself by `$ORIGIN` or `@loader_path`; the bundled
  library is checked by the same rules, so a library it needs that is not
  bundled fails the static build, naming it, and is a warning otherwise. A
  name of `bundle` the module does not link, and a library the module does
  not ask for in the end (linked statically, or dropped by `--as-needed`),
  fail the build. On macOS the copy gets the install name
  `@rpath/<name>` and an ad hoc signature before the module is linked
  against it, with `-Wl,-rpath,@loader_path` (not tested on macOS yet).
  `bundle` of a `c` build is refused: Tarantool loads a module of
  `box.schema.func` from a copy in a temporary directory, where the
  libraries beside the module are not.
- A `lua-c` build fails when its module exports no `luaopen_<name>`, the
  function `require` calls, or needs functions of the Lua API by their C++
  names - a C++ source that includes `lua.h` rather than `lua.hpp` - which
  failed only when the module was loaded, with `undefined symbol`.
- A `c` or `lua-c` build loads the module it has just linked into the
  `tarantool` of the build, with `package.loadlib` - `dlopen(RTLD_NOW)` -
  by its entry point for `lua-c` and `"*"` for `c`, and fails with what the
  loader said when it does not load: a library forgotten in `libraries`, a
  function of the headers of a newer Tarantool. A module up to date is not
  loaded again; with no `tarantool`, or one that does not run the script,
  nothing is loaded.
- A `c` or `lua-c` build warns of a module that exports a function or a
  variable of the name of one the `tarantool` of the build exports - those
  of curl, OpenSSL or zstd of Tarantool Enterprise, say - naming up to five
  and how to hide them.
- The warnings of the compiler of a `c` or `lua-c` build are shown: once an
  object, after a line naming the source, as the compiler printed them, and
  again when the object is taken from the cache, as cargo shows the
  warnings of a crate it does not compile again. They were in a debug
  record of `tt -V` only.
- `tt package pack --debuginfo keep|strip`: `strip` packs the modules and
  the programs the builds of the package made without their debug
  information - `strip --strip-debug` (or `objcopy --strip-debug`) on Linux,
  `strip -S` on macOS - in the `.tt` archive and in the rock; the bundled
  runtime, the dependencies and the files of the project are left as they
  are. `keep` is the default.
- `-j N`, `--jobs N` of `tt package build`, `tt package pack` and `tt test`
  runs at most `N` jobs at once in each component build: the compiles of
  `c` and `lua-c`, `cmake --build --parallel N`, which wins over
  `CMAKE_BUILD_PARALLEL_LEVEL`, `cargo -j N`, `go build -p N` and
  `zig build -jN`; every build and hook gets `TT_BUILD_JOBS`, for
  `make -j"$TT_BUILD_JOBS"` of a script. Without it, or with `0`, the
  builds run as before, one job a CPU, and `TT_BUILD_JOBS` is the number of
  CPUs. The jobs are not an input of an incremental build: other ones build
  nothing again. A module passes them as `sdk.BuildOptions.Jobs`, which a
  backend reads as `build.Context.Jobs`, and declares the flag with
  `sdk.AddJobsFlag`.
- `tt package pack` warns about an `app.file` of the `config.yaml` of a
  template that names a file the archive does not carry: `app.file:
  init.lua` runs in the project, and fails in the package installed from
  the archive, which has no `init.lua` of the root of the project unless
  `[package].include` lists it. The warning says to load the code as
  `app.module: <package>`, from `.rocks/`, or to include the file, and the
  page on packages says the same.
- TCM, the Tarantool Cluster Manager, runs as an instance of its
  application: a record with `kind: tcm` in `instances.yaml`, which
  `tt instance start`, `stop`, `restart`, `status`, `logs` and `check` manage
  and `tt service systemd` makes a unit for, as for any instance. Each
  application has its own TCM; `"*"` does not stand for it, but a bare
  `tt instance start` starts it with the other instances of the pair. tt runs
  the TCM the package bundles, as `tt package install` put it, or else the
  `bin/tcm` of the scope, and says to `tt binary install tcm` when there is
  none. At every start it writes the config of TCM into
  `var/run/<app>/<tcm>/tcm.yaml`: the address of `http` of the record, the
  config storage of the application (etcd or a Tarantool config storage)
  under the prefix `/tcm/<app>`, or else the embedded etcd of TCM with its
  data in `var/lib/<app>/<tcm>/etcd`, the cluster of the application in
  `initial-settings.clusters`, and the settings of the file `config` of the
  record names merged on top. On the first start tt generates the password
  of the `admin` user into `var/lib/<app>/<tcm>/admin.secret`, mode 0600,
  and gives it to TCM as `TCM_SECURITY_BOOTSTRAP_PASSWORD`; a password set in
  the environment, in the config, or in the file `password_file` names wins.
  The start waits for TCM to answer on its HTTP address and prints
  `TCM: <URL> (user admin, password in <file>)`; `tt instance status
  --details` tells the same, the storage of TCM, and, for an application
  whose cluster config is a file, that TCM reads one from a config storage
  only. TCM is Tarantool Enterprise only: `kind: tcm` in a project whose
  `[platform].tarantool` is Community Edition fails `tt instance start`,
  `tt instance check` and `tt package pack` with how to switch to `[ee]`. See
  the new page "Run TCM".
- `tt tcm init [--version V] [--http ADDR] [--template NAME]` declares TCM in
  a project: it adds the record of TCM to the `instances.yaml` of the
  template and requires the version in `[platform].tcm` of the manifest,
  `>=V` for `--version V`, or the newest TCM installed without it. A project
  that has TCM is left as it is, and one of Tarantool Community Edition is
  refused.
- `--timestamp` of `tt data cat` and `tt data play` and `--target-time` of
  `tt restore plan` take a date and time as people write it, besides Unix
  seconds and RFC 3339: `2024-11-14 17:02:36.8181`, with a `T` or a space,
  a fraction of any length, and optionally a zone, `+03:00` or `Z`;
  `2024-11-14 17:02`; and a bare date, `2024-11-14`, its midnight. A time
  without a zone is local time, of `TZ` as for `date`, and `tt -V` logs the
  moment in UTC it was read as. `--target-time` takes fractional Unix
  seconds too. A value of none of these forms fails with the list of them.
- `tt package build` writes `_rocks.lua` beside `_version.lua` of the
  package, the rocks it was built with: the closure of the product the lock
  pins, every rock by name with its version and source, and the name,
  version and commit of the package, with no time in it. A running
  application reports them as `require('<name>._rocks')`, to `tt connect`
  too. It is not written into the rock of a path dependency, and `tt
  package pack --format rock` leaves it out of the rock, since a project
  installing the rock resolves its own; the `.tt` archive has it.
  `[package] generate_rocks_lua = false` leaves it out of the build, and a
  component shipping a `_rocks.lua` there fails the build as one shipping
  `_version.lua` does.
- `tt coredump pack` puts the separate debugging information of the
  tarantool into the archive when the host has it: the debug file a
  debuginfo package installs by the build ID of the tarantool,
  `/usr/lib/debug/.build-id/<xx>/<rest>.debug`, goes to
  `usr/lib/debug/.build-id/<xx>/<rest>.debug` of the archive, and the
  `gdb.sh` of tt looks for debug files there first. A tarantool stripped
  of its debugging information has its types back from it, and the gdb
  extensions work on its core. `tt coredump inspect` warns before gdb
  starts when gdb will find no debugging information, neither
  `.debug_info` of the tarantool nor a debug file of its build ID in the
  archive: the `lj-*` commands of LuaJIT and the pretty-printers of
  Tarantool, which look its types up, will not work, and plain backtraces
  will. They failed with no word of why.
- `tt coredump inspect --experimental` loads the universal gdb extensions
  of tarantool-gdb-tools (`github.com/buyemune-sys/tarantool-gdb-tools`,
  BSD 2-Clause), which are experimental and which tt embeds at the commit
  the help of the flag names, instead of those of the Tarantool of the
  core: `luajit_gdb.py` and `tarantool_gdb.py`, one version of the
  extensions of LuaJIT and of Tarantool for the versions their manifest
  names, with the 15 `lj-*` commands of `luajit_dbg.py` and `lj-gctop`;
  `luajit_backtrace_gdb.py`, whose `lj-bt` prints the C and the Lua frames
  in the order of the calls and makes a plain `bt` do so, loaded after
  `luajit_gdb.py`, whose helpers it takes; and `gcore_pages_gdb.py`, whose
  `gcore-pages` is a `gcore` that keeps the stacks of the threads with
  glibc 2.42 and later and gdb before 18.1. They load in the order of the
  manifest of the repository, `extensions.json`, which tt embeds with
  them. GitHub is not asked then, and `-s/--sourcedir` only maps the paths
  of the build to the sources. The manifest says the versions of Tarantool
  and the architectures each extension was checked on, the last patch of
  every minor of a range: inspect warns, once for an extension and loading
  it all the same, of a core of a minor out of its range, by `/version` of
  the archive, or of an architecture it was not checked on, by the ELF
  header of the core, as in `<file> is checked on Tarantool <first minor>
  to <last minor>, the core is of <version>: it may not work`. Without the
  flag inspect loads what it did.
- `tt coredump inspect` probes the gdb of PATH first, before it unpacks
  the archive and looks the extensions up, with one `gdb -batch -nx` that
  shows its version and prints it from Python, and warns of what will not
  work, with a hint line of what to do after each warning: a gdb without
  Python loads no extension, so that neither the `lj-*` commands of
  LuaJIT nor the `tt-*` commands of Tarantool exist, only plain gdb, with
  the extensions of the release and with `--experimental`. With
  `--experimental` a gdb older than 12.1 is warned of too: the CI of
  tarantool-gdb-tools checks the extensions on gdb 12.1, 15.1, 17.1 and
  18.1. A host without gdb in PATH fails at once with an error of tt that
  says so and what to do, `gdb is not found in PATH: install gdb, or put
  the directory of the gdb to use first in PATH`, rather than with the
  exit status of the wrapper, which printed it among the output of gdb. A
  gdb whose probe tells nothing, or does not answer in 10 s, as one
  stopped after its version and before its Python answered, is run
  unchecked.
- `tt coredump pack` and `tt coredump inspect` warn of a core whose
  threads besides the main one have nothing but zeros in the 1 KiB above
  their stack pointers, once, with the count of them: gcore of a gdb older
  than 18.1 writes so the stacks a glibc of 2.42 or later guards with
  `MADV_GUARD_INSTALL` on Linux 6.13 or later, the backtraces of those
  threads are empty, and libthread_db, which reads their descriptors
  there, may fail on the core. The hint line after the warning says what
  writes such stacks, and to take the core the kernel writes, or to write
  it with `gcore-pages` of tarantool-gdb-tools. tt reads the stack
  pointers from the `NT_PRSTATUS` notes of the core, on x86_64 and
  aarch64, and the main thread is the one whose pid is that of
  `NT_PRPSINFO`; how many stacks were read, and a stack the file of the
  core does not hold, are said at the debug level only.
- `tt coredump pack` warns, before the archive is made, when neither the
  tarantool nor a debug file of its build ID under `/usr/lib/debug` has
  debugging information: the archive will have none, and the `lj-*`
  commands and the pretty-printers will not work on the core. The hint
  line after the warning says to install the debug file of the tarantool
  and pack the core again, and that of `tt coredump inspect` of such an
  archive to pack the core where the debug file is installed. Of what may
  be a static build of Tarantool Community, an executable of type
  `ET_EXEC` of a 3.x release at its tag, as `Tarantool
  3.9.0-0-g8b9a0f59a95b`, both hints name the tarantool of the static deb
  of the release instead, which `tt binary install tarantool <version>`
  installs and which has the debugging information, and the build ID of
  the core to compare its own with: pack the core with it, `tt coredump
  pack -e <its path>`, or copy it over the tarantool of the unpacked
  archive, or to the debug file of its build ID there, and run
  `tt coredump inspect` on the directory again. Of an Enterprise build, a
  pre-release, a build past its tag or a PIE, as the builds of users and
  distributions are, they name none: their build IDs are others.
- `tt coredump inspect` warns, before gdb starts, when gdb will not read
  `tarantool_L`, the Lua state of the main thread, of a core where it is
  thread-local: as its symbol in the tarantool of the archive or its
  debug file says, of type `STT_TLS`, or, where no symbol table lists
  it, as the version does, Tarantool 3.7 or later. A gdb before 17.1
  reads the thread-local variables of a core only through libthread_db,
  which fails on a core whose threads have stacks of zeros, as gcore
  writes them on glibc 2.42 or later, and otherwise reads them where the
  libthread_db of the archive loads in the gdb of the host or that of the
  host matches the core, which it does of its own glibc and machine
  alone. gdb loads the libthread_db of the archive into itself, which
  works where the libc of the host is of its machine and defines every
  version the library needs: tt compares its `DT_VERNEED` with the
  version definitions of the libc of the host, not the versions of
  glibc, as the libthread_db of glibc 2.43 needs
  `GLIBC_ABI_DT_X86_64_PLT`, which 2.41 of Debian 13 defines and 2.39 of
  Ubuntu 24.04 does not. `lj-bt` finds no Lua state of the main thread
  then, `L=0x0 (none)`, and shows the Lua frames of the VM entries alone,
  and the `lj-*` commands given no `lua_State` do not find it. The hint
  line after the warning says why, and to use gdb 17.1 or later, or to
  inspect the core on a host of the glibc of the core, and of its machine
  when the host is of another, or, of stacks of zeros, to take the core
  the kernel writes or to write it with `gcore-pages` of
  tarantool-gdb-tools. A development version of gdb 17, as 17.0.50 of a
  snapshot or 17.0.90 of a pre-release, may read them on its own or not,
  and the warning says it may not. The glibc of a libc, of the archive or
  of the host, is that of its banner, `stable release version 2.43.`, or
  of a libc without one the highest of its `GLIBC_x.y` version
  definitions, which glibc 2.37 and 2.40 add none of; what cannot be told
  is said at the debug level.

### Changed

- Breaking: the PID `tt instance status` shows, in the `PID` column and as
  `pid` of `-o json` and `-o yaml`, is the PID of the process the watchdog
  of the instance runs - tarantool, the program of an external process or
  TCM - the one top, gdb, perf, `box.info.pid`, the log lines of tarantool
  and its core files name, where it was the PID of the watchdog. The
  watchdog, which holds `tt.pid`, is the new `watchdog_pid`. The PID is
  empty, `null` in JSON and YAML, while no process runs, as during the
  delay before a restart, and for an instance whose watchdog an older tt
  started, which publishes no state: `--details` says so, and a restart of
  the instance fixes it. The messages of `tt instance start`, `stop`,
  `restart`, `kill`, `kill --dump` and `logrotate` name an instance by the
  same PID, `(PID = 123)`, read from the state of the watchdog before the
  signal - the one the core file of `kill --dump` names - and by the
  watchdog, labelled so, `(watchdog PID = 120)`, while the process is not
  known; a stop that fails names both. So does `tt package` where it
  refuses to touch a version running instances use, `kv-a (pid 123)`, and
  `(watchdog pid 120)` likewise. A script that took the PID out of those
  messages takes the process now, and one that signalled the PID to reach
  the watchdog signals `watchdog_pid`; a signal that ends the process is an
  exit of its own for the watchdog, which starts it again as the restart
  policy of the instance says, so an instance is stopped with
  `tt instance stop`.
- `tt coredump pack` needs neither gdb nor `file`: a host with only lldb,
  or with no debugger, packs a core. The pack script refused a host
  without gdb, which it asked for the shared libraries of the core, for
  libthread_db and for the debug directories. tt reads the core itself,
  and the archive keeps the layout of the one gdb made and the names gdb
  looks its files up by: the version, the core, the tarantool, `gdb.sh`
  and `ext/` at its root, the shared libraries in the order and under the
  names of the link map of the dynamic loader in the memory of the core,
  which gdb's `info shared` lists, `/lib64/ld-linux-x86-64.so.2` rather
  than the real path the kernel records, and libthread_db and the debug
  file of the tarantool under their paths. What it packs may differ from
  what gdb gave. The ELF shared objects of the `NT_FILE` note of the core
  that the link map does not have, those of another namespace of
  dlmopen(3), or all of them when the link map cannot be read, follow by
  their paths, but for files deleted since they were mapped, devices and
  memfds. libthread_db is the one gdb loads by its default search path,
  next to the libc or libpthread of the core that defines
  `pthread_create`, else in the library directories of the system, and
  it is packed from those whenever the core has no thread library to
  find it next to, as a core of a static tarantool has none, whether gdb
  would load it for the core or not. The debug file of the tarantool is
  looked for under `/usr/lib/debug` alone: a debug directory a gdbinit
  sets no longer counts.
- Breaking: the version descriptor `tt package build` generates into the
  package is `_version.lua`, `require('<name>._version')`, where it was
  `version.lua`, `require('<name>.version')`; the rocks of the build are
  `_rocks.lua`, `require('<name>._rocks')`. The underscore marks a file tt
  generates, so a package may have a `version.lua` or a `rocks.lua` module
  of its own, which failed the build as a collision with the generated
  file. Code reading the version of its package reads
  `require('<name>._version').version`. A checkout built by 3.0.0-alpha.2
  or older keeps `.rocks/share/tarantool/<name>/version.lua`, which no rock
  owns and `tt package clean` leaves: remove it by hand.
- `tt binary install tarantool` takes the prebuilt Tarantool Community
  from the static deb packages of rws.tarantool.org,
  `release/series-3/linux-deb/`, rather than from its static RPMs. They are
  the same builds - the executable has the same build-id - but the RPM has
  the debug information of the executable stripped and the deb keeps it:
  the gdb extensions of LuaJIT and Tarantool that `tt coredump inspect`
  loads need its DWARF to debug the core of a Tarantool tt installed. The
  packages are found in the `Packages` index of the repository rather than
  in the HTML listing of a directory, and a package is checked against the
  size and the SHA-256 the index lists, which the listing had none of; a
  mismatch fails the install with `package checksum mismatch: Tarantool
  package <url> has SHA-256 <digest> and <size> bytes, the package index
  lists <digest> and <size> bytes; use --source-build to build from
  source`. The versions, the platforms - Linux amd64 and arm64 with glibc -
  and what is installed from a build are as before; the download of
  Tarantool 3.9.0 for amd64 is 39 MB rather than 16 MB, and its executable
  is 110 MB rather than 52 MB. A version installed before keeps its
  executable until it is installed again with `--reinstall`.
- A `cargo` component is built with `--locked`, from the versions the
  `Cargo.lock` of its workspace pins, as the project is built from the
  versions of its lock: two builds of one commit build the same crates. A
  package without a `Cargo.lock` fails `tt package build` before anything
  is built, with exit code 2, `the cargo package has no Cargo.lock in
  <dir>: the build is made with --locked, from the versions Cargo.lock pins;
  run cargo generate-lockfile there, and keep Cargo.lock with the sources`,
  and one the `Cargo.toml` no longer matches fails as `cargo build --locked`
  does. cargo wrote a `Cargo.lock` of the newest versions into the sources
  at the first build, and resolved again at every build of a checkout
  without one.
- The global `--no-prompt` covers the confirmations of tt itself, as its
  help says, "ask no questions and take the default answer": `tt instance
  stop`, `restart`, `kill` and `clean`, `tt cluster publish` and `tt
  replicaset rebootstrap` ask nothing on a terminal either and fail with
  exit code 1, `--no-prompt asks no questions; pass --yes to confirm without
  a prompt`, as they fail off a terminal; `tt package install` and
  `uninstall` take the answer no and say so. These still asked on a
  terminal under `--no-prompt`, which only the modules and the update of a
  `master` build of `tt binary install` heeded.
- An unknown top-level command is one error, such as `unknown command
  "instnace" for "tt"`, with the commands of a close name (`instance`) and <!-- codespell:ignore instnace -->
  `Run 'tt --help' for usage.`, where tt printed the whole usage after it.
  A command of tt 2 that tt 3 moved or dropped says where it went or what
  replaces it: `tt start` points to `tt instance start`, `tt cat` to
  `tt data cat`, `tt build` and `tt pack` to `tt package`, `tt install` to
  `tt binary install`, `tt init` to `tt new`, `tt env` to
  `.env/activate.sh`.
- `tt run` works in any project, as the instance commands find it: one of
  templates alone, as `tt create single_instance` and `cluster` make, runs
  its own Tarantool, where `tt run` refused it with `not a tt package
  directory`. Outside every project it says `not inside a project`. `tt test`
  still needs `app.manifest.toml`, since it builds the package, and says so.
- Breaking: `tt run` runs Tarantool in the current directory, as
  `tarantool` started there would run, where it moved to the project root
  first, so `tt run ../script.lua` in a subdirectory of the project failed
  with `Can't open script`. A script path, and any other path Tarantool
  is given, is relative to the current directory now. Tarantool finds the
  project's `.rocks/`, its Lua and C modules alike, searching upward from
  there; below the root, tt puts the root at the head of `LUA_PATH` and
  `LUA_CPATH`, so the sources of the root, such as `require('kv.foo')` of
  `kv/foo.lua`, resolve as in the root. `tt test` still runs luatest in the
  project root.
- `tt run` reads its own `-h` and `--help` only among the options before
  the script name, and drops a `--` there, which ends them. From the script
  name on, every argument is the script's: `tt run script.lua -h` and
  `tt run script.lua -- -h` hand `-h` to the script, where they printed the
  help of `tt run` (#1213), and `tt run -- -h` asks Tarantool for its own
  help.
- tt no longer runs every external module with `--description --version`
  each time it starts, `tt __complete` included. A module is a command of
  tt by the name of its directory, and is asked to describe itself only
  for a list that shows it: `tt help`, `tt --help`, `tt modules list` and
  the completion of a command name. The reply is kept in
  `<user cache>/tt/modules/` by the path, the size and the modification
  time of the executable, so a module is asked again once it changes. A
  reply that is not YAML is the description in plain text, its first line
  that is not empty, with an unknown version, where it was refused with
  `can't parse module info`; a YAML reply without a version is no longer
  refused either. A module that fails to describe itself, or whose manifest
  cannot be read, is listed by its name alone, and only `tt help` and
  `tt modules list` warn about it, where every command of tt warned and
  left the module out.
- Breaking: `tt create` refuses a template that makes no project, one that
  writes neither `app.manifest.toml` nor an `instances.yaml` or a
  `config.yaml`, and creates nothing: the directory it made was one no
  other command of tt worked on (`not inside a project`).
- Breaking: `tt package remove NAME` removes the declaration from
  `[dependencies]` only, and the new `tt package remove --dev NAME` from
  `[dev_dependencies]` only, as `cargo remove` and `cargo remove --dev`
  choose the table; it used to remove both, so undoing an `add` that forgot
  `--dev` dropped the dev declaration too. A declaration in the other table
  is kept with a warning, and a name only the other table declares fails
  with the command that removes it there, `"luatest" is not declared in
  [dependencies] but in [dev_dependencies]; tt package remove --dev luatest
  removes it from there`. The output names the table, `removed luatest *
  from [dependencies]`. `RemoveDependency()` of the SDK still removes both.
- A `c` or `lua-c` build compiles with `-O2 -g` when `CFLAGS` (`CXXFLAGS`
  for C++) is unset, where it had `-O2` alone, as the `cmake` backend builds
  `RelWithDebInfo`: a module that crashes Tarantool has a backtrace with
  its lines. Each compile has `-ffile-prefix-map=<project>=.` and
  `-gno-record-gcc-switches` too, when its compiler takes them - probed
  once a compiler, the answer kept in the build directory - so the module
  names no path of the machine it was built on. On macOS the debug map of
  the module still names its objects under `_build/`.
- A `c` or `lua-c` module of Linux is linked with `-Wl,-Bsymbolic-functions`
  (but by `zig cc`, which refuses it): its calls to its own functions call
  them, where a function of the name of one Tarantool exports - Tarantool
  Enterprise exports 1373 symbols, `curl_easy_init` among them - got the one
  of Tarantool called, even from within the module.
- Breaking: `library_dirs` of a `c` or `lua-c` build no longer adds an
  rpath to the module. Each directory got `-Wl,-rpath,<dir>`, as LuaRocks
  has it: an absolute one is a directory of the build machine, baked into a
  module that is installed elsewhere, and a relative one was resolved
  against the working directory of the process, not the module. The new
  `rpath = [...]` (and `platforms.<os>.rpath`) lists the directories the
  loader looks in, each `-Wl,-rpath,<entry>`: `$ORIGIN` (or `${ORIGIN}`) is
  the directory of the module, `@loader_path` on macOS, and an absolute
  entry names a directory of the machine the module is installed on. An
  empty or relative entry, and one with a comma, is refused. A module that
  found its libraries by the rpath of `library_dirs` lists the directory in
  `rpath`. `zig cc` of the host still adds an rpath of each directory of a
  shared library it links, as zig does.
- A `c` or `lua-c` build compiles each source on its own into an object of
  `_build/component/<component>/obj/`, as many at once as the machine has
  CPUs, and links the objects into the module: `cflags` and `CFLAGS` reach
  the C and assembler sources only, and no flag of the compilers reaches the
  link, so a flag both need, `-pthread` or `-fsanitize=address`, goes into
  `ldflags` too. `CC` and `CXX` are split into words as a shell splits them,
  so `CC="ccache cc"` and `CC="zig cc"` work. A source that is not C, C++ or
  assembler, a header or an archive say, is refused in `sources`, and so is
  a source listed twice.

- A build and a hook look the programs they run up in their own `PATH`
  only: `.tarantool/bin` of the project, then the `PATH` of the `env` of the
  block or else tt's. A block with `env = { PATH = "..." }` that has no
  `cmake` there fails, `build tool not found: the cmake backend runs
  "cmake", which is not in PATH`, and a `command` of `make` or `shell` not
  there fails to start, `executable file not found in $PATH`, where both
  took the program of tt's `PATH` before.
- The messages that list build backends list them module by module, in the
  order of the names of the modules, those of a module in its order: those
  of tt, of the module `build`, `make` and `shell` first, then the others
  by name: `components.a.build.ldflags: is a field of backend c, go or
  lua-c, not of "cargo"` (it was `go, c or lua-c`), and `module` of `c,
  cargo, lua-c or zig` (it was `c, lua-c or cargo`).
- `tt wasm` is a standard module, `wasm`
  (`github.com/tarantool/tt/modules/wasm`), written against the SDK alone,
  which `tt version --modules` lists; its flags, help and output are as they
  were. The module checks the `.wasm` files of a package too, so a
  distribution that excludes it has neither `tt wasm` nor the check. The
  check takes the data files a build writes into `share/` as well as the
  files the components lay out: a `.wasm` a build of `make`, `shell` or
  `cmake` puts there with `output = [{ path = "x.wasm", to = "share" }]` that
  is no WebAssembly binary fails the build, as one laid out does.
- `tt coredump` is a standard module, `coredump`
  (`github.com/tarantool/tt/modules/coredump`), written against the SDK
  alone, which `tt version --modules` lists, so a distribution may exclude
  it. `tt coredump pack` takes the Tarantool tt runs, that of the project
  or of `PATH`, among the tarantools it tries for a core given without `-e`.
  Its `--directory` is `--dir` now:
  tt reserves `--directory` for the project directory, `-C`, of every
  command; `-d` is as it was. The other flags, the help and the output of
  `pack`, `unpack` and `inspect` are as they were, but for the lines
  `pack` and `unpack` log, which end with `module=coredump`, as those of
  every module do.
- `tt coredump inspect` loads the gdb extensions of the Tarantool of the
  core, whose structures they read and which change from version to
  version: the extension of LuaJIT is `luajit-gdb.py` in Tarantool 3.3 to
  3.6.3 and in 3.7.0, and `luajit_dbg.py`, with 15 commands, in 3.6.4,
  3.7.1, 3.8.0 and later, and `tarantool-gdb.py` follows the structures of
  its release. With `-s/--sourcedir` they are those of the sources,
  `third_party/luajit/src/luajit_dbg.py` or `luajit-gdb.py` and
  `tools/tarantool-gdb.py`. Otherwise they are looked up on GitHub by the
  version of the core, `/version` of the archive: at its commit for a
  Community build, else at the tag of its release, `x.y.z` for Enterprise,
  whose commits are not those of `tarantool/tarantool`; the one of LuaJIT
  at the commit of the `third_party/luajit` submodule there. What is
  downloaded is cached by its commit in `tt/coredump/` of the cache
  directory of the user (`$XDG_CACHE_HOME`, `~/.cache` on Linux), and the
  next inspect of a core of that commit asks GitHub nothing. Without the
  network, or for a version GitHub has no files of, inspect loads the
  copies tt embeds and warns that they may not match: `luajit_dbg.py` of
  LuaJIT 8af934d9 and `tarantool-gdb.py` of Tarantool 3.9.0, which `pack`
  puts into `ext/` of the archive. tt had one copy of each, of April 2024,
  for every version.
- `tt package build`, `fetch` and `pack` no longer warn of a component
  tarawasm builds on the SDK of another tarantool-wasm release than the
  `wasm` rock the package declares (`component "<name>" is built with the
  tarantool-wasm <version> SDK, the package declares wasm <version>`):
  `tt wasm prepare` refuses such a component and `tt wasm status` lists it,
  as before.
- `tt wasm new` writes `app.manifest.toml` with the mode it had, where it
  wrote it `0644`, and keeps its line endings, where the lines it added
  ended with `\n`.
- `kind` of a component is deprecated, with a warning,
  `components.<name>.kind is deprecated: a component makes what its build
  makes; remove it`, and `manifest_version = "0.2"` is to have none. In
  `0.1` it is what the component says of its build, which tt checks:
  `"executable"` makes programs only and lays out no files, as before,
  `"module"` makes no program. The errors of a kind are new:
  `components.<name>.kind: is "executable", but backend "c" makes no
  programs` (it was `components.<name>.build: backend "c" builds a module,
  not a program (kind "executable" wants ...)`), `is "module", but backend
  "go" makes programs only`, `is "executable", but the build makes
  modules`, `is "module", but the build makes programs` (they were `module:
  names the library of a module component; ...` and `bin: names the binary
  of an executable component; ...` of `cargo`), and, of a build that made
  it anyway, with exit code 2, `building component "<name>": kind =
  "executable", but the build made more than programs: <files>` and `kind
  = "module", but the build made programs: <files>`. A component of `go`
  with no `kind` is no error, where it was `backend "go" builds a program:
  set kind = "executable" on the component`, and `bin` of `cargo` with no
  `kind` builds the binary. An entry of `output` a backend does not make is refused,
  `components.<name>.build.output[<i>].to: backend "<backend>" makes no
  data files`, and so is a table of another `to`, `"etc" is not lib, share
  or bin`, or without `path`, `output[<i>].path: is required`.
- The record of what the components built is `_build/results.json`, by
  component and by type - modules, data files, programs - where
  `_build/executables.json` had the programs of the executable components;
  an older record is not read, and the next build writes the new one. The
  hint of `tt instance` for a program missing from `.rocks/bin/` names the
  component by that record, by what its build names, or by the name of a
  component of `kind = "executable"`, and says `the component "<name>" of
  the project builds it: run tt package build` (it said `the executable
  component`).
- A field of another backend in a build block is refused by its key,
  whatever its value: `make_target = ""` on a `go` block is `is a field of
  backend make, not of "go"`, as `make_target = "all"` is, where an empty
  string passed as if the field were not there.
- A build block whose backend no module of tt provides is a warning when the
  manifest is checked, `components.<name>.build: no module of this tt
  provides backend "<backend>"; its fields are not checked`, where it was an
  error, `backend "<backend>" is not supported in manifest_version "0.1"
  (want make, shell, c, lua-c, go, cargo or cmake)`: a command that builds
  nothing, `tt package add` say, works with the manifest. `tt package build`,
  `pack` and `fetch`, once they are to build such a component, fail before
  anything is built, naming the path dependency or source rock it is of:
  `building component "<name>": no module of this tt provides backend
  "<backend>"`. A hook still names a backend that runs hooks, `make` or
  `shell` of the module `build`, or is refused.
- The fields of a backend in a build block are checked when the manifest is
  checked, with its other build checks, rather than when it is read: a field
  no backend has is reported there, by the same rules of the format version,
  and a value of a wrong type is reported with the path of the field,
  `components.a.build.cflags: must be an array, not a string`, rather than
  with the text of the TOML decoder.
- An incremental component is built once more after the update, whatever
  its last build recorded: the build block it is skipped by is hashed in
  the canonical form of `manifest_hash` now, the fields of its backend with
  the others.
- `tt emmylua check PATH` and `tt emmylua doc PATH` narrow the run to the
  files under `PATH`, a directory or a file of the project, where `PATH`
  became EmmyLua's workspace: its modules were named from it, the relative
  paths of `.emmyrc.json` were taken from it while tt still passed the
  root's, and a file was reported with no name, so `tt emmylua check kv`
  reported requires the whole project resolves, and classes twice. EmmyLua
  now always runs on the root of the project, so the module names, the paths
  of the configuration and of the report are those of the whole project;
  the rest of the project is read as a library, so its modules resolve and
  are neither reported nor documented. Outside every project a `PATH` must
  be in the current directory, the root there.
- `tt package pack` bundles the Tarantool, tt and TCM that `tt binary
  install` put into the project, `.tarantool/versions/`, when the runtime
  cache has none that matches `[platform]`: the active installation, else
  the highest that matches, with the headers of the tarantool, and without
  the warning about bundling the active binary, which is now taken only
  when neither has one. Nothing filled the runtime cache, so every pack fell
  back to the active `tarantool` and `tt` and warned. An `[ee]` requirement
  takes `tarantool-ee` and `tt-ee`; SDK components and builds named by a
  commit are not taken. The lock records the name of the installation.
- `tt package pack --format rock-src` builds nothing: the source rock holds
  the files of the project and no build output, and the pack built the
  package all the same, needing a compiler and the headers of Tarantool for
  a C part and running the hooks. It checks the manifest and the product,
  resolves the lock, or fails on a stale one under `--locked`, derives the
  version and packs. `--format rock,rock-src` builds once, for the binary
  rock, as before.
- `manifest_hash`, which ties `app.manifest.lock` and `tt.manifest.lock` to
  their manifest, is taken over what the manifest says - its tables, keys
  and values as TOML decodes them - and not over the bytes of the file. A
  comment, a blank line, the order of keys and tables, the quoting of a
  string or the form of a table no longer makes the lock out of date, which
  failed `tt package build --locked` with `lock is out of date: manifest
  changed since the lock was written` and made `tt binary build tt` take its
  versions anew. The value names its scheme, `toml1-sha256:<hex>`, and the
  scheme is part of what is compared. A lock an older tt wrote, with
  `sha256:<hex>`, is out of date once: `--locked` says that tt hashes the
  manifest differently now, and `tt package resolve`, or a build without
  `--locked`, writes it anew; a `.tt` archive an older tt packed fails
  `tt package install --locked` until it is packed again. The lock format
  stays `0.1`.
- `tt package build`, `tt package fetch` and `tt package pack` need no
  Tarantool, where they failed with "tarantool executable not found in
  PATH" on a machine with none: a package of Lua builds, fetches its locked
  closure and packs as a rock or a `--without-deps` archive. What needs one
  fails saying so: a `c` or `lua-c` component, before anything is built,
  for want of the headers; a rock of a server with a C part; a `.tt`
  archive with its runtime when the runtime cache has no Tarantool to
  bundle. A `make`, `shell` or `cmake` build gets no `TT_TARANTOOL_*` then.
  A module's `Project().Install()` goes without one as well.
- A `cargo` build builds in `_build/cargo/` of the project, which its cargo
  components share as their `CARGO_TARGET_DIR`, and that of a `path`
  dependency in `_build/path/<name>/cargo/`: it left `target/` in the
  directory of the component, another checkout for a path dependency, whose
  hash then took it in unless its `.gitignore` ignored it. A
  `CARGO_TARGET_DIR` or `CARGO_BUILD_TARGET_DIR` of `env` or of the
  environment is kept.
- `tt package` and its subcommands, `tt run`, `tt test` and `tt wasm` find
  the project from the current directory upward, as the instance commands
  do, where they took the current directory for it: run in `app/` of a
  project, they work on the project, `tt run` and `tt test` in its root, and
  say on stderr which project it is. `-C DIR` names the project itself and
  is not searched from. `tt new` creates the project in the current
  directory, `tt binary build` works in it, and `tt package download` puts
  the rocks there, as before; outside every project the commands fail on
  the manifest missing in the current directory, as before. A module's
  `Project().Dir()` is the current directory as before, and
  `Services.Tarantool` takes the Tarantool of the project found above it.
- `tt emmylua fmt` checks the formatting (`luafmt --check`) unless told to
  `--write` it, where it failed on more than one file for want of a mode.
  `tt emmylua check` takes `--warnings-as-errors`, `-f/--output-format` and
  `--severity`, `tt emmylua doc` `-o/--output` and `-f/--output-format`, and
  `tt emmylua fmt` `--check` and `--write` before `--`, where they were
  unknown flags; the other flags of the programs still go after `--`.
- `tt test` takes any number of sub-paths,
  `tt test test/unit test/integration`, where it failed on a second one
  before the build. Each must exist in the project, and all of them go to
  luatest in the order given, ahead of what follows `--`; with none the run
  is `test/` or `tests/`, as before.
- `tt emmylua` says less, and in order: `prepare` prints how the lock moved
  under its line on the declaration, not above it; the warning on a
  Tarantool without EmmyLua stubs names its version, the path where they
  were looked for only with `-V`; and `tt emmylua ls` started in a terminal
  says on stderr that it waits for an editor, and how to make one run it.
- `tt emmylua check`, `doc`, `fmt`, `ls` and `config` run in a
  subdirectory of a project work on the project, found as the other project
  commands find it: the programs of its `.rocks/bin`, its configuration, the
  project when no path is given. They said EmmyLua was not installed in the
  project. `tt emmylua prepare` there fails naming the root of the project to
  run it in, since it edits the manifest there.
- `tt wasm prepare` declares the `wasm` rock from the rock index of
  tarantool-contrib/rocks-repo
  (`https://raw.githubusercontent.com/tarantool-contrib/rocks-repo/index/`,
  the default of `--rock-server`) instead of downloading the native module
  and packing it into `.tarantool/registry`: the lock pins the rock of every
  platform, so an archive packed `--without-deps` installs anywhere. The new
  `--from <module>` packs a local build into `.tarantool/registry` as the
  rock of this host. A rock server takes any `--version`; `--from` and
  `tt wasm rock` take a release tt knows, and `tt wasm status` no longer
  needs one.
- `tt rocks` leaves out, with a warning, a rock server of `TT_REGISTRIES`,
  `[platform].registries` or `TT_CLI_REPO_ROCKS` that publishes nothing but a
  `tt-rocks-index.json`, which LuaRocks does not read, and fails on one
  named with `--server` or `--only-server`: such a rock is installed with
  `tt package`. A server is probed with a `HEAD` of the index and, when it
  has one, of its manifests; a directory is looked into.
- `tt cat` and `tt play` are `tt data cat` and `tt data play`; the old names
  are removed without aliases. `tt data cat` reads no `.vylog` file of a
  directory unless it is named, prints `Reading <file>` on stderr for the
  files it prints rows of, and `--to` now includes its LSN.
- The Lua `cat` and `play` scripts tt ran in a local Tarantool and the
  `TT_CLI_CAT_*` and `TT_CLI_PLAY_*` variables that passed them their options
  are gone.
- `tt backup-id` is `tt backup id`, next to the other steps of a backup. It
  prints the same identifier; `tt backup-id` is gone.
- `tt binary install tarantool --no-clean` keeps the archive the packages
  of rws.tarantool.org are unpacked into and the files of it, not the
  packages.
  `tt binary install tt` reads `checksums.txt` of a release before it
  downloads the archive, and builds from source a release whose
  `checksums.txt` does not list the archive of the platform, where it
  failed.
- `tt package build` lays the components out in `_build/rock/<product>/`,
  where `TT_OUTPUT_DIR` now points, and installs them into `.rocks/` as a
  rock of the package's name and version, which the manifest of `.rocks/`
  lists. A file of the package a dependency also installs fails the build,
  where it was overwritten. An incremental build is skipped while what it
  wrote is in `_build/rock/`, whether or not `.rocks/` was cleared.
- `tt package pack` grafts the rocks of `.rocks/` into the archive, each
  checked against its `rock_manifest`, under a manifest of the archive's own;
  a file of `.rocks/` no rock owns is left out, with a warning, and a command
  is packed as its script rather than as a wrapper. `--without-deps` packs a
  component of `namespace = ""`, which it refused.
- `tt package install` grafts the rocks of an archive into the project's
  `.rocks/` and its manifest, where it extracted them over both, and writes
  the command wrappers of an installed version of the user or system scope
  for its tree and the bundled tarantool. The files of a package an older tt
  packed are installed as its rock.
- `tt package download` indexes its directory without a Lua VM, byte for
  byte as before; `tt wasm prepare` and `tt wasm rock` write `manifest-5.1`
  to `manifest-5.4` next to `manifest`, and pack the rock as go-luarocks packs
  one, its files without modes.
- `tt test` installs the rocks it needs and the project lacks, luatest among
  them, with the installer of `tt package build` instead of LuaRocks, so the
  two install a rock the same way and fail with the same errors.
- `tt wasm` keeps a download in its cache directory under the SHA-256 of
  it, so an asset of two releases or tools is kept once. What an older tt
  cached is downloaded again; its `<version>/` and `tools/` directories in
  `~/.cache/tt/wasm` can be removed.
- The version of a package is that of a git tag without a `v` too, in full
  SemVer - `1.1.2`, as tarantool/memcached tags its releases - and not only
  of a `v*` tag, and a rockspec `tt package pack --format rock` writes names
  the tag as git has it. A tag that is no version, `v1.x` or `2026-11-12`,
  is passed over for the version tag before it, where a `v` one left the
  version at `0.0.0-dev`. Of the version tags on one commit the highest
  version counts, and of `v1.2.0` and `1.2.0` the tag is `v1.2.0`, where git
  chose by how the tags were made.
- A package in a subdirectory of its git repository, one of a monorepo or a
  path dependency inside the repository of its consumer, is versioned by its
  directory alone: the version is that of the last commit that changed the
  directory, and only a change under it marks it `dirty`. A commit or a
  change elsewhere in the repository - the consumer committing its lock -
  no longer moves the version, nor makes the lock of a project depending on
  it by path out of date. A tag counts on that commit or before it, and the
  tagless `0.0.0-dev.<N>` counts the commits of its history. A package at
  the root of its repository is versioned as before.
- `app.manifest.lock` no longer records `checksum = 'md5:…'`, the md5 a
  rockspec gives for its source, and resolving no longer warns
  `registry gave no md5 for …; reproducibility is not guaranteed`. Nothing
  ever checked the md5, a rock with a git source has none, as most rocks of
  rocks.tarantool.org and every rock `tt package pack --format rock` writes,
  and with one the lock pinned nothing an install checks either: the files
  of a rock are pinned by the sha256 a rock index lists, under `artifacts`.
  A lock an older tt wrote reads as before, its `checksum` keys ignored and
  dropped when the lock is written again.
- A field of another backend is a validation error on the build of every
  backend and on a hook: one of `make`, `shell`, `c` or `lua-c` on the build
  of another of the four was let through, doing nothing - `module` or
  `sources` on a `make` build, `make_target` on a `shell` build or hook.
  `output` on a `c` or `lua-c` build, which writes its module itself, is
  one too. So is `CC`, `CFLAGS` or `LDFLAGS` in `env` of a `c` or `lua-c`
  build: tt takes them from the environment it runs in and the compiler
  reads none of them, so the error names `cflags` and `ldflags`, where the
  flags of the project go. `CPPFLAGS`, `LIBS` and `LDLIBS` there, which
  nothing reads, are errors naming `defines`, `include_dirs`, `libraries`
  and `library_dirs`.
- `platforms.<os>` of a `c` or `lua-c` build is for `linux` or `darwin`, the
  OSes tt builds for: another key, `macos` say, was never added to the
  build, and is a validation error naming those two.
- `tt emmylua fmt` with no path, in a git work tree, formats the Lua files
  git sees - tracked, and untracked but not ignored by `.gitignore`,
  `.git/info/exclude` or `core.excludesFile` - where luafmt walked the whole
  project, so `--write` rewrote local drafts git ignores. luafmt is given the
  list, in runs for a big project, and runs in the root of the project:
  `.luafmtignore`, `--exclude`, hidden files and `--include-hidden` work as
  before. Submodules, `_build/`, `.rocks/` and `.tarantool/` are left out
  even when tracked. The level follows the configuration of each file: the
  files whose `.luafmt.toml` sets `[syntax] level` run without
  `--level lua-jit`, where one configuration decided for the whole project.
  With no Lua file git sees, nothing is formatted and the command succeeds.
  Out of git, in a directory git ignores, with no git installed, or with a
  path given, `fmt` works as before. `check`, `doc` and `ls` still read the
  files git ignores: EmmyLua takes a list of files only as workspaces of
  their own, which changes how modules resolve.
- `tt instance start` and `tt instance restart` wait for the instances they
  start in the background, all of them at once, until each is up or has
  failed. A Tarantool instance is up once its console socket tells that its
  box runs and its config is applied (`BOX running`, `CONFIG ready` in
  `tt instance status`), an instance that runs its script once its box
  runs, and an external process once it has run for a second. They used to
  print `Starting an instance [...]` and exit with 0 while the instance had
  already failed, saying why in its `tt.log` alone. An instance that exits
  before it is up now fails the command, also when its `restart` policy has
  its watchdog start it again, and so does one not up within `--timeout`
  (60 seconds by default), which is left to its watchdog: tt says what
  happened, quotes the last lines of the `tt.log` of the instance and exits
  with 1, or with 3 when some of the instances are up. `--no-wait` keeps the
  old behaviour. An application file that never returns keeps the config of
  its instance from being applied, so such an instance is never up; its
  endless work belongs in a fiber of its own.
- `tt package pack` refuses an `include` or `license_files` entry in
  `.tarantool/`, the scope root of the project: it holds the binaries, the
  data, the logs and the secrets of the instances on this host, such as the
  password tt generates for TCM, and none of it goes into a package. It
  refuses as well a `password_file` of TCM inside a template, which would go
  into the package with the template.

### Removed

- `tt tcm start`, `tt tcm stop`, `tt tcm status` and `tt tcm log`: TCM is an
  instance of its application now, a `kind: tcm` record that
  `tt tcm init` adds. `tt instance start <app>:tcm` replaces `tt tcm start`
  and `tt tcm start --watchdog`, always under a watchdog; `tt instance stop
  <app>:tcm` replaces `tt tcm stop`; `tt instance status <app>:tcm
  [--details]` replaces `tt tcm status`; `tt instance logs <app>:tcm
  [--follow]` replaces `tt tcm log`. The TCM of the package or of the scope
  replaces `--path`, and the `config` field of the record a `tcm.yaml` of the
  working directory.

### Fixed

- `tt instance start` failed in a project directory with spaces or
  non-ASCII characters, even with a TCP listener in the config. tt uses
  a relative URI for the default iproto socket when its absolute path
  cannot be used in a URI. If the relative path is invalid too, tt names
  the socket path and the offending character before starting the instance.
- The `namespace` of a component was not checked: `"myapp.native"` was
  built into a directory `myapp.native/` that `require` cannot name, the
  `/` of `"/abs"` was dropped, and `"../evil"` laid the Lua files of the
  component out into the metadata of the rock,
  `.rocks/share/tarantool/rocks/<package>/<version>/evil/`, or failed the
  build with an error of its backend. A namespace is `""` or
  segments of letters, digits, `_` and `-` joined by `/` now, and another
  fails the manifest check before anything is built, at
  `components.<name>.namespace`; a dot tells to nest with `/`. The
  manifest of a path dependency is checked the same.
- `lua-c` checked a module of a nested namespace, `namespace =
  "myapp/native"`, for the entry point `luaopen_myapp/native_<module>`,
  which no module can define, and failed its build. It looks for
  `luaopen_myapp_native_<module>`, the function
  `require('myapp.native.<module>')` calls, now.
- A `cargo` component at the root of a workspace with no package of its
  own, and no `package`, failed in cargo, `is a virtual manifest, but this
  command requires running against an actual package`; a `package` that
  names no member failed with `did not match any packages`. Both fail
  before anything is built now, at `components.<name>.build.package`,
  naming the members of the workspace. A field a build backend finds wrong
  before the build is an error of the manifest, exit code 1, at its full
  path.
- `tt package pack --format rock-src` packed a source rock that nothing
  could build, with a warning that tt builds it, of a component out of the
  project, by its `path` or its `cwd`, and of a `cargo` crate whose
  workspace has its root above the project: the rock held neither the
  sources nor the `Cargo.toml` and `Cargo.lock` of the workspace. The pack
  fails now, naming the components; `--format rock` and the `.tt` archive
  pack them as before. A tt that builds such a source rock, packed before,
  says that the rock does not hold the directory of the component, rather
  than `cannot reach rock server`.
- `tt rocks` took a Mac on Apple Silicon for an x86_64 one: `tt rocks
  install` refused a rock built there with `Incompatible architecture
  macosx-aarch64`, took the `macosx-x86_64` rocks of a server and packed
  arm64 modules as `macosx-x86_64`. Its LuaRocks took the platform from the
  first architecture of `/bin/sh`, a universal binary that lists x86_64
  first; it names the host from the Go runtime of tt now, as the rest of tt
  does (#1501).
- `tt connect` and `tt aeon connect` failed with `cannot get the current
  user: user: unknown userid 1001` when run as a user the user database
  does not know, as in a container started with an arbitrary uid: they
  looked the home directory, where the history of the console is kept, up
  there. They take it from `HOME` now, and from the user database only when
  `HOME` is not set.
- `tt binary install tarantool --use-docker` failed with `failed to get
  current user` for a user the user database does not know. The build
  container runs as the uid and gid of the process now, which need no entry
  there.
- `tt binary install tt master --yes` with a master of tt installed failed
  with `failed to find commit master: exit status 128`, since the default
  branch of tarantool/tt is `v3`: the clone tt looks the newest commit up in
  had only the default branch of the remote. It is a bare clone now, which
  has every branch of the remote, so that any branch resolves by its name,
  as the tags, commits and pull requests do. With `--local-repo`, a branch
  the repository has only from one remote, `origin/master` of a clone, is
  looked up there, as `git checkout` of the build takes it.
- `tt connect` to an `app:inst`, and every command that asks an instance
  over its console socket, reads the answer in a time linear in its size:
  a statement whose result is a megabyte, such as the `select` of a big
  space, took more than three minutes to print, and takes 0.1 s. The Lua
  code tt runs there runs as it is written as well: it was sent on one
  line, so that a line comment of it commented out the rest, and failed
  with `'end' expected near '<eof>'` where it ran over iproto; tt stripped
  the comments of its own scripts for this.
- `tt package install` of a with-deps archive lays the tarantool it bundles
  out as `tt binary install` does: with `share/tarantool`, where `tt
  emmylua` finds the EmmyLua stubs of Tarantool 3.9 and later beside the
  executable, and with the license files of every component at its top,
  not the executable and the headers alone. `tt package pack` bundles the
  `AUTHORS` found beside the license of a tarantool too, and signs the
  license files and `share/tarantool` of a runtime with the rest of it. A
  signed install of an archive that carries them unsigned, as one an older
  tt packed does, leaves them out with a warning, and installs nothing
  unsigned.
- The watchdog of an instance, `tt daemon` and `tt tcm` started while their
  pid file was probed again and again, as by `tt instance status` run in a
  loop, could fail to come up on a loaded machine with "the pid file belongs
  to a running process", and the removal of a stale pid file could fail the
  same way. A probe holds the lock of the file, shared, for a few
  microseconds, and a lock found busy at every retry for 200 ms was taken
  for an owner's, however it was held. A lock held shared is now told from
  the exclusive lock of an owner and waited out: only probes that keep the
  file locked for 5 s more get it refused, with "the pid file is kept
  locked by readers".
- `tt coredump pack` no longer runs the tarantool of a core for its
  version, which it ran as root: as the pipe of `kernel.core_pattern`,
  where the tarantool is the executable of the process that crashed, and
  of `tt coredump pack` of root on the core of another user, with the
  executable the core names. Any user can make such a file: pack takes
  for a tarantool an ELF file that defines the symbol `tarantool_version`.
  pack reads the version from the file instead: the code of
  `tarantool_version()`, of x86-64 and AArch64, says where the string it
  returns is, and of another code the version is the only string of the
  read-only data of the form of `git describe`, `3.9.0-0-g8b9a0f59a95b`.
  The edition is the string `tarantool_package()` returns, else Tarantool
  Enterprise of a file with that string. The version of the archive is
  the first line of `tarantool --version`, as gdb.sh and `tt coredump
  inspect` read it, the line alone; a version that cannot be read is
  packed as "Tarantool of an unknown version", with a warning of what
  inspect cannot do then.
- The archive of `tt coredump pack` is its user's alone, 0600, and so is
  the core the pack script stores as the pipe of `kernel.core_pattern`:
  they hold the memory of a process, and were created under the umask,
  0644 for any user to read, where the pipe of root writes them into a
  directory every user may read. `tt coredump unpack` and `inspect`
  extract the files of an archive with the permissions of their owner
  alone, the directories 0700: the entries carry the modes of the files
  packed, a core 0644 of gcore among them, and a file there already gets
  the mode of the entry too.
- `tt coredump pack` no longer reads and compresses the holes of a core
  dump. A core is mostly holes, the pages of the mappings the process
  never touched: that of a bare `tarantool` is 1.1 GB long and takes 11 MB
  on disk, and `tar` read all of it and gzipped the zeros, 16 s of the
  pack here. The pack script runs GNU `tar` with `--sparse`, 0.6 s for
  that core, and `--format=posix`, which keeps the entry of the core a
  regular one: `tt coredump unpack` and `inspect` read the archive, older
  versions of tt too, and the core they unpack is the same file.
- `tt coredump pack core`, a core given by a relative path, makes an
  archive `tt coredump inspect` takes. The pack script renamed the members
  with `tar --transform` of the raw paths of the core, the tarantool, the
  version and the rest, and the expression of `core` matched inside every
  path with "core" in it: in `/var/lib/systemd/coredump`, the directory of
  the archive, the version went missing, and inspect refused the archive
  for it. The script stages the members as symbolic links under their
  names in the archive and packs them from there, so no path renames
  another, and resolves the paths it is given against its working
  directory, as tt resolves them before it runs it, so that it does the
  same as the `kernel.core_pattern` pipe it can be.
- `tt coredump pack --time` gives the time of the dump to the pack script,
  which names the archive by it: the flag was taken and ignored.
- `tt coredump inspect` loads the gdb extensions: `lj-stack` and the other
  commands of LuaJIT, `info tt-fibers` and the pretty-printers of
  Tarantool. `pack` puts them into `ext/` of the archive, but `gdb.sh` only
  made the directory of the archive safe to auto-load from, gdb found no
  script to auto-load there, and the commands were undefined; with an
  archive, unpacked into a temporary directory, they could not be sourced
  by hand either. inspect runs the `gdb.sh` of tt, never the one of the
  archive, which an older tt packed, with `-d` naming the unpacked archive
  and `-x` each extension, which it sources once the core is loaded, after
  `python import gdb.printing`: `tarantool-gdb.py` uses `gdb.printing`
  without importing it and failed to load with `module 'gdb' has no
  attribute 'printing'` on its own. The `gdb.sh` of an archive run by hand
  sources the extensions of its `ext/`.
- `tt coredump inspect` of a core of a tarantool without debugging
  information starts gdb: `gdb.sh` failed with exit code 1 when gdb found
  no line of `main` to map to the sources, before gdb ran, and now runs it
  without the mapping, for the backtraces such a core has.
- Ctrl-C at the prompt of gdb in `tt coredump inspect` interrupts the
  command of gdb and nothing else. The terminal sends SIGINT to tt as well,
  which died of it and left gdb running on a terminal the shell had taken
  back; tt now waits for gdb.
- `tt coredump pack -e TARANTOOL CORE` refuses a core that `TARANTOOL`
  did not dump by its build ID: the GNU build ID of the executable in the
  memory of the core, its first page, which Linux and gcore dump, against
  that of `TARANTOOL`, or, with no build ID on a side, the entry point and
  the program headers. "core dump file is produced by the different
  Tarantool executable" names both build IDs. The pack script refused a
  core when gdb found no shared library of it through the executable given:
  a tarantool whose dynamic section was where that of the executable of the
  core was passed, whatever build it was, and the error said only `pack
  script execution failed: exit status 1`. tt checks the core and the
  executable before it runs the script, and says what is wrong: `not a core
  dump`, `not an ELF file` or `not a Tarantool binary`, with the path,
  where the script said nothing without a terminal.
  A core of a tarantool the dynamic loader ran, `ld.so TARANTOOL`, is
  checked against the tarantool the loader mapped, not the loader the
  kernel ran.
  Without `-e`, pack packs a core with the executable the core names, the
  file mapped where its program headers are, when it is still there and
  dumped the core: the tarantool of `bin/` of a project or of `tt binary
  install` that an instance ran while `PATH` has another one, or none.
  pack took the Tarantool tt runs, that of the project or of `PATH`, alone,
  and refused such a core, or found no tarantool. Otherwise it takes the
  first that dumped the core of the tarantool of `PATH`, the one tt runs,
  and those `tt binary install` put into the project, user and system
  scopes, the active one and every version of each, and says which and
  why: "packing with /usr/bin/tarantool, the tarantool of PATH: it has the
  build ID of the core, ...", after "not packing with ..., the executable
  the core names: missing". With none, the error lists each tarantool it
  tried and why it is not the one, and says to give the tarantool that
  dumped the core with `-e`, with the path the core records of it. The
  tarantool of `-e`, or `/proc/PID/exe` of a `kernel.core_pattern` pipe, is
  the only one tried, as before.
- `tt coredump pack` of a core with a shared library deleted since it was
  loaded packs the core without the library and says so: "The shared
  library ... of the core is not packed: ...". Tarantool deletes its copy
  of the module of a C function of `box.func` once it has loaded it, and
  an upgrade of a package replaces a library under a running process. The
  pack script staged a link to the path, tar failed on it with "Cannot
  stat", and pack failed with exit status 2 and left a partial archive and
  its temporary directory next to it. A library whose mapping the core
  marks deleted is left out even when another file is at its path now.
  Where the library in the core and the file at its path both have a
  build ID, the build ID tells instead: a file of the one the process
  loaded is packed even when the mapping is marked deleted, as after a
  package is reinstalled, and a file of another one is left out with "the
  file at its path is not the one the process loaded", as after a link to
  the library is re-pointed to a new version, which was packed in its
  place.
- `tt coredump pack -p PID` works as the `kernel.core_pattern` pipe its
  help describes, `kernel.core_pattern = |/usr/bin/tt coredump pack -d
  /var/core -p %p -t %t`. tt fed the pack script to bash on its standard
  input, and the script, which takes its standard input for the core of
  the process while `/proc/PID` has it, read the rest of its own text for
  the core: the core was never read, `<comm>-core.<PID>.<TIME>` held a
  piece of the script, no archive was made, and pack said "Core was
  successfully packed.". A COREDUMP given with `-p` was lost the same
  way, and pack required one, which a pipe does not give. With `--pid`
  COREDUMP may be omitted now, or be `-`, and tt reads the core from its
  standard input: while `/proc/PID` has the process, the core is stored
  as `<dir>/<comm>-core.<PID>.<TIME>`, its zeros left holes, as Linux
  leaves them in a core it writes to a file, with the time of `--time`
  or now, and packed with `/proc/PID/exe`, unless `-e` names a tarantool,
  into the archive named by the PID. The core of a process whose comm is
  not `tarantool` is stored and not packed, and pack exits with 0, as the
  script does. A COREDUMP file is packed as it is, and the PID names the
  archive; the script runs from a file and reads no standard input.
- The pack script of `tt coredump`, run on its own as the
  `kernel.core_pattern` pipe, stores the core of a process whose comm is
  not `tarantool` on a host without tarantool in PATH: it looked
  tarantool up before it read the process, failed with exit status 1,
  and lost the core.
- `tt coredump pack` that fails leaves nothing in the directory of the
  archive. The pack script left its temporary directory, `tmp.*`, there
  when a step failed after it had made it, as when `tarantool --version`
  failed, and the partial archive too when tar failed, as on a file it
  could not read, or the pack was interrupted. It removes both on a
  failure now, with the exit status kept, and an archive of the same
  name packed before stays when the pack fails before tar starts.
- `tt coredump pack` says where it put the archive, "Core was
  successfully packed: DIR/tarantool-core-PID-TIME-HOST.tar.gz", whatever
  its standard output is. The pack script tells the path, and lists the
  archive, to a terminal alone, and a pack run from a script, over ssh
  without a terminal or in CI never learnt the name of its archive; the
  script writes the path into the file of its new `-r` for tt. A core given
  without `-p` names the archive by the PID of its process, `pr_pid` of its
  NT_PRPSINFO note, which Linux and gcore write, as `-p` names it, where
  the archive was `tarantool-core-N-...`. A core without the note, or of a
  32-bit process, is still N, and `-p` and `-t` name the archive as before.
- `tt coredump inspect` loads the libthread_db of the archive, which pack
  takes next to the thread library of the core, before that of the host:
  `gdb.sh` sets `libthread-db-search-path` to `$pdir:$sdir`. gdb looks in
  the directories of the host first by default, `$sdir:$pdir`, and took
  the libthread_db of the host whenever it matched the core, as on the
  host that packed it, and the one of the archive was never tried.
- `tt coredump inspect` of an archive renamed from the name pack gave
  it, as `core.tar.gz`, opens the artefacts of the directory the archive
  holds, which keeps the name pack gave it, or of its root for an
  archive of the artefacts alone. inspect took the directory of the name
  of the archive without its extensions, where the wrapper found no
  `version` file and failed with `inspect script execution failed: exit
  status 1`, and the checks before gdb read nothing. The hint of the
  tarantool of the static deb names that directory too.
- A TLS connection of `tt connect`, `tt replicaset`, `tt status`,
  `tt backup` and `tt cluster topology` no longer waits 3 s before it is
  made: a `tt connect` over TLS took 3.1 s where a plain one takes 0.1 s. tt read
  the greeting of the server first, to tell the text console from the
  binary protocol, and a TLS server sends none before the handshake, so the
  read waited out its timeout every time. A TLS connection is dialed at
  once now. A server that is not a TLS one, a plain Tarantool, fails the
  handshake with its greeting; tt then reads the greeting over a plain
  connection, for twice as long as the failure took and 250 ms more, and
  says, as before, `unencrypted connection established, but encryption
  required`. Any other failure is reported as it is, and a refusal of the
  credentials or a timeout without that second connection.
- `tt binary install` of Tarantool built from source on an OS whose
  packages tt does not know fails at once off a terminal, in CI or in
  `docker run` without `-t`, and under `--no-prompt`: `cannot check the
  build dependencies on an unknown OS: no answer to the confirmation: the
  standard input is not a terminal; pass --yes to confirm without a prompt,
  or --force to skip the check`. It read the answer from the standard
  input, and failed with `cannot read the answer: EOF`. `--force` skips the
  question with the check, as before. Over an installed `master`, the
  question of an update that cannot be asked keeps the installed one, as
  `--no-prompt` did, and tt says so; it failed with the same EOF.
- The dependency check of a build of Tarantool from source on Debian,
  Ubuntu and the Red Hat family looks for autoconf, automake and libtool,
  which configure the libunwind Tarantool bundles, for patch, which the
  static build applies to ICU and readline, and on Debian for perl, the
  package with the modules the Configure of OpenSSL uses: the check passed
  without them, and the build failed. With `--dynamic` it looks for the
  development packages of OpenSSL, readline, ncurses, ICU and zlib, which
  the build links, and not for perl and patch, which only the static build
  runs. Run as root, tt names the command that installs the packages
  without `sudo`.
- `tt binary install tarantool` and `tt binary install tt` of a prebuilt
  release work on a host without git, as the debian:12 and rockylinux:9
  images are. A version, a mask such as `3.9` or `3`, or none for the latest
  is found among the releases the prebuilt binaries are of - the packages of
  rws.tarantool.org, the releases of tt on GitHub, which tt lists with the
  GitHub API - and a mask is the newest release it matches, as before. The
  Git tags are asked for what they do not have: a development tag such as
  `3.10.0-entrypoint`, a release with no prebuilt binary for the host yet, a
  listing that fails; and for a commit, a pull request and a build from
  source. Without git such a lookup fails with `'git' is required for 'tt
  binary install' to find tarantool 3.10.0-entrypoint`, the reason the
  prebuilt binaries do not do, and a version they have to ask for instead.
  The version was looked up in the Git tags first in every case, and the
  install stopped with `'git' is required for 'tt binary search' to work`
  before it got to the prebuilt binary; with git there, a prebuilt install
  no longer reaches GitHub over git, and a mask no longer picks a newer tag
  that has no prebuilt binary yet.
- `tt binary search tarantool` and `tt binary search tt` work on a host
  without git: they list the releases `tt binary install` installs there,
  those with a prebuilt binary for the host - of rws.tarantool.org, of tt
  on GitHub - marked installed and active as before, after a warning that
  only those are listed, `git is not found, so only the releases of
  tarantool with a prebuilt build in rws for linux/amd64 are listed;
  install git to list every tag`. A host with no prebuilt binary, macOS
  for Tarantool, and a source that fails are errors that say why and to
  install git. They failed with `'git' is required for 'tt binary search'
  to work`. With git, they list the Git tags and `master`, as before; a
  `--local-repo` search without git names the repository whose tags it
  could not read.
- `tt binary install` and `tt binary search` of tarantool and tt on a host
  without CA certificates, a bare debian:12 say, fail with `'tt binary
  install' cannot list the prebuilt tarantool in rws: the TLS certificate
  of rws.tarantool.org cannot be verified: x509: certificate signed by
  unknown authority; install the CA certificates of the system
  (ca-certificates), or set SSL_CERT_FILE or SSL_CERT_DIR to a CA bundle`,
  with git there or not. A certificate the source of prebuilt binaries
  cannot verify is no longer left to the Git tags, which git reaches with
  the same CA certificates: the error began with `'git' is required` and
  advised to install git, which fixed it on Debian only because apt
  installs ca-certificates with git.
- A `c` or `lua-c` module of macOS links with `zig cc` and `zig c++`
  (`CC="zig cc"`): the linker of zig crashed on `-bundle -undefined
  dynamic_lookup`, and the build failed with `linking: signal: segmentation
  fault`. zig links the module as a dylib, which Tarantool loads as it loads
  a bundle, `-shared -undefined dynamic_lookup -all_load`, with
  `-Wl,-install_name,@rpath/<module>.dylib` for an install name that is not
  a path of the build machine. Other compilers link a bundle, as before.
- Ctrl-C on `tt instance logs --follow` ends it quietly with exit code 0, as
  it ends `tail -f` and `tt instance start --foreground`. It printed
  `context canceled` as an error and exited with 1.
- `tt instance status` shows CONFIG `--` for an instance that runs its
  script, as for an external process: such an instance configures itself
  with `box.cfg` and does not use the cluster config, and the
  `uninitialized` it showed read like a problem.
- `tt instance start --foreground` with several instances prefixes the
  lines of each with `<app>:<instance>: `, as `tt instance logs` does, so
  that the lines of an instance read and grep the same in both. It wrote
  the instance and a space, with no colon.
- `tt instance stop`, `kill` and `logrotate` of an instance that is not
  running all say `The instance <app>:<instance> is not running.` and exit
  with 0. `stop` said nothing, and `logrotate` failed with `the instance is
  not running, it must be started`, exit code 1. The stop of `tt instance
  restart` says nothing of an instance it is about to start.
- `tt instance clean` tells of the running instances it leaves alone first,
  as errors that name them as every other message does: `instance
  demo:instance001 is running: stop it first`. The files it lists and the
  question it asks are about the other instances, and with none left it
  lists and asks nothing. It printed `Total files to remove: 0` and then
  ``instance `instance001` must be stopped`` as an info line. `tt instance
  stop` says `The instance … has been terminated.`, no more `The Instance`.
- `tt instance start` checks that the `tt.log` of every instance can be
  written before it starts the watchdogs, as it makes their directories, and
  fails with exit code 2 naming the instance and the file when it cannot,
  also with `--no-wait` and `--foreground`. A watchdog in the background
  that could not open its log ended with nowhere to say why, and a start
  with `--no-wait` exited with 0. The errors of the layout name the
  instance, and `--foreground` exits with the code of such an error, 2,
  rather than 1.
- A `config.yaml` that is no YAML is told by its file, line and column, as
  an editor tells it: `unable to load config: …/config.yaml:6:15: did not
  find expected ',' or '}'`. The message named an internal key of the
  config loader, `config file: failed to parse data with format: key
  "file": failed to unmarshall: yaml: line 5: …`, and the line was often
  the one before the problem.
- A rock server that cannot be reached or read is one line: what was being
  done, the server, where it is configured and why, `resolving "checks":
  cannot reach rock server http://no-such-host.invalid/ (from
  TT_REGISTRIES): no such host; the manifest was left unchanged`. The error
  went through seven levels of wrapping and named Go types of go-luarocks,
  `remote.HTTPRemoteIndex`, and a missing directory said `stat` twice. This
  holds for `tt package add`, `remove`, `update`, `resolve`, `build`,
  `fetch`, `search` and `download`; `-V` logs the error in full. The exit
  codes stay: 2 for the network, 1 for a directory that is not there.
- `tt rocks install NAME` with no version and no `--dev` installs the
  newest release of NAME, as `tt package add` resolves it and as LuaRocks
  does with the scm versions of luarocks.org on a server of their own: it
  took `scm-1`, a checkout of a branch, when the server listed one. A rock
  with no release installs as before. A rock of Lua alone installs with no
  headers of Tarantool: LuaRocks checks for a `lua.h` before it builds any
  rock, and is now given one, of headers that are none, whose `#error`
  stops the build of a rock of C at its first `#include`, saying where tt
  looked for the headers.
- The warning that the headers of Tarantool are of another version than the
  `tarantool` is shown once, by a command that compiles against them: a
  build of a component whose backend makes native modules, a rock an install
  compiled, and `tt rocks install`, `build` and `make`. It was shown by every
  command that looked for a Tarantool, `tt package resolve`, `tt package
  build --locked` before it failed on a stale lock, `tt package pack
  --format rock-src`, `tt emmylua prepare` and builds of packages of Lua
  alone among them.
- `tt package build`, `fetch`, `pack`, `clean`, `add`, `remove`, `update`,
  `resolve` and `deps` outside every project say `not inside a project: no
  app.manifest.toml found from <dir> up; tt new creates one`, and in a
  project that has no manifest, of instance templates alone, `no
  app.manifest.toml in the project <dir>`. They failed with `reading
  app.manifest.toml: open ...: no such file or directory`, after a warning
  about the headers of Tarantool they had looked for first.
- `tt modules list` with no external modules says so on stderr,
  `no external modules: TT_CLI_MODULES_PATH is not set` or the directories
  it lists, and exits 0; it printed nothing. stdout stays empty.
- `tt package search` reports each version of a server once and in order:
  the rock searched for first, then the others by name, the versions of
  each newest first and `scm-1` after the releases. It listed a row for
  every file of a version - the rockspec, the source rock, a rock of each
  platform - in the order the servers listed them.
- `tt test test/nosuch_test.lua` says `no such test file or directory:
  test/nosuch_test.lua in <project>`, where it said `no test directory` of
  a path that was a file.
- A `pre_build`, `post_build` or `clean` hook that fails names itself once:
  the error read `pre_build hook: pre_build hook: failed to run ...`.
- JSON that tt prints writes `<`, `>` and `&` as they are: `tt package
  deps -o json` gave a constraint as `">=3.0.0"`, the escape Go makes
  for JSON embedded in HTML. This holds for every `-o json` and JSON Lines
  output, `tt package search` and `tt data cat` among them, and for
  `tt instance status`, `tt backup`, `tt restore plan`, `tt cluster
  topology` and the logs of `tt tcm`.
- `tt package add NAME` of a name the table declares already keeps the
  constraint of the declaration and says so, `checks is already declared in
  [dependencies] as >=3.0.0`, as `cargo add` keeps the version requirement
  of a dependency it is given again. It used to rewrite the constraint to
  `*`, so running the command twice, to make sure a dependency is there,
  threw the constraint away. Nothing is written unless the lock is missing
  or stale, which is then resolved, every version it holds kept; only
  `tt package add NAME CONSTRAINT` changes a declaration.
- An unknown subcommand of a command group fails with exit code 1, such as
  `tt package buidl`, `tt binary instal` or `tt instance strat`: tt says <!-- codespell:ignore buidl,instal,strat -->
  `unknown command "buidl" for "tt package"`, suggests the subcommands of a <!-- codespell:ignore buidl -->
  close name (`build`) and where the usage is. Such a command printed the
  help of the group and exited 0, so a mistyped command passed a script
  unnoticed. Every group behaves so, the groups of compiled-in modules
  included, and the group alone still prints its help.
- The example of `tt --help` that enables completion is `. <(tt completion
  bash)`: it was `tt completion`, which fails without the name of a shell.
- Bash completion in a shell that has not loaded the bash-completion
  package, such as a minimal container or `bash --norc`, says on the first
  Tab that it needs the package and how to load it, and completes nothing,
  where every Tab printed `_get_comp_words_by_ref: command not found`, the
  `.env/activate.sh` of a project included. `tt completion --help` and the
  installation page say that bash completion needs the package.
- The documentation names `tt data play` where it still said `tt play`, and
  the command list of the README has `tt emmylua` and `tt wasm`. A test
  checks the documentation against the command reference generated from the
  help of tt: the nav of the site lists exactly its pages, every link to a
  command page and its anchor resolve, and a copy of the reference left in
  `doc/reference/commands/` by an earlier `mage docs:reference` is not stale.
- Help texts: the commands of `tt instance` are described as tt 3 has them,
  rather than by the one-liners of tt 2 ("Kill instance(s)", "Status of
  instance(s)"), and `tt instance kill --help` tells what it sends, what
  `--dump` does and when to use `tt instance stop` instead. The URL help of
  `tt cluster` reads "specifies the etcd or tarantool config storage
  connection settings" and "specifies the etcd username"; `tt cluster
  replicaset` is "Manage replicasets in the cluster configuration storage";
  `tt package uninstall` says that it removes an application in the user and
  system scopes. `tt --help` no longer has a line of a single space after
  HELP TOPICS.
- `tt package install` into the user or system scope warns when the
  installed application has no tarantool to start on, as for an archive
  packed `--without-deps` into a scope where no tarantool satisfies
  `[platform].tarantool`: `myapp 1.0.0 cannot start yet: tarantool is not
  installed in the user scope: …`, naming the constraint and the
  `tt binary install tarantool <version> --scope user` that satisfies it.
  The install succeeded silently, and the first `tt instance start` failed.
- `tt replicaset vshard bootstrap` of a cluster whose vshard is bootstrapped
  already, as the router of the `vshard_cluster` template bootstraps it
  itself, warns `vshard is already bootstrapped` and succeeds, where it
  failed with `Cluster is already bootstrapped` behind a quoted Lua chunk of
  tt. The follow-up message of the template says that the router
  bootstraps vshard. An error of the Lua code tt runs on an instance over
  its console no longer starts with the position in that code,
  `[string "local function func(...) ..."]:1:`, which names no place a
  reader can look up.
- `tt replicaset status`, `tt replicaset bootstrap` and `tt replicaset vshard
  bootstrap` take no target inside a project, as `tt instance status` does:
  they act on the project of the current directory. They required the name
  of the application and printed the usage without it.
- `tt replicaset expel` with the centralized config removes the instance the
  way the Tarantool documentation removes one from a replicaset. The instance
  is to be stopped first, on its host, with `tt instance stop`: expel may run
  on any machine, so it does not stop the instance, and does not connect to
  it. It asks the other instances of the replicaset instead, and refuses
  while any of them is still connected to the instance by an upstream or a
  downstream in `box.info.replication`, with a hint to stop it or to pass
  `--force`. It then deletes the entry of the instance from the config,
  reloads the config of the other instances of the replicaset, and deletes
  the instance from `_cluster` on the writable one, waiting up to
  `--timeout` for one. It used to keep the instance in the config with
  `iproto.listen: {}`, which the schema of tt refuses and from which
  Tarantool 3.9 builds no `replication.peers` for the other members, so the
  leader of the replicaset of the `cluster` template was left in
  `check_errors`, while the expelled instance kept running. The leader of a
  replicaset with manual failover is refused with a hint to promote another
  instance first. `tt cluster replicaset expel` expels the same way from a
  config in etcd or a Tarantool config storage, asking the instances of the
  project it runs in, and takes `--timeout` as well. With none of them
  reached it refuses, as there is nothing to delete the instance from
  `_cluster` on; `--force` then removes the instance from the config alone.
- `tt instance status` shows an instance that runs while the topology no
  longer has it, such as one `tt replicaset expel --force` left running in
  a project whose `instances.yaml` has `"*"`, with a note that it is not in
  the config, and `not_in_config: true` in JSON and YAML. `tt instance stop`,
  `kill`, `logs` and `logrotate` reach it by name and through `<APP>:*`, as
  its watchdog runs it, while `tt instance start` and `restart` do not start
  it again and say that it still runs. Such an instance is found by the lock
  its watchdog holds on its `tt.pid`: a pid file a crashed watchdog left
  behind no longer brings an instance into `"*"`.
- `tt replicaset status` and the other `tt replicaset` commands see every
  member of a replicaset after one of them was expelled. An expelled member
  leaves a hole in the replica ids of the others, and the members whose ids
  come after it were left out of the topology: the status showed a running
  replica as gone, and a command that targets it could not find it.
- `tt data play <APP>:<INSTANCE>` reaches an instance at the address its
  effective config gives a client, as every built-in template needs:
  `iproto.advertise.client`, or else the first TCP address of
  `iproto.listen`, unix sockets listed or not, with `0.0.0.0` and `[::]`
  dialed at the loopback address, or else the binary port.
  `tt connect --binary`, `tt backup start` and `tt backup finalize` reach it
  the same way. They needed the unix socket of the binary port, which an
  instance that listens on TCP does not open, and failed with `the binary
  port of ... does not exist`. The entry of `iproto.listen` at the address
  gives the transport: with `transport: ssl` the connection is a TLS one with
  the `ssl_*` files of the entry, as Tarantool connects to a peer, and the
  `--ssl*` flags take precedence over them. A value of
  `iproto.advertise.client` that Tarantool refuses - with a login, URI
  parameters, an address of every interface or port 0 - is an error. The
  credentials are those of `--username` and `--password` only, which
  `tt backup start` and `tt backup finalize` now take as well:
  `TT_CLI_USERNAME` and `TT_CLI_PASSWORD` are for a URI, and without
  credentials the connection is guest's. A play refused to guest says to
  give `--username` and `--password`.
- The `app.manifest.toml` of `tt create vshard_cluster` needs `tt =
  '>=3.0.0'`, as the manifest of `tt new` does, where it said `>=2.11.0`:
  tt 2 does not read the manifest at all. It is the only built-in template
  that writes a project manifest.
- `tt create -s` prints the follow-up message of the template, the "What's
  next?" that tells to enter the project and run `tt instance start`, as
  `tt create` without `-s` does. The non-interactive mode, which every
  example of the docs uses, left it out.
- `tt create cluster` and `tt create vshard_cluster` refuse a count that is
  not a number, such as `--var num_replicas=3abc`, before rendering the
  template, as they refuse `1`, and say what is expected:
  `invalid format of num_replicas variable: "3abc" is not an integer >= 2`.
  The regular expression of the counts matched a part of the value, so
  `3abc` or `x10` passed and the template failed with an error of the Go
  template engine. A variable of `MANIFEST.yaml` declares `type: integer`
  with optional `min` and `max` bounds, which the built-in templates now use
  for their counts, and the reason of a refused value, a regular expression
  it does not match included, is told both with `-s` and when asked.
- A line pasted into the interactive console of `tt connect` runs as a typed
  one does. A terminal sends a paste in one piece, and the Enter that came in
  the same piece as the text was taken for a line break inside the command:
  nothing ran, and the next line was glued to the pasted one. Every line of a
  multi-line paste now runs in turn, a statement that is not complete going on
  in the next line, as in the console of Tarantool; backslash commands pasted
  among the lines work too. The console also turns on the bracketed paste mode
  of the terminal, so a tab in a paste is inserted rather than completed.
- `\help` in the console of `tt connect` no longer ends its introduction with
  the broken sentence "because tt connect is using": it says that tt connect
  runs the backslash commands itself and adds some of its own.
- Tab in the console of `tt connect` completes backslash commands and their
  arguments: `\se` offers `\set language`, `\set output` and the other
  `\set` commands with their descriptions, and `\set output ` offers `lua`,
  `table`, `ttable` and `yaml`. It used to offer the Lua globals of the
  instance that start with the letters after the backslash, along with those
  letters themselves; the bare word the instance gives back as the common
  start of its completions is no longer offered for Lua either.
- `tt connect` to an instance that is not running says so in one line and
  exits 1, the code of a request the caller has to fix:
  `instance demo:instance001 is not running (no control socket at …); start
  it with tt instance start demo:instance001`. It used to print a chain of
  five errors that ended in the dial of the socket, and exit 2, the code of a
  failure of the system. The same holds for `-f` and for `--binary`, and for
  a socket left behind by an instance that died. An instance that tt runs but
  whose socket does not answer, and a URI, still get the error of the dial.
- The help texts of `tt connect` agree on the output formats: `--help`,
  `-x` and `\help` in the console all list yaml (the default), lua, table and
  ttable, from the formats the console has. `tt connect --help` used to offer
  `lua[,line|block] or yaml`, and `\help` listed them in another order. The
  help of `--sslciphers` ends its sentence: the cipher suites "the connection
  can use".
- A `tt package add` or `tt package remove` whose resolution fails leaves
  `app.manifest.toml` and `app.manifest.lock` byte for byte as they were,
  whatever the failure: a rock no server has, a constraint no version
  satisfies, a rock server that does not answer, an interrupt. The error ends
  with `the manifest was left unchanged`. The edited manifest used to be
  written before the resolution, so that only a constraint the resolver could
  not parse was refused in time: a failed add left its declaration behind, and
  every following command, `tt package build` included, failed on it until the
  manifest was fixed by hand. The manifest is now written only once the lock
  is resolved, and a write of the lock that fails puts the manifest back. The
  same holds for `AddDependency()` and `RemoveDependency()` of the SDK.
- `tt package uninstall` of a guest package an older tt installed into a
  project removes the programs of its executable components from
  `.rocks/bin/`. That tt laid out the files of a guest by hand and recorded
  none of its programs, and uninstall removed its modules alone. The
  programs are now told by the manifest of the guest, recorded under
  `.rocks/manifests/`: a file of `.rocks/bin/` that no rock owns and that a
  component of the guest makes goes with it, and nothing else of
  `.rocks/bin/` does; a reinstall over such a guest removes them the same
  way. Uninstall also repairs the manifest of the tree first, as a build and
  an install do, so a dependency an older tt extracted over the tree is
  removed by its `rock_manifest`, its programs in `.rocks/bin/` among its
  files. A guest that tt installs today is a rock of the tree, and its
  programs were already removed with it.
- `tt package build` and `tt package fetch` remove from `.rocks/` the rocks
  the lock no longer holds: a dependency `tt package remove` dropped, or a
  rock that another one no longer pulls in once `tt package update` moved it
  to a new version. They stayed in the tree, files and all, and `require`
  still loaded them.
  Each is removed by the files its `rock_manifest` lists and dropped from the
  manifest of the tree, as `tt package uninstall` removes a dependency, and
  the command prints `removed unused dependency <rock> <version>`; a version
  of a rock the lock moved away from is reported as `removed <rock>
  <version>, the lock pins <version>`. The rocks the lock pinned at the last
  build or fetch are recorded in `.rocks/manifests/.materialized`, so only
  what the lock held is ever removed: a guest package installed with
  `tt package install` and the rocks its lock pins stay, as do the package's
  own rock, the dev dependencies and a rock the lock never held, such as the
  `luatest` `tt test` installs for a project that declares none. A tree
  built by an earlier tt has no record yet, so its first build with this one
  removes nothing the lock dropped before.
- `tt binary install tt` without a version installs the latest release of
  tt 3, not tt 2.15.2. The latest release on GitHub is the newest stable
  one of any major version, and every tt 3 release so far is a
  pre-release. The latest is now the newest release of the major version
  of the tt that installs it: the newest stable one, or the newest
  pre-release while that major version has no stable release, as the
  install script chooses it. When the page of the latest release names
  another major version, tt lists the releases with the GitHub API, with
  `GITHUB_TOKEN` when it is set; without a source of tt, or when the
  releases cannot be listed, the newest tag of tt 3 is taken by the same
  rule. tt 2 is installed only by its version, `tt binary install tt
  2.15.0`. A tt release is installed as `versions/tt/tt_3.0.0/`, as
  `tt binary list` shows it and the documentation names it, no longer as
  `tt_v3.0.0`; a release installed before as `tt_v<version>` is used as it
  is rather than installed again.
- The help of `tt binary install tt` said prebuilt tt is installed on macOS
  amd64, while the releases of tt 3 on GitHub publish macOS archives for
  arm64 only; it now names Linux amd64 and arm64 and macOS arm64, and macOS
  amd64 for tt 2. On a platform the release publishes no archive for, macOS
  amd64 for tt 3 say, `tt binary install tt` fails naming the platforms the
  release has and `--source-build`, instead of looking for an archive there
  is none of.
- `tt binary install tarantool 2.11.5`, or `1.10.15`, `2.11`, `2.11ee` or
  an SDK of Tarantool 2, answered `the hash must contain at least 7
  characters` or `hash has a wrong format`: the versions older than 3.0 were
  left out of the search, and the version was then taken for a commit. It
  now fails at once, with `--source-build`, `--dynamic`, `--use-docker` and
  `--local-repo` too, saying that tt 3 installs Tarantool 3.0 and later
  only and that tt 2 installs the version asked for.
- The dependency check of a build of Tarantool from source recognizes
  CentOS, RHEL, Rocky Linux, AlmaLinux, Fedora and Oracle Linux, and the
  distributions derived from them or from Debian and Ubuntu. It compared the
  name of the distribution with `CentOs`, which no `os-release` spells so,
  and every CentOS was an unknown OS that asked whether to proceed without
  checking. The distribution is now told by the `ID` and `ID_LIKE` of
  `os-release`, compared case-insensitively; the packages are checked with
  `rpm -q` and the command that installs the missing ones is `dnf`, or
  `yum` where there is no `dnf`.
- A Tarantool `tt binary install` installs keeps its `share/tarantool/`,
  the EmmyLua stubs of its built-in modules (Tarantool 3.9 and later) among
  them, and its `LICENSE` and `AUTHORS`, whichever way it is installed:
  from the packages of rws.tarantool.org, from an Enterprise archive or an
  SDK of the customer zone or `--local-dir`, or built from source. Only the
  executable and the headers were kept, so `tt emmylua` checked a project
  without the types of the Tarantool API. The installation directory has
  them as `share/tarantool/` and, at its root, the license files, and
  `tt emmylua` finds the stubs beside the executable there. A tt release
  keeps the `LICENSE` of its archive too. A version installed before has
  none of them until it is installed again with `--reinstall`.
- `tt cluster show <APP>` and `<APP>:<INSTANCE>` print the arrays of a
  cluster config in etcd or a Tarantool config storage as arrays:
  `listen: {"0": {uri: ...}}` is `listen: [{uri: ...}]` again, and
  `--validate` no longer fails it with `Value is object but should be
  array`. An array of the config file is taken whole over one of the
  storage, as Tarantool takes it, rather than merged with it item by item,
  and so is an array of an earlier key of a storage prefix over one of a
  later key. `tt cluster topology` and the instance commands read the
  config the same way.
- `tt cluster show` takes a path to a cluster config file again, as
  `<FILE>` or `<FILE>:<INSTANCE>`, and shows it as the config of an
  application: with the `TT_*` environment and the config storage the file
  points to, and checked with `--validate`. A target is a file when it has a
  slash or ends in `.yaml` or `.yml`: `tt cluster show ./config.yaml`,
  `tt cluster show config.yaml:instance-001`.
- An empty map from the environment, `TT_LABELS='{}'` or
  `TT_LABELS_DEFAULT='{}'`, leaves the map of the config file as it is, as
  Tarantool merges it: `tt cluster show` printed `labels: null` for
  `labels: {a: x}` of the file. An empty map of an instance, `labels: {}`,
  no longer drops the labels it inherits either.
- The config of an instance that `tt cluster show <APP>:<INSTANCE>`, the
  instance commands and `tt cluster topology` read merges its sources as
  Tarantool does: each source gives a config of the instance, its global,
  group, replicaset and instance scopes merged, and these merge by the
  priority `TT_*` > the config file > the config storage > `TT_*_DEFAULT`.
  A key the config storage or `TT_*_DEFAULT` gave at the global scope won
  over the same key of the config file at the instance scope, and a key the
  storage gave at the instance scope over a global `TT_*` variable: with
  `TT_SNAPSHOT_COUNT_DEFAULT=3`, an instance with `snapshot.count: 9` in the
  file had 3. A global key of the file now also wins over an instance key of
  the storage, as in Tarantool.
- A `null` in the config is no value, as in Tarantool: `failover: null` of
  an instance in the config file leaves the failover of the global scope,
  of the config storage or of `TT_*_DEFAULT` to the instance, where
  `tt cluster show` printed `failover: null`.

- `tt create ./tpl` with `instances.yaml` and `config.yaml` at the root of
  the template, or in a directory of it, creates a project: the pair goes
  into `.templates/default/` and the rest stays at the root, as the
  built-in templates lay a project out. It made `myapp/instances.yaml` and
  `myapp/config.yaml`, which tt did not take for a project.
- A mirror `tt package download` writes builds with no network for a rock
  its server offers only as a rockspec, as most rocks of
  rocks.tarantool.org are, `checks` among them. The rockspec alone was
  downloaded, and a build against the mirror fetched its `source.url`, a
  git repository, and failed offline with `fetch.git: clone ...: connection
  refused`. Download now packs such a rockspec into the source rock
  `luarocks pack <rockspec>` makes, `<name>-<version>.src.rock` beside the
  rockspec, with the sources fetched at download time - a git repository at
  the tag or branch the rockspec pins - and the manifests and
  `tt-rocks-index.json` list both; it fails if the sources cannot be
  fetched. The same sources pack into the same bytes, so a lock resolved
  against the mirror keeps matching a mirror made again. A version the
  server offers as a source rock or a rock of the platform is downloaded as
  before, and the locked closure, the dev one included, and `NAME@VERSION`
  are mirrored alike. A lock resolved where the version was a bare rockspec
  pins `artifacts = {rockspec = 'sha256:…'}` and no source rock; an install
  takes the source rock then when the rockspec it bundles has the pinned
  sha256, and checks the rest of it, the sources, against the sha256 the
  mirror's index lists, as the sources the rockspec named were checked
  against nothing. A rock whose build itself downloads something still needs
  the network.
- `tt package build`, `install` and `pack` and `tt rocks` find the headers
  of a Tarantool beside its executable: an Enterprise SDK (`tarantool` and
  `include/tarantool/` side by side), a static or relocated build in
  `<prefix>/bin`, and a `tarantool` of the user or system scope of
  `tt binary install` found on `PATH`, whose headers are those of its own
  version, else the active ones of the scope. They were taken from the
  `CMAKE_INSTALL_PREFIX` of `tarantool --version`, where the build was to
  be installed, `/usr` for the SDK and the static build, so that a `c` or
  `lua-c` component compiled with `-I/usr/include/tarantool` and failed on
  `lua.h: No such file or directory`. That prefix, and `/usr` after it, are
  now taken only when they have `include/tarantool/module.h` of the version
  of the `tarantool`, major.minor.patch - `/usr` may hold the headers of
  another Tarantool, installed from the packages of the system -
  `TT_CLI_TARANTOOL_PREFIX` and the `.tarantool` of the project still come
  first, and all of these commands resolve the prefix by the same rule.
  With no headers found, a `c` or `lua-c` component fails before anything
  is built, naming the directories tt looked into, why the headers of
  another version it found were not taken, and `TT_CLI_TARANTOOL_PREFIX`,
  and so does a `tt rocks` build of a rock; headers of another version than
  the `tarantool` found beside it or named are a warning.
- A `zig` component built with zig 0.17 no longer puts the packages zig
  fetches for its `build.zig.zon` into the package: zig 0.17 fetches them
  into `zig-pkg/` beside `build.zig.zon`, and the files of zig-tarantool,
  its `examples/kv/init.lua` say, were laid out into
  `.rocks/share/tarantool/<package>/zig-pkg/` and the archive. The build
  gives zig 0.17 and later `--pkg-dir _build/component/<component>/zig-pkg`,
  unless `ZIG_LOCAL_PKG_DIR` is set, by the user or the `env` of the
  block, and the layout
  leaves out a `zig-pkg/` of the component, which `zig fetch --save` run
  there makes. zig 0.16, which refuses `--pkg-dir`, is given none.
- A module renamed in the `build` block of a component, `module = "hello"`
  made `module = "greet"`, no longer stays in `.rocks/` and the archive
  until `tt package build --rebuild`: what an earlier build wrote counted
  as made while it was there, as an up-to-date `make` target writes
  nothing. A component whose block changed since its last build is built
  as `--rebuild` builds it: what that build made leaves the stage first,
  its `TT_BUILD_DIR` is emptied and the backend is told `Fresh`. The record
  of the stage, `_build/rock/<product>.json`, keeps the digest of the block
  of each component. `--rebuild --component <name>` drops what the earlier
  builds of that component made as well.
- `tt -V package build` no longer says `library=go-luarocks` of what tt
  itself logs: `component is up to date component=<name>` of an incremental
  build skipped, and `removed <rock> <version>, a rock dir the tree manifest
  does not list`.
  The logger of a build backend is tt's too, with `backend=<name>`.
- `tt binary install tarantool` builds a Tarantool commit of 2024 or older
  from source with CMake 4, and `tt rocks`, `tt package` and `tt test` build
  the rocks that ask for an old CMake, `crud` and `stat` say: CMake 4 refused
  a `cmake_minimum_required` older than 3.5 with `Compatibility with CMake <
  3.5 has been removed from CMake`. tt sets `CMAKE_POLICY_VERSION_MINIMUM=3.5`
  for these builds, unless the variable is set, which CMake 3 ignores. The
  components of a project, the user's code, are not given it.
- `tt package pack --format rock` packs a package whose build puts only
  files that run anywhere among its modules - a `.wasm` or Lua in
  `TT_OUTPUT_DIR`, `lib/` of the rock - as an `.all` rock, as its archive
  packed `--without-deps` is one of `any` platform. Any file in `lib/` made
  the rock the one of the host, `.linux-x86_64.rock` say. A rock is of the
  host when it holds a native file, ELF or Mach-O, or a file of `lib/` named
  as a native module is, a `.so` or a `.dylib`.
- The output directory of a build, `TT_OUTPUT_DIR`, exists before the build
  runs, whatever its backend: a `make` or `shell` build of a module
  component that copied its file straight into it, `cp x.so
  "$TT_OUTPUT_DIR/"`, failed with `No such file or directory`, since only
  the other backends created it.
- `tt binary build tt` builds a distribution without tt's own commands,
  `builtin = false` or `exclude = ["builtin"]`: the check of the built binary
  ran `version`, a command of `builtin`, and failed with `the built binary
  does not start: ... unknown command version`. Such a binary is checked with
  `--help`, which mounts every command as `version` does.
- `tt instance logrotate` no longer kills an instance that has only just
  been started or restarted. The watchdog passed SIGHUP on to tarantool at
  once, and a tarantool that had not set up its handler yet died of it,
  `signal: hangup` in `tt.log`, and was not started again without
  `restart: always`. On Linux and macOS the watchdog now sends the signal,
  SIGHUP or the `logrotate_signal` of an external process, only to a process
  that catches, ignores or blocks it, and logs that it did not otherwise; a
  tarantool sets up its handler before it opens its log, so it misses no
  rotation.
- `tt create` from an application template archive, `tt coredump unpack`,
  `tt coredump inspect` of an archive and `tt binary install` of a bundle -
  Tarantool Enterprise, TCM, tt Enterprise - refuse an archive entry outside
  the directory they extract to: a name that is absolute or goes up with
  `..`, and a symbolic link whose target is absolute or leads out of the
  directory. Such an entry was written where it pointed, and a file of the
  archive could be written through such a link. A file the archive holds and
  the directory already has is now overwritten whole: the template and
  coredump extraction left the end of a longer file in place.
- `tt package build` and `tt package fetch` install a registry dependency
  whose servers have no rock of the platform but a LuaRocks source rock, one
  of no `app.manifest.toml`, as before tt built tt packages from their source
  rocks: LuaRocks builds it by its rockspec. The build failed with `the
  source rock holds no app.manifest.toml: tt builds the source rocks of tt
  packages only`.
- `tt rocks pack <rock>` and `--pack-binary-rock` on a system with no `zip`
  in `PATH` failed with LuaRocks' `Failed packing <rock>` and no reason:
  LuaRocks packs the rock with `zip`, and drops the error that says it is
  missing. tt now adds that LuaRocks packs a rock with `zip`, which is not
  found in `PATH`.
- The headings of the help of tt - `USAGE`, `COMMANDS`, `FLAGS` and the
  others - are bold only when the help goes to a terminal: piped, written to
  a file or read by a script, it carried the ANSI escape sequences of the
  bold. `NO_COLOR` set to a value and `TERM=dumb` turn the bold off on a
  terminal too, as they turn off the colours of the log.
- `tt emmylua check` and `doc` read the project's `.emmyrc.lua`, after
  `.luarc.json` and `.emmyrc.json`, as `tt emmylua ls` does: they named the
  two JSON files alone with `--config`, and a program given configurations
  reads no other, so the settings of an `.emmyrc.lua` reached the editor and
  not the check.
- `tt emmylua rock` with no `--version` packs the newest release tt knows
  with builds to download, `0.25.1`, and with `--from` the build of
  `0.30.0pre1`. It took `0.30.0pre1` for both, a commit of EmmyLua with no
  builds on GitHub, and failed with `unsupported platform` unless given
  `--from`; that error now also names `--version 0.25.1` and
  `tt package download emmylua@0.30.0pre1 --registry <index> --dir DIR`,
  which takes the rock the rock index of tarantool-contrib/rocks-repo serves.
  The way to work offline that the error of an unreachable rock server and
  the help of `--rock-server` give is that `tt package download`, where they
  named `tt emmylua rock`, which cannot pack the release tt runs by default.
- `tt emmylua check`, `doc`, `fmt` and `ls` in a project whose lock pins the
  `emmylua` rock and whose `.rocks/` lacks it, a fresh clone say, say to run
  `tt package fetch`, which installs the rocks the lock pins, where they
  said to run `tt emmylua prepare`; a project that does not declare the rock
  is still told to prepare it.
- `tt emmylua fmt -- --init` writes `luafmt.toml` into the root of the
  project, where it failed with `<root> already exists`: tt gave luafmt the
  root to format after the arguments, and `--init [PATH]` took it for the
  file to write. A flag after `--` that formats no files, `--init`,
  `--explain-config`, `--stdin`, `--dump-default-config` and the others, now
  gets no path and no `--exclude`. The configuration `luafmt --init` writes
  sets `[syntax] level = "Lua55"`, which fails on the literals of LuaJIT and
  stops tt from passing `--level lua-jit`; tt rewrites it to `"LuaJIT"` and
  says so, unless `--level` follows `--`.
- `tt emmylua check`, `doc` and `ls` of a built project no longer report
  every class of the project as `duplicate-type`. `tt package build` installs
  the project's own package into `.rocks/share/tarantool`, which tt gives
  EmmyLua as the library of the modules of the rocks, so the package was read
  twice, from its sources and from there; a project needed an `ignoreDir` of
  its own for it. The configuration tt writes now leaves it out of the
  library in `workspace.ignoreDir`: the modules the rock of the package, and
  of every product released as a rock of another name, installs, a
  directory such as `.rocks/share/tarantool/kv` whole when no other rock has
  a module in it.
- The help of a command under `tt package` and `tt binary` prints its usage
  line once, not twice.
- Every entry of the rocks `tt package pack --format rock` and `rock-src`
  pack is dated 1980-01-01 00:00 in its MS-DOS date and time, and carries
  no extended timestamp. The binary rock had a DOS date of 0, which says
  month 0 and `unzip -l` shows as `1980-00-00 00:00`; the source rock had
  the right DOS date and an extended timestamp of that time in UTC, which
  `unzip -l` shows in its local time zone, `1980-01-01 07:30` in Singapore.
  Both rocks stay reproducible; the bytes, and so the sha256, of a rock
  differ from those an older tt packed of the same files.
- The rockspec `tt package pack --format rock` and `rock-src` write for a
  version of a commit no tag names, `1.1.1.dev.1.g59173d4-1` say, names that
  commit: `source.tag` is its full sha. The source named the repository
  alone, so its default branch, whatever commit it was at. LuaRocks has no
  field for a commit and fetches with `git clone --branch`, which takes
  none, so it fails to fetch such a source rather than fetch another
  commit; tt reads the source of no rock, and the source rock is unpacked
  as before. A `dirty` version names the repository with no commit, and a
  comment in the rockspec says that no commit holds its source.
- `tt rocks install` of the source rock of a tt package, `--format
  rock-src`, said the rock was installed and installed only its rockspec
  and `doc/`: LuaRocks builds nothing of a rockspec of build type `none`, so
  a platform with no binary rock got a rock with no module, which satisfied
  the dependencies on it. A `tt rocks` command that installs such a rock now
  removes it again and fails, saying that the rock is not installed,
  whatever LuaRocks printed before, and to install the binary rock of the
  platform or to depend on the rock with `tt package build`, which builds
  the source rock with its manifest. A tree the command made, left with no
  rock, is removed with its manifest and lock file.
- `tt package resolve` and `tt package update` that move no version but
  rewrite the lock say what they rewrote - the manifest hash refreshed, a
  `path` dependency re-pinned for files that changed, the digests of the
  files of a rock pinned where the lock had none, pinned anew, or dropped
  for a server that lists none, the `checksum` keys of a lock of an older
  tt dropped, a rock that joined or left a product, a field of the lock -
  instead of `the lock is up to date`, which they print only when the lock
  is left byte for byte as it was. A first lock that pins only `path`
  dependencies without a version is reported as written.
- A committed `app.manifest.lock` regenerated, and the change not staged, no
  longer marks the version of a package `dirty` when it is the only change:
  the first line of `git status` lost its leading blank and was misread.
- `tt data cat` and `tt data play`: `--to` includes the row at its LSN, as
  the help says, and neither bound cuts a transaction in half; a bound is no
  longer one LSN compared across all replicas; `--show-system` hides the RAFT
  and `RAFT_PROMOTE` rows of a snapshot too; the row numbers of a snapshot are
  not taken for LSNs; a directory with a snapshot and older write-ahead logs
  is not replayed twice.
- `tt data play` reports the error of the server for the row it refused,
  with its LSN and replica - a wrong password is a failed authentication,
  not "no space #512" (#705) - and no longer takes a warning on stderr for a
  failure.
- `tt data cat` decodes the bodies of RAFT and synchronous replication rows
  (#406) and reads `.vylog`, `.run` and `.index` files (#1316).
- `--timestamp` keeps the leading zeros of the fraction of an RFC 3339 time:
  `2024-11-14T14:02:36.0270Z` was read as 270 milliseconds past the second,
  not 27.
- `tt instance stop` no longer leaves the `tarantool.pid` of an instance
  behind when Tarantool exits without removing it: the watchdog removes it
  once Tarantool has exited, if it still names the process. Tarantool 3.3
  stopped during its first `box.cfg` exits with a fatal error and left it.
- `tt binary install tt` takes the prebuilt tt 3 on macOS arm64, where tt 3
  is released, and no longer looks for a tt 3 on macOS amd64, where it is
  not; it built tt 3 from source on a Mac. tt 2 on macOS is still the amd64
  archive.
- `tt binary install` of Tarantool Enterprise, the SDK, TCM and tt-ee writes
  the archive to disk as it arrives instead of holding all of it in memory,
  and fails when no data comes for a minute instead of waiting forever; a
  search fails when tarantool.io does not answer for a minute. The session
  of the customer zone is sent to tarantool.io over HTTPS only: a redirect
  to another host, the storage of an archive, went with it.
- `tt package uninstall`, and an install that reconciles a shared dependency
  to another version, drop the rocks they remove from the manifest of
  `.rocks/` as they remove their files: the manifest kept their entries, and
  the next install took the rocks for present.
- `tt package build`, `fetch` and `install` rebuild, once and with a warning,
  the manifest of a `.rocks/` an older tt left out of step with its rocks.
- `tt package build` and `fetch` remove from `.rocks/` the versions of a rock
  other than the one the lock pins: after a lock moved a rock to an older
  version, `require` loaded the newer one.
- Ctrl-C during `tt package build`, `fetch`, `pack` and `install` and
  `tt test` stops the build tools of the rocks, the compilers a `make` started
  included, which ran on after tt.
- A `[hooks.pre_build]` or `[hooks.post_build]` that names no `backend` runs
  with `shell`, as the manifest was checked with; the build failed with
  `hook backend is not runnable (only shell and make): ""`.
- A `go`, `cargo` or `cmake` component whose tool is only in `.tarantool/bin`
  of the project, or in the `PATH` of its `env`, builds: the check that runs
  before the build looked for the tool in the `PATH` of tt alone and failed
  it, though the build would have found the tool.
- A file deleted from the sources of a component, and the files of a
  component no longer in the product, leave `.rocks/` with the next
  `tt package build`, of the package and of a `path` dependency alike: they
  stayed in `_build/rock/<product>/` and were installed again. What a
  skipped incremental build wrote stays, and so do the other components in
  a build of one (`--component`); `_build/rock/<product>.json` records whose
  each file is. `--rebuild` starts from an empty `_build/rock/<product>/`.
- The rock `tt package pack --format rock` packs carries the license files
  of the package, `[package].license_files`, in `doc/`, as the `.tt`
  archive and the source rock do: a binary distribution of a BSD or MIT
  package has to. A project installing the rock has them in the install
  dir of the rock, `.rocks/share/tarantool/rocks/<name>/<version>/doc/`,
  where LuaRocks puts the documents of a rock; nothing else it installs
  changes. A license file that is not there fails the pack, as it fails the
  archive.
- A rock a project builds from its source rock has the license files of the
  package in `doc/` of its install dir, as its binary rock has them: the
  build installed the files it laid out alone, so a `.tt` archive of the
  project shipped the native module of the rock without its license. A
  license file the source rock does not hold is a warning.
- A `path` dependency holding a manifest has the license files of its
  package in `doc/` of its install dir too, as its binary rock has them, so
  a `.tt` archive of the project carries the license of what it ships of
  it. A license file that is a symlink, to the license of a monorepo say,
  is copied as the file it leads to, as `tt package pack` copies it; one
  the package does not hold is a warning.
- The source rock `tt package pack --format rock-src` packs carries the
  license files of the package whether git tracks them or not, as it
  carries the manifest: it took the files git tracks alone, so a `LICENSE`
  never committed reached the binary rock and not the source rock, nor the
  rock a project builds from it. A license file that is not there, or that
  leads out of the project, fails the pack, as it fails the binary rock.
- `tt emmylua check`, `doc` and `ls` leave out `_build/`, where
  `tt package build` copies the Lua files of the project and of its `path`
  dependencies: the configuration tt writes ignores `_build/**` with
  `.rocks/` and `.tarantool/`, and a project checked every module twice, its
  diagnostics too. `tt emmylua fmt` with no path passes luafmt
  `--exclude _build/**`, since luafmt walks every directory that is not
  hidden; a path given, `_build/` included, is formatted as before.
- `tt emmylua fmt` parses LuaJIT, as `tt emmylua check` does: a project
  whose `.luafmt.toml` set no `[syntax] level` failed on the literals of
  LuaJIT, such as `0ULL`, since luafmt parses Lua 5.5 by default. tt passes
  luafmt `--level lua-jit` unless `--level` follows `--` or the
  configuration luafmt reads for the paths, its own or that of `--config`,
  sets `[syntax] level`, which `--level` would override.
- A rock tt packed from a commit past a tag or with no tag,
  `1.2.1.dev.3.gabc1234-1` or `0.0.0.dev.36.g7170ebf-1`, counts as a
  release for a project that depends on it: resolving to it no longer warns
  that it tracks a branch, and it is taken over an `scm-1` of the rock. A
  rock packed from uncommitted changes, `1.2.0.dirty-1` or
  `0.0.0.dev.36.g7170ebf.dirty-1`, is no release: resolving to it warns
  that it was built from uncommitted changes, and a release of the rock is
  taken over it.
- A `path` dependency may be given by an absolute path,
  `{ source = "path", path = "/abs/dir" }`, in the manifest of the project
  and in that of a path dependency: the path was joined to the directory of
  the manifest, and resolving failed with `lstat <project>/abs/...: no such
  file or directory`. The lock keeps the path as it is written, so an
  absolute path ties it to the machine. Two path dependencies that declare a
  third, one by an absolute path and one by a relative path to the same
  directory, are no longer a conflict.
- `tt package build` of a project with a `path` dependency that holds
  neither a manifest nor a rockspec no longer fails with `Parse error
  processing dependency 'leaf == '`: the rock of the project declared the
  dependency at the version the lock pins, and the lock pins such a
  dependency at none. The dependency installs no rock, and the rock of the
  project no longer declares it.
- `tt package build` and `tt package pack` of a committed and tagged project
  no longer version it `1.0.0+dirty` when the project has `_build/tt.lock`
  in git, as one has whose first commit came before its `.gitignore`: tt
  writes its pid into that file, the lock of the project, before it derives
  the version, and the change counted as an uncommitted one. The build
  directory of the project, tt's own, is left out of the check, and the
  version is derived before the build writes anything else.
- `tt package install` of a with-deps archive accepts the runtime that
  `tt package pack` bundled for the same `[platform]` requirement: pack takes
  a prerelease, tt 3.0.0-alpha.2 say, for `tt = ">=3.0.0"` by its
  major.minor.patch, with a warning, and install refused the archive with
  `bundled tt 3.0.0-alpha.2 does not satisfy the project's requirement
  ">=3.0.0"`. Install checks the bundled runtime by the same rule now and
  warns the same way. The bundled prerelease tt is laid as the tt binary
  installation `tt_3.0.0-alpha.2` instead of being skipped as one that
  `cannot name a tt binary installation`: `tt binary list`, `switch` and
  `install` read a prerelease of tt named the way its tags are,
  `3.0.0-alpha.2`, where `tt binary list` failed with `failed to parse
  version "3.0.0-alpha.2"` on such an installation.
- The hints of `tt package pack` for an `[ee]` runtime it found none of name
  a command that exists, `tt binary install tarantool <version>ee` and
  `tt binary install tt <version>ee`, instead of `tt binary install
  tarantool-ee` and `tt binary install tt-ee`, which fail with `unknown
  command`. The help of `tt binary install tarantool` and `tt binary install
  tt` says that `--local-dir` installs Enterprise Edition for an Enterprise
  version, `3ee` or `2.15ee`: given a bare version, or none, the command
  installs Community Edition, which `--local-dir` is refused for. Two
  entries of 3.0.0-alpha.1 below named the commands that do not exist as
  well, and name the ones that do now.
- `tt rocks pack` and a `--pack-binary-rock` run on a system with no `zip`
  say that LuaRocks packs a rock with the zip program only when it failed
  for want of it: `tt rocks pack foo` of a rock that is not installed said
  so after `cannot find package foo`. tt gives the run a stand-in for zip
  as LuaRocks' `ZIP` variable, which records that LuaRocks ran it and
  fails as no zip does, and gives the hint when it ran.
- `tt package pack` that bundles the active `tarantool` of a project, the
  link `.tarantool/bin/tarantool` to a tt binary installation, bundles the
  `LICENSE` and `share/tarantool/` the installation keeps beside the
  executable: they were looked for beside the link and in `.tarantool/`,
  and the pack warned that it bundled Tarantool without a license.
- A pid file is no longer seen empty while its owner takes it: the watchdog
  of an instance, `tt daemon` and `tt tcm` created the file, then locked it
  and wrote the pid, so a `tt instance stop` or `status` run at that moment
  could take the instance for stopped, or find it owned by pid 0. The file
  is now written and locked under a name of its own and only then put at its
  path, by a link or by a rename over a stale file under that file's lock.
  `tt daemon status`, `stop` and `start` and `tt tcm status` and `stop` tell
  whether the daemon, the watchdog of TCM and TCM run by the lock of their
  pid files, as `tt instance` does, rather than by whether the pid in the
  file names a live process, which may be an unrelated one by then. TCM
  started without `--watchdog` inherits the lock of `tcm.pid` from
  `tt tcm start` and holds it for as long as it runs; a `tcm.pid` written by
  an earlier tt, which nobody holds, is taken for a TCM that has exited.
- The watchdog of an instance no longer reads `instances.yaml` and
  `config.yaml` itself: it read them as it came up and before every restart,
  so an edit made right after `tt instance start` changed what started, and
  one made later changed what a crash restarted. `tt instance start` now
  resolves what each instance runs - the binary or `tarantool`, the script or
  cluster config, the arguments, the environment, the restart policy and the
  paths - before it returns, and hands that to the watchdog, which runs it
  for its whole life, restarts included. An edit takes effect at the next
  `tt instance start` or `tt instance restart`; `tarantool` still reads
  `config.yaml` at every start, as `config:reload()` does. What the watchdog
  runs is in `var/run/<app>/<instance>/launch.json` while it runs, and
  `tt instance status --details` names the `tarantool` a running instance
  runs on rather than the one a new start would choose.
- `tt instance status` of a description with `"*"` whose `config.yaml`
  points to a config storage that is out of reach no longer fails with `no
  instances` when no instance has run yet. `"*"` stands then for the
  instances known on this host: those the description names, those the
  topology of `config.yaml` itself declares, and those with state under
  `var/run/<app>/` or, new, `var/lib/<app>/`. A warning names the storage
  and says that the list may be incomplete, and the command exits with 0
  once it has printed the rows; with no instance known at all, the error
  says so and names the storage. `stop`, `kill`, `logs` and `logrotate`
  find the instances the same way. `start`, `restart` and `check`, which
  need the config, fail with an error that names the storage, such as `the
  config storage etcd http://127.0.0.1:2379, prefix "/app" cannot be read`.
- `tt binary list` writes the list, and only the list, to stdout: one line
  per installed version, the product first, `tarantool  3.9.0 [active]`,
  so a script can read it. The product used to be a log line on stderr,
  printed before the header of stdout, and the active version was wrapped
  in colour codes in a pipe and with `NO_COLOR` set; the colour now comes
  only on a terminal and not with `NO_COLOR`. A local build is listed by
  its path, and one whose executable is gone is marked `missing`. `-o json`
  and `-o yaml` print the same data.
- `tt binary switch` with no version shows no menu off a terminal: it
  drew one into the pipe and failed with `failed to choose program: ^D`.
  When stdin or stdout is not a terminal, it fails with `a version is
  required off a terminal: tt binary switch tarantool <version>; installed:
  3.9.0, 3.8.2, 3.8.1ee`, changing nothing. On a terminal, `tt binary
  switch tarantool` and `tt binary switch tt` no longer ask for the edition
  of the product they name: the menu lists the installed versions of both
  editions, the Enterprise ones as `3.8.1ee`, with the cursor on the active
  one.
- `tt binary switch tarantool 3.9` selects the one 3.9 installed, as
  `tt binary install tarantool 3.9` installs one: `switch` takes `X`, `X.Y`
  and `X.Y.Z` of every product, and fails listing the matches when several
  are installed. It failed with `binary tarantool_3.9 is not installed`,
  naming a directory. A version that is not installed is now named as it
  was asked for, with the installed versions:
  `tarantool 3.10 is not installed in the selected scope; installed: 3.8.2
  (active), 3.9.0`; `tt binary uninstall` says the same instead of
  `program is not installed`. `uninstall`, which removes what it matches,
  still takes no `X` or `X.Y` of Enterprise, tt Enterprise and TCM.
- `tt binary search tarantool` lists the releases only: about half of the
  list was `X.Y.Z-entrypoint` tags, which mark where a version starts in
  the repository, are no releases, have no prebuilt build, and took a
  source build of minutes to install. `--all` lists them too, and
  `tt binary install tarantool 3.5.0-entrypoint` warns that it is a
  development tag built from source.
- An interrupted `tt binary install` leaves nothing in `TMPDIR`: a source
  build of Tarantool stopped by Ctrl-C or `SIGTERM` left its clone and
  build directory, about 800 MB, and its log behind, as the cleanup ran
  only when the installation returned. tt now stops the build commands
  (`git`, `cmake`, `make`, `mage`), removes the temporary directories, the
  logs and a version half-copied into the scope, and then ends by the
  signal; `--no-clean` keeps the files and names them.
- A project keeps working after it is moved or copied. The active links of
  `.tarantool/bin` and `.tarantool/include` pointed at absolute paths, so
  after `mv` the project's tarantool was dangling, and `tt binary list`
  showed the link text as a version; `.env/activate.sh` exported the old
  directory. The links tt makes into the versions of a scope are now
  relative, `../versions/tarantool/tarantool_3.9.0/tarantool`, in every
  scope and for the runtime `tt package install` lays into a project;
  `activate.sh` finds the project from its own path when bash or zsh
  sources it, and keeps the directory it was written in for a shell that
  does not tell, such as dash. The first install also writes
  `activate.fish` and `deactivate.fish` for fish, adding them to a
  project that has the sh scripts already, and prints `source
  .env/activate.fish` when `SHELL` is fish. Links and scripts written by
  an earlier tt stay as they are: `tt binary switch` rewrites the links.
- The help of `tt binary list` said that the project scope uses only the
  `.tarantool` of the current directory; it is the `.tarantool` of the
  project the current directory is in, from its subdirectories too, as the
  help of `tt binary` says. Outside every project, the first `tt binary
  install` says that it installs into the `.tarantool` of the current
  directory, rather than creating `.tarantool/` and `.env/` in `$HOME`, say,
  without a word.
- Searching or installing Tarantool Enterprise, TCM, tt Enterprise or the
  SDK without customer-zone credentials off a terminal no longer prompts
  `Enter Email:` into a pipe and fails with `reading the email: EOF`. It
  fails at once with one error: `customer-zone credentials are needed for
  Tarantool Enterprise and are not given: pass --credentials-file FILE ...
  or set TT_CLI_EE_USERNAME and TT_CLI_EE_PASSWORD`; one of the two
  variables set without the other is an error naming the missing one. On a
  terminal the prompt is written to stderr. `tt binary install` reported
  the failure twice, and `tt binary search` printed `Available versions of
  tcm:` before it: the heading now comes only with the versions.
- `tt emmylua rock --version 0.30.0pre1`, a release tt knows from a commit
  of EmmyLua, fails saying that the release has no builds to download for
  any platform, and how to pack it from a local build. The error began with
  `unsupported platform`, as if the host were to blame.
- `tt emmylua check`, `doc`, `ls` and `config` warn of a Tarantool without
  EmmyLua stubs once for each Tarantool executable, where they
  warned on every run: a marker in `<user cache>/tt/emmylua/once/`
  remembers the executable by its real path, version, size and time of
  change, so another Tarantool, or an upgrade in place, is warned of anew.
  Later runs print the line with `-V` only.
- `tt emmylua check`, `doc` and `ls` in a git work tree leave out what git
  ignores, as `tt emmylua fmt` does: the directories git ignores whole and
  the untracked Lua files `.gitignore`, `.git/info/exclude` or
  `core.excludesFile` match go to `workspace.ignoreDir` of the configuration
  tt writes. They read them as code of the project, so a scratch file or a
  vendored tree git ignores was checked and documented. `.rocks/`,
  `.tarantool/` and `_build/` of the root go to `ignoreDir` too, whatever git
  says, so EmmyLua no longer walks them, while the libraries under `.rocks/`
  are read as before. A path given to `check` or `doc` is checked as given,
  git ignoring it or not; what git ignores under a directory given is still
  left out.
- `tt emmylua check` of a project that tests with luatest, that of the
  tutorial "Your first package" say, no longer
  reports every assertion of its tests, `t.assert_equals(...)` as an
  undefined field that may be nil. `luatest/init.lua` builds the module out
  of `luatest.assertions` through a metatable, which EmmyLua 0.30 does not
  follow, and defines `before_suite` and `after_suite` at run time, which no
  release sees. With luatest among the libraries, the configuration tt
  writes reads a stub of that entry module in its place,
  `.tarantool/emmylua/stubs/luatest/init.lua`: the module is the assertions
  module of the rock, with the fields `luatest/init.lua` sets, so the
  assertions are those of the luatest installed and a misspelled one is
  still reported. luatest ships no EmmyLua annotations of its own.
- `tt emmylua prepare` in a project that already declares EmmyLua, which it
  leaves as it is, ends with the version the lock pins and the rock server
  of the declaration, `EmmyLua 0.30.0pre1-1 from <server>`. It named the
  release and the server it was asked for, the default ones without flags,
  as if it had declared them.
- `tt -V` says `tcm executable is not found` when there is no tcm, where it
  printed `tcm executable found: ""`, and prints the line on the prefix of
  Tarantool once per command: a command that resolves the prefix more than
  once, `tt emmylua prepare` installing the rocks say, printed it each
  time.
- The build of a rock in a project with a Tarantool of its own,
  `.tarantool/bin/tarantool`, and none on `PATH` - a dependency that
  `tt package build` or `install` builds, or a rock of `tt rocks` - no
  longer fails when it runs `tarantool`: the cmake of `cv` stopped on
  `tarantool not found in PATH`, and that of `cartridge-cli` had no
  `cartridge` to install. A rock build runs the Tarantool the rock is
  built against: tt puts the directory of its link, `.tarantool/bin`,
  first in `PATH`, unless `PATH` finds that `tarantool` already, so a
  `tarantool` of `PATH` that is another one no longer runs in its place.
- `tt binary install tarantool` installs the prebuilt release on Gentoo
  rather than building it from source: the check of the platform looked
  for `libgcc_s.so.1` next to the glibc loader only, and Gentoo keeps it in
  the directory of GCC, which `/etc/ld.so.conf` names. The check looks in
  the directories of `ld.so.conf` and the files it includes too, after
  that of the loader, as the loader does.

## [3.0.0-alpha.2] - 2026-11-05

Components in more languages, and builds that find what they need.
`backend = "cargo"` builds a module component in Rust, `tt wasm`
(experimental) prepares a project for WebAssembly components that
tarantool-wasm runs, and `incremental = true` skips a `make` or `shell`
component whose inputs did not change. The builds find the programs of the
project's `.tarantool/bin` ahead of `PATH`, a dependency declared with
`registry` is taken from that server, and `tt binary install tt` installs the
latest published release and checks it against the checksums of the release.
tt 3 itself installs with one line: `install.sh` takes its newest release from
GitHub, checks it the same way and puts `tt` into `~/.local/bin`, or builds it
from a commit with `--commit`. On macOS a native module is named `.dylib`, and
`tt package build` accepts a program as `static` when the only libraries it
needs are the ones macOS links into every program. A build of a pre-release
tag now says what it is: `tt version`, its `--short` and `--commit` forms and
the stamps tt writes into manifests kept only the numeric part of the tag, so
a build of `v3.0.0-alpha.1` called itself `3.0.0` and the parser that reads
that output refused it. The Go tests of the whole module now run on macOS in
CI, the end-to-end tests of the edition with the separate license run in the
full pipeline only, and the packages of a release are no longer uploaded to
the Tarantool repository: they are the assets of the release.

### Added

- `backend = "cargo"` builds a module component too: the library of the
  package as a `cdylib`, the native module `<module>.so` - `.dylib` on macOS,
  linked with `-undefined dynamic_lookup` - which Tarantool loads with
  `require` and as the module of C functions, such as those of the
  `tarantool` crate. `module` names it; the name of the library is the
  default. `target/` of the component is not laid out.
- `incremental = true` in the build of a `make` or `shell` component, a
  module or an executable one, skips the build when its inputs - the build
  block and the files of the component but those its `.gitignore` files
  ignore - are those of the last one, and what it left - its outputs, the
  files it wrote into `TT_OUTPUT_DIR` - is still there. `tt package build
  --rebuild` and `tt package pack --rebuild` build such a component anyway.
- `tt package build` checks the `.wasm` files a component lays out: a file
  that is no WebAssembly binary fails the build, and a core module, which
  tarantool-wasm does not load, is laid out with a warning.
- `tt wasm prepare`, `tt wasm new` and `tt wasm status` (experimental): run
  WebAssembly components with tarantool-wasm. `prepare` packs the native
  module of a release as a rock in the project and declares it, installs into
  `.tarantool` tarawasm, which builds the components for now, and the tools
  of their languages it can, checks the others, and restores the SDK each
  component pins; `new` adds a component, from a template when asked; `status`
  reports what a build lacks, changing nothing; `rock` packs the rocks of
  every build of a release for a rock server, which `prepare --rock-server`
  declares the dependency from. `TT_WASM_RELEASES` names a table of releases
  of one's own: a mirror. Nothing is installed into the system: a tool tt
  cannot install into the project is named, with its version.
- `install.sh` installs `tt` 3 from a GitHub release with one line:

  ``` console
  curl -fsSL https://raw.githubusercontent.com/tarantool/tt/v3/install.sh | sh
  ```

  It takes the newest stable `tt` 3 release, or the newest pre-release while
  there is none, verifies the archive against `checksums.txt` and puts `tt`
  into `~/.local/bin`, `/usr/local/bin` for root. `--version`, `--dir` and
  `--openssl` select the version, the directory and the `tt-openssl` build.
- `install.sh --commit <commit>` builds `tt` 3 from a commit of the
  repository with `go build` instead of installing a release: a hash, full
  or short, a branch or a tag, and the commit of a pull request by its full
  hash. The binary reports the version `git describe` gives the commit, as
  a binary of `mage build` does, and the build runs on Intel macOS too. It
  needs `git` and Go.

### Changed

- `tt binary install tt` without a version installs the latest published
  release instead of the newest tag, so a tag pushed before its release no
  longer makes the install build from source. `--source-build` and
  `--local-repo` keep the newest tag.
- The builds of the components and the hooks find the programs of the
  project's `.tarantool/bin`, where `tt binary` installs them, ahead of
  `PATH`, with or without `.env/activate.sh`.

### Fixed

- `tt package build` accepts a macOS executable as `static` when it needs
  only the platform's base libraries, libSystem and libresolv: a Go program
  without cgo that uses no TLS. Every Mach-O program was refused before. A
  program that asks for the CoreFoundation or Security frameworks, which Go
  links in for `crypto/x509`, is still refused.
- `tt version --commit` of a build of a pre-release tag reads as a version
  again: `tt binary install tt` of a master build parsed `3.0.0-alpha.1.abc1234`
  as a version and failed.
- Builds of pre-release tags keep the pre-release in `tt version` and
  `tt version --short`: a build of `v3.0.0-alpha.1` reported `3.0.0` instead
  of `3.0.0-alpha.1`.
- On macOS the `c` and `lua-c` backends name a module `<module>.dylib`, the
  name Tarantool looks for there, and a `.dylib` a component lays out goes to
  `.rocks/lib/tarantool/`: a module was `<module>.so`, which `require` did
  not find, and a `.dylib` went to `.rocks/share/tarantool/`.
- `tt binary install tt`: verify the downloaded release archive against
  `checksums.txt` of the release. A mismatch fails the install instead of
  falling back to a source build; releases before 1.1.0 publish no checksums
  and install unverified with a warning.
- `tt package build` and `tt package fetch` install a dependency declared
  with `registry` from that server: they looked for it in the configured
  registries only, where it may not be. A directory in `registry` is
  relative to the manifest, as one in `[platform].registries` is; it was
  relative to the directory tt ran in.

## [3.0.0-alpha.1] - 2026-11-03

The first release of tt 3: one binary that supervises Tarantool instances,
drives replicasets and packages applications, with a Go API for distributions
and modules that a build can pin. This alpha is the command surface of v3 —
`tt instance`, `tt package`, `tt binary` — the integrity-checked packages and
distributions, `TT_*` variables read as the types their schema gives them, and
a documentation site in `doc/` whose command reference is generated from the
help of tt. This is a prerelease: the API may change before 3.0.0, and the
documentation is a preview that is still being written.

### Added

- The Go API for distributions and tt modules: `core.WithIntegrity` lets a
  distribution choose the integrity provider of tt;
  `github.com/tarantool/tt/sdk/connect.RedactCredentials` and
  `github.com/tarantool/tt/sdk/log.RedactTarget` hide the credentials of a
  URI and of a target a message quotes;
  `github.com/tarantool/tt/sdk/cluster.ErrIntegrityCheckFailed` is wrapped by
  the error for data in a config storage that fails the integrity checks.
- `tt package pack --with-integrity-check KEY`, in a distribution with the
  RSA integrity provider: sign the archive. The package gets `hashes.json`,
  listing what Tarantool loads, and `env_hashes.json`, listing every other
  file, each with its signature, and each bundled runtime an
  `env_hashes.json` of its own; a template record that runs a file outside
  the package fails the pack. A package packed `--without-deps` is not
  signed.
- `tt package install` with `--integrity-check`: install only a signed
  archive, into the user or the system scope, the version and each bundled
  runtime checked before they are put in place; a changed or an added file
  is refused, and so is a runtime installed already that is not the signed
  one.
- `tt binary build tt`: build a distribution of tt - the tt core and the tt
  modules compiled into one binary - from `tt.manifest.toml`. Every field but
  `manifest_version` and `manifest_kind = "tt-distribution"` is optional: the
  core defaults to the one of the running tt and takes any Go version query
  or a local checkout; modules are local directories, module paths or
  `module@version`, and the modules of the core's repository follow its
  commit. `[distribution]` sets the title, the edition, the integrity
  provider and whether tt's own commands and external modules are in;
  `[build]` sets the TLS implementation and extra tags and linker flags.
  `tt.manifest.lock` and `tt.manifest.sum` pin what the build is made of,
  not how it is compiled, so one lock builds every TLS implementation and
  stays as it is while nothing it pins changes; `--update` re-resolves it and
  `--locked` reproduces it. An application manifest and a
  distribution manifest refuse each other's command by name.
- `tt binary build tt --vendor DIR`: make an offline bundle of a distribution
  instead of the binary - the main module with every module vendored, the
  local modules copied in, and `build.env` and `build.sh` with the tags and
  linker flags of each TLS implementation - which builds with the Go
  toolchain alone, with no network, no module cache and no tt.
- `tt binary build tt --core VALUE` and `TT_DIST_CORE`: build a distribution
  on a local checkout of the core or on a version query instead of `[core]`,
  without editing the manifest. The lock is neither read for the core nor
  written, and `--locked` refuses the override.
- `tt.manifest.lock` records `content_hash` of every local module and local
  core - the hash of the files a bundle would copy - and `tt binary build tt
  --locked` fails when they changed since the lock was written.
- `content_hash` and the bundle of `--vendor` leave out what `.gitignore`
  ignores, so a binary built in a checkout of the core or of a module is no
  change for `--locked`. The `.gitignore` files are the module's own and
  those above it up to the root of its repository, read without git, so a
  tarball of the checkout hashes the same; the excludes of the machine are
  not read. The Go and cgo sources, `go.mod`, `go.sum` and the files
  `//go:embed` embeds count even when ignored, and the bundle carries
  exactly the files the hash covers.
- `[replace]` in `tt.manifest.toml`: replace a Go module of the build with a
  local directory or with another module version, as a `replace` directive of
  a `go.mod` does. Go applies those of the main module only, so a tt module
  that depends on an unpublished library had no way to be built into a
  distribution. The version may be a query; the lock pins it, records a
  directory by `content_hash`, and `tt binary build tt --locked` fails when
  the directory changed. `--vendor` copies the directories into the bundle,
  which builds offline. The core, the modules of its repository and the
  `[dependencies]` modules are refused: they have `[core].path`, `--core`,
  `path` and `version`.
- `tt version` of a distribution with a version of its own also shows the
  version of the tt core it is built on, and `tt version --modules` lists the
  modules the binary is built from with the versions Go recorded for their
  Go modules. For a core built from a directory, `[core].path` or `--core`,
  for which Go records no version, the build stamps the one `git describe`
  tells of its checkout, as the magefile does for tt itself; an offline
  bundle carries it.

- `tt cluster topology -c <CLUSTER_CONFIG|URI>`: show a Tarantool 3 cluster's
  configured membership and current instance state. Read the configuration
  from a file, etcd or Tarantool Config Storage and query instances in parallel.
  Print a table by default or JSON with `--format json`, including replicaset
  and instance UUIDs, instance names, hostnames, read/write modes and
  reachability. Keep unavailable instances, unavailable replicasets and
  configured empty replicasets in the result. Support storage credentials and
  the connector TLS, encrypted key password and connection timeout flags.
  Share configuration loading and topology discovery with backup and restore
  planning.
- `mage lint:python` and `mage lint:full`: accept `--fix` to let Ruff apply
  automatic Python lint fixes.
- `tt backup`: add full and incremental point-in-time backup workflows for
  Tarantool 3.8 and newer. `start` opens `box.backup`, freezes the replicaset
  membership and recovery points, and writes a compressed archive and manifest
  fragment. `--snapshot` takes a fresh checkpoint before a full backup;
  `--from-vclock` selects an incremental backup. `finalize` closes the backup
  and removes its local artifacts, with `--force` to close it when local metadata
  is unavailable. Both commands accept `--dir` and the connector TLS, encrypted
  key password and connection timeout flags. A failed start closes the backup
  it opened; an already open backup is reported with its identifying details.
- `tt backup plan`, `upload` and `last`: plan against the configured and live
  cluster topology, validate and upload per-replicaset archives, aggregate a
  versioned cluster manifest, and inspect the latest backup. Plans carry the
  cluster and environment scope and record why a full backup is required.
  Upload checks the plan, fragments, checksums, archive contents and current
  storage before publication, reports missing or partial shards as warnings,
  and records archive paths relative to the storage root. `tt backup-id`
  generates a sortable UTC identifier for a new backup.
- `tt backup verify` and `gc`: check manifest chains and archive checksums,
  distinguish an unfinished upload from corruption, and apply full-backup or
  age-based retention with optional `--dry-run`. Garbage collection preserves
  the chains retained backups need, restricts deletion to the backup layout,
  rechecks orphaned archives, and reports actual deletions. All storage commands
  accept `--cluster-name` and `--environment`, and support filesystem or
  S3-compatible storage selected by URI or a configuration file. Backup and
  restore verdicts use command-specific exit codes from 3 upward, keeping
  them distinct from v3 request errors (1) and system failures (2).
- `tt restore plan`: resolve a named recovery point or timestamp within its
  own complete backup chain, optionally select `--replicasets`, and produce
  per-instance restore targets from the cluster configuration and frozen backup
  membership. Plans distinguish out-of-range requests, missing points and broken
  chains, and refuse replicasets absent from the backup.
- `tt restore apply`: verify checksums and archive-chain metadata before
  clearing restore-owned files. Restore the snapshot, WAL and vinyl trees
  to separate directories derived from `--config` and
  `--instance`, or selected with `--snapshot-dir`, `--wal-dir`, `--vinyl-dir`
  and `--work-dir`. Truncate WAL by its recorded log position while preserving
  its starting vclock, check restored journal continuity, target membership,
  snapshot identity and startup compatibility, and write a per-instance
  restore-state marker after success. Preserve vinyl space/index directories
  and route archive names by file type even when data directories overlap.
- `sdk/backup`: add filesystem and S3 object storage and streaming tar+zstd
  archive APIs. Filesystem writes use atomic replacement, validate the declared
  size, and sweep stale temporary files only on the first write; a missing
  storage is distinct from an empty prefix. S3 reads distinguish a missing key
  from a missing bucket. Archive readers reject unsafe names, links and
  special-file entries, preserving the snapshot, WAL and vinyl archive layout.
- `tt cluster`: add the worker publish, show and delete subcommands.

- `tt connect` and connector-based `tt replicaset` commands: add
  `--sslpassword` and `--sslpasswordfile` to decrypt private SSL keys, and
  `--connect-timeout` to bound binary connection establishment (default: 1s).
- `tt instance status`: add `--instance-timeout` to limit status collection
  for each instance; the default is 5 seconds, and `0` disables the timeout.
- `tt binary install tt`: install Community release binaries from GitHub Releases
  on Linux amd64/arm64 and macOS amd64 when available. Other platforms and
  releases without matching archives build from source automatically, sharing
  the Tarantool installation flow. Use `--source-build` to always compile from
  source. Archives are downloaded directly from release URLs. A missing archive
  (HTTP 404) falls back to a source build; other download errors and damaged
  archives stop installation.
- `tt binary install`: select `--scope project` (the default), `user`, or
  `system` when installing `tt`, `tarantool`, `tarantool-ee`, `tcm`, or
  `tarantool-sdk`.
  Project installations use `.tarantool/` in the project directory: the
  current directory or its nearest parent with `app.manifest.toml`,
  `.templates/<name>/instances.yaml` or `.templates/<name>/config.yaml`, so
  running from a subdirectory of a project installs into the project. Outside a project, the current
  directory is used. A directory inside the `versions/` or `apps/` tree of
  the user or system root is an installed version, not a project: the
  project scope refuses to work there and points at `--scope user` or
  `--scope system`.
  On Linux, user installations use `$XDG_DATA_HOME/tarantool` when
  `XDG_DATA_HOME` is absolute, falling back to `~/.local/share/tarantool`.
  System installations use `/opt/tarantool`. On macOS, the corresponding
  roots are `~/Library/Application Support/tarantool` and
  `/Library/Application Support/tarantool`. `TT_USER_ROOT` and
  `TT_SYSTEM_ROOT` override the user and system roots on any OS;
  `TT_USER_ROOT` takes precedence over `XDG_DATA_HOME`. Unlike a relative
  `XDG_DATA_HOME`, which is ignored, a relative value of either variable is
  an error.
- `tt binary search` and `tt binary install`: add `--credentials-file <path>`
  for remote EE/TCM/SDK searches and downloads, allowing customer-zone
  credentials to be supplied from a file without `tt.yaml`.
- `tt binary install tarantool` of an Enterprise version (`Xee`),
  `tt binary install tarantool-sdk`, and `tt binary install tcm`: accept `X`,
  `X.Y`, and `X.Y.Z` to select the latest matching stable build, including from
  `--local-dir`. Omitting the version selects the latest stable build.
  EE and SDK use `gc64` by default. Complete version names select exact builds,
  including `nogc64` and RC.
- `tt binary switch` and `tt binary uninstall`: accept the complete numeric version `X.Y.Z`
  for EE/TCM/SDK when exactly one installed version matches in the selected scope.
  Ambiguous requests report matching full names without changing active links
  or removing installations. Full names select specific builds.
- `tt binary search tarantool-sdk` (aliases: `sdk`, `SDK`): search SDK archives
  and mark complete SDK installations in the selected scope. An SDK is active
  when all its components and headers are selected.
  `tt binary search tarantool-ee` separately marks standalone Enterprise
  installations.
- `tt binary list`, `tt binary switch sdk`, and `tt binary uninstall sdk`:
  list, select, or remove SDK versions in the selected scope. Switching an SDK
  selects its components and headers together. Individual components
  can also be selected using `sdk-<bundle-version>` identities, independently
  of standalone product versions.
- `tt binary install tarantool --from-build <dir>`: link an existing
  Tarantool build into the selected scope without copying or rebuilding it.
  `--include-dir` selects the source headers; no version argument is accepted.
  The command can also link an Enterprise build.
- `tt package build`: build a manifest package (`app.manifest.toml`) into
  `.rocks/` — resolve and lock dependencies, materialize the pinned closure,
  run each component's build backend, lay component files out under their
  install namespace and generate `version.lua`. `--product` selects the product
  and `--locked` fails on a stale lock instead of re-resolving.
- Manifest: executable components. A component with `kind = "executable"`
  builds the external processes of an application from their sources into
  `.rocks/bin/`, its `TT_OUTPUT_DIR`, instead of laying files out under the
  package's namespace; `include`, `exclude` and `namespace` are refused on it
  and `build` is required. It takes the new `go` backend (`go build -trimpath`
  for the build platform; fields `package`, `name`, `tags`, `ldflags`, `cgo`,
  `static`; cgo off unless `cgo = true`), the new `cargo` backend
  (`cargo build --profile --bin`, the binary's path taken from cargo's JSON
  messages; fields `bin`, `package`, `features`, `profile`, `static`), or
  `make` and `shell`. `static = true` makes a cgo Go program static
  (`-linkmode external -extldflags -static`, tags `netgo,osusergo`) and builds
  a Rust one for `<arch>-unknown-linux-musl`; it is refused for darwin. A
  field of another backend on a `go` or `cargo` build, or a field of `go` or
  `cargo` on another backend's build, is a validation error, and two
  components may not build one program name. A missing `go` or `cargo` fails
  the build before anything is built. Every program the build puts into
  `.rocks/bin/` must be an executable ELF or Mach-O program of the build
  platform, and a static one under `static = true`, or the build fails
  (exit code 2). The build records which files of `.rocks/bin/` are the
  package's own in `_build/executables.json`, and `tt package pack` carries
  them, and not the console scripts of rocks, in a `--without-deps` archive
  too, which they pin to the host platform; the programs of components outside
  the packed product travel in neither mode.
- `tt package fetch`: materialize `.rocks/` strictly from the lock, without
  re-resolving or running component build backends.
- `tt package pack`: run the full build and assemble the result into a
  reproducible `.tt` archive (`tar.zst`) at
  `_build/pack/<package>-<version>-<token>.tt`, printing the path to stdout. By
  default the archive is self-contained: it carries `_runtime/` (Tarantool, tt,
  and TCM when `[platform].tcm` is set) and the whole dependency closure, so
  installing it needs no network. `--without-deps` drops both and leaves the
  `bundled_*_version` lock fields empty. The `<token>` is the host platform
  (`linux-amd64`, `darwin-arm64`, ...), and `any` only for a `--without-deps`
  archive with no native file: any ELF or Mach-O file in the archive, by
  content rather than name — a compiled module, an executable from
  `[package].include`, a hook's output — pins it to the host platform, and one
  built for another OS or architecture fails the pack, naming the file.
  Runtime components are taken from
  `<user cache>/tt/runtimes/<component>/<flavor>/<version>/`, falling back to
  the active tt environment when it satisfies `[platform]`, with a warning. An
  Enterprise build satisfies a `[ce]` requirement (the default) as well as an
  `[ee]` one; a Community build satisfies only `[ce]`. The bundled Tarantool's
  license file travels with it when the build ships one, wherever it sits
  relative to the binary; the Enterprise SDK ships none, and the pack then says
  so and continues. A Community Tarantool built from a release tag
  (`3.8.1-0-ge643f88a5e0c`, zero commits after the tag) is recorded in
  `bundled_tarantool_version` as the release, `3.8.1` — the name
  `tt binary install tarantool 3.8.1` installs it under; a build off a tag
  keeps its full version, and Enterprise versions are recorded as reported.
  Archives are byte-reproducible for a given commit; set `SOURCE_DATE_EPOCH` to
  pin the build timestamp explicitly.
- `tt package install`: unpack a `.tt` archive into a scope and bring the tree
  to a runnable state. Every scope accepts both archive modes: a with-deps
  archive is a plain offline extraction, while a `--without-deps` archive
  additionally refetches its dependency closure from the registry using the
  lock's pins. The runtime a with-deps archive bundles in `_runtime/` is
  installed the way `tt binary install` installs it — the executable at
  `versions/<product>/<product>_<version>/<exec>`, Tarantool headers under its
  `include/` — into `versions/` of the scope root, unless that installation
  exists already, so `tt binary list` shows it and applications bundling the
  same runtime share it. The installation is named by the version the lock
  records (`bundled_tarantool_version` and so on), so a release Community
  Tarantool shares the installation `tt binary install` makes, while a build off
  a tag, an Enterprise build, tt and TCM are installed under the full version
  they report and may sit next to a `tt binary` installation of the same
  release. In the project scope that is
  `.tarantool/versions/`, and there is no `_runtime/` in the project any more;
  a project that selects no tarantool yet gets the bundled one selected in
  `.tarantool/bin` (and `.tarantool/include`), one that does keeps its choice
  with a warning. In `user` and `system` the active links `bin/` and `include/`
  are not touched: an installed application runs on the tarantool its lock
  bundles. Several packages installed into one
  project share a `.rocks/` tree, so a dependency they lock at different
  versions is reconciled to the highest locked version satisfying every
  package's constraints, or the install fails with a breakdown. Per-package
  metadata (manifest, lock, VERSION) is recorded under `.rocks/manifests/<pkg>/`
  for inventory and dependency refcounting. In `--scope user` and
  `--scope system` the archive becomes one version of an application, laid out
  the way `tt binary` lays out its products and under the same root
  (`TT_USER_ROOT`, by default `~/.local/share/tarantool`; `TT_SYSTEM_ROOT`, by
  default `/opt/tarantool`): `<root>/versions/<pkg>/<pkg>_<version>/` holds the
  whole archive like a project — manifest, lock and `VERSION` at its top,
  `.rocks/`, `.templates/`, payload and license files — and
  `<root>/apps/<pkg>` is pointed at it, replaced atomically. Install activates
  the version it installed; there is no command to switch between installed
  versions yet. Versions live side by side and share nothing, so there is no
  reconciliation there; the version comes from the archive's `VERSION`, and
  names of `tt binary` products (`tarantool`, `tt`, `tcm`, ...) are refused.
  `--locked`
  refuses an archive whose lock diverges from its manifest, `--upgrade` installs
  only a strictly higher version (in `user` and `system`, higher than every
  installed one), `--force` reinstalls over a collision (in `user` and
  `system`, replaces that version, refused while instances of the application
  run), and `--yes` skips the reconciliation prompt. Installing several
  archives at once exits 3 when some succeed and some fail.
- `tt package list`: show the packages installed in a scope — in the project
  scope the project's own package plus every guest installed from an archive,
  read from the metadata `tt package install` records under
  `.rocks/manifests/<pkg>/`; in `user` and `system` every application under
  `<root>/versions/` (skipping the products of `tt binary`), with the active
  version `<root>/apps/<pkg>` selects and every installed one (`versions` in
  the machine formats). Nothing is fetched and nothing is resolved; this
  reports what is on disk, not what the current manifest declares. `--scope`
  selects the tree and `-o/--format` picks the output: `table` (the default),
  `json` or `yaml`.
  `--tree` renders the scope as a single tree rooted at the project's own
  package, with each guest beneath it and each rock beneath whatever requires
  it, read from the LuaRocks tree manifest. Every rock is annotated with whether
  another package holds it too — that is, whether `tt package uninstall` would
  take it along or leave it. A rock the walk cannot root, because the tree
  carries no manifest or its edges are incomplete, is still shown, under a group
  that says its parent is not recorded. In the machine formats the same
  information arrives as a top-level `rocks` index giving each rock's owners and
  what it `requires`, plus a per-package `direct` list naming the declared
  subset of the closure. The index is `rocks` rather than `dependencies` because
  a package entry already carries a `dependencies` object, and one name must not
  stand for two shapes. `--tree` applies to the project scope only: the
  versions of `user` and `system` share no dependencies.
- `tt package uninstall <name>`: remove an installed guest package — its files
  and its metadata, plus every shared dependency nothing else still needs. A
  dependency is owned by every installed package whose lock pins it, so one
  another package still holds stays in place and is reported as kept. The
  project's own package is not a guest and uninstall refuses to remove it.
  In `--scope user` and `--scope system` it removes an application: every
  installed version under `<root>/versions/<pkg>/` and `<root>/apps/<pkg>`. It
  refuses while an instance of the application runs, as a pid file under
  `<root>/var/run/<pkg>/` naming a live process tells, and it keeps the
  instance data under `<root>/var/`, the host files under `<root>/etc/<pkg>/`
  and the runtimes in `<root>/versions/` other applications may use.
  `--scope` selects the tree and `--yes` skips the confirmation prompt.
- `tt package add <name> [<constraint>]`, `tt package remove <name>` and
  `tt package update [<name>]`: edit `[dependencies]` in `app.manifest.toml`
  and re-resolve the lock. `add` takes `*` when no constraint is given, writes
  to `[dev_dependencies]` under `--dev`, and rewrites the constraint of a
  dependency that is already declared, reporting the previous one. The manifest
  is edited in place: comments, key order and the formatting of every untouched
  part of the file survive, and a declaration form that cannot be rewritten
  safely is refused by name rather than guessed at. `add` and `remove` hold
  every version the lock already pinned, so they never drag an unrelated
  dependency forward; `tt package update` is the only command that pulls fresh
  versions from the registry, and with a name it moves that one dependency and
  holds the rest.
- `tt new`: create a skeleton `app.manifest.toml` in the current directory —
  the format version, the package name, the Tarantool and tt requirements and
  an empty `[dependencies]` table for `tt package add` to write into. The name
  comes from `-n`, or from the directory when that is already a package name;
  a directory named anything else is refused with the name it would have to be,
  rather than being silently rewritten. Components and products are left as
  commented examples, since their contents depend on a layout only the author
  knows; until products are declared, the manifest has one implicit product,
  `default`, built from every component, so `tt package add` and
  `tt package build` work on the skeleton as written. An existing manifest is
  never overwritten: the command fails instead.
  This is not `tt create`, which lays out a whole application from a template.
- `tt package resolve`: rewrite `app.manifest.lock` from the manifest without
  building — the way to bring the lock back in step after editing
  `[dependencies]` by hand. Nothing is fetched into `.rocks/` and no component
  build backend runs. Every version the lock already holds is kept, exactly as
  `add` and `remove` keep them, so a hand edit to one dependency does not drag
  the others forward.
- `tt package deps`: print the dependencies the current manifest declares, per
  product plus the dev closure, each with the version the lock resolved it to
  and whether it was declared or pulled in behind a declaration. It reads the
  manifest and the lock and contacts no registry, so a lock that no longer
  matches the manifest is reported as stale rather than silently re-resolved,
  and the command works on a machine with no Tarantool installed. `-o` selects
  the format (table, json or yaml; the default is the table). With the table
  the lock state is logged to stderr, so a redirected table is the table
  alone. This is what the manifest declares — what is installed on
  disk is `tt package list`.
- `[dev_dependencies]` are now resolved and installed. They were parsed and
  validated but reached neither the lock nor `.rocks/`. The lock records them
  as a single `[[lock.dev_dependencies]]` closure, resolved against the picks
  the products just made so a rock needed by both lands in the tree once;
  `tt package build` and `tt package fetch` install them, and `tt package pack`
  keeps dev-only rocks out of the archive. A lock written before this change,
  against a manifest that declares dev dependencies, is reported stale so the
  closure is filled in on the next resolve.
- Configurable rock registries. `[platform].registries` in
  `app.manifest.toml` declares the ordered server list a project resolves
  against, the `TT_REGISTRIES` environment variable (comma-separated)
  overrides it, and `--registry <url|dir>` on `tt package build`, `fetch`,
  `pack`, `install`, `resolve`, `add`, `remove`, `update`, `search` and
  `download` overrides both. `tt package install` refetches the dependencies
  of a `--without-deps` archive from the flag or the environment list; the
  archive's own `[platform].registries` is not a layer there, its relative
  entries being written against another directory. The layers replace one
  another rather than merging: the list is ordered and resolution takes the
  first server that has a rock, so an appended server would change the
  answer instead of adding a fallback.
  With nothing configured the built-in defaults are used, and a dependency's
  own `registry` key still wins for that dependency. An entry is an HTTP(S)
  URL or a local directory; a relative path is taken relative to the manifest
  for the manifest's own list, and to the current directory otherwise.
- `tt registry list`: print the effective rock-server list in the order it is
  queried, each server with the layer it was configured in — the flag, the
  environment, the manifest or the built-in defaults. `-o` selects the format
  (table, json or yaml; the default is the table).
- `tt package search <term>`: find rocks whose name contains the term on the
  configured servers, reporting every version each server offers. Unlike
  resolution, which stops at the first server that has a rock, a search asks
  all of them. A term that matches nothing is not an error: the table form
  says so on stderr and writes nothing to stdout, and the machine forms print
  an empty list.
- `tt package download [<name>[@<version>]...]`: fetch rock files into
  `--dir` (the current directory by default) and write the LuaRocks
  `manifest` that indexes them, so the directory is itself a rock server —
  point `--registry` or `TT_REGISTRIES` at it and the project builds with no
  network at all. With no arguments the project's locked closure is mirrored
  at its exact versions: every product's dependencies and the dev closure,
  which needs a lock, so `tt package resolve` comes first. A dependency that
  does not come from a registry has no rock file to mirror and is skipped
  with a warning. Re-running overwrites and re-indexes, so a mirror can be
  extended in place. Each written path is printed to stdout.
- `-C <dir>` on `tt package` and its subcommands, `tt new` and `tt test`:
  work on the project in `<dir>` as if it were the current directory. A
  relative path resolves against the working directory, and a path that is
  not a usable directory is refused naming the flag, rather than surfacing
  later as a missing manifest. `tt run` does not take it: that command parses
  no flags of its own, since every argument is Tarantool's.
- Exit codes of the manifest commands (`tt package`, `tt registry`, `tt new`
  and `tt test`): 1 for what the user can fix - a bad manifest, a stale lock
  under `--locked`, a dependency that does not resolve, a malformed registry
  URL; 2 for the system the command ran on - a build backend that failed, a
  rock server that cannot be reached or does not answer in time, a filesystem
  that refuses an operation for want of permission or space; 3 for a
  multi-package install that partly succeeded. `tt help errors` describes
  them, and the root help lists it under a new HELP TOPICS section.
- `tt instance status`: add `--format` (`-o`) option to support JSON and YAML
  output formats for machine-readable output.
- `tt test`: build the package in the current directory and run its tests with
  luatest. Tests come from `test/`, or from `tests/` when there is no `test/`;
  a sub-path relative to the project narrows the run to one directory or one
  file and must exist. Everything after `--` is handed to luatest, and the exit
  code is luatest's own. luatest itself need not be declared: when
  `[dev_dependencies]` does not name it and the project tree does not already
  hold it, it is resolved as an implicit `*` requirement and installed —
  without being written to `app.manifest.toml` or `app.manifest.lock`, so
  running the tests never makes the lock stale. The interpreter is chosen the
  way `tt run` chooses it.
- `--log-format text|json`: a global flag that selects the format of the log
  tt writes to stderr. `json` prints one JSON object per record, with `time`,
  `level` and `msg` keys.
- `tt connect`: add the `\history [<count>]` command to display the last
  executed commands in the interactive console, 10 unless `<count>` says
  otherwise.
- `tt package pack`: carry the project's instance templates, `.templates/`,
  at the archive root in both packing modes, whatever `[package].include`
  says. Every template is checked first: each `.templates/<name>/` must hold
  `config.yaml`, `instances.yaml` or both; `instances.yaml` must be a valid
  instance description, and `config.yaml` is needed next to it unless the
  description has only `script` and `binary` records, while `config.yaml`
  alone runs its whole topology; the description must fit the topology of a
  `config.yaml` that holds the cluster config itself, as at the start of the
  instances, while one with `config.etcd` or `config.storage` is not read; a
  broken template, or a file directly under `.templates/`, fails the pack
  naming it. Hidden entries directly under
  `.templates/`, such as `.gitkeep`, are skipped. `.templates` joins the
  names tt reserves in the archive, so `include` and `license_files` entries
  may not land on it. `tt package install --scope project` lays the
  templates into the install root, and refuses an archive carrying templates
  when the root already has a `.templates/`; the `user` and `system` scopes
  lay them into the installed version.
- `tt instance start`, `stop`, `status`, `restart`, `kill`, `logs`,
  `logrotate` and `clean`: run external processes, the records of
  `instances.yaml` with `binary`, next to the Tarantool instances and under
  the same watchdog. The process runs `binary` with `args` in `workdir`, or
  else in its data directory `<root>/var/lib/<app>/<inst>/`, which the start
  creates, with `env` on top of the environment of `tt`; relative paths are
  resolved against the application directory, and a `binary` without a slash
  is looked up in `.rocks/bin/` of the application directory, where
  executable components put the programs they build, then in `PATH` of `tt`.
  `tt instance start` reports a binary it cannot run, naming both places it
  looked in, or a `workdir` that does not exist, before it starts anything;
  it builds nothing, and when the project's manifest has an executable
  component that builds the missing binary it says to run
  `tt package build`.
  The process leads a process group of its own, which every signal reaches, so
  that a wrapper stops with the program it runs. It stops with `stop_signal`,
  SIGTERM by default, whatever stopped the watchdog, and is killed with its
  group after `stop_timeout`, 30 seconds by default; `restart` applies as to a
  Tarantool instance. Its output goes to `<root>/var/log/<app>/<inst>/tt.log`,
  and its watchdog keeps `tt.pid` and `process.pid`, the pid of the process,
  in `<root>/var/run/<app>/<inst>/`. `tt instance status` shows the state of
  the process only. `tt instance logrotate` reopens `tt.log` and sends the
  process group the new `logrotate_signal` field of the record, if it has one;
  the field is refused in the records of Tarantool instances, which get SIGHUP
  as before. `tt instance clean` removes the log and the data directory, and
  `tt instance check` checks that the binary of the process is found.
  `tt connect`, `tt play`,
  `tt instance kill --dump` and `tt replicaset rebootstrap` refuse it as not a
  Tarantool instance; the application targets of `tt replicaset` and
  `tt cluster` leave external processes out of the instances of the
  application and refuse one named explicitly. Instances start in the order of
  `instances.yaml`, and none waits for another to be ready. A process whose
  watchdog was killed by something else than `tt instance kill` runs on in its
  group: `tt instance status` does not show it running and names it in an
  alert, `tt instance start` refuses to start a second one, and
  `tt instance stop` and `tt instance kill` stop it by `process.pid`.
- `tt service systemd generate | install | uninstall <app>`: make the systemd
  units that run the instances of an application installed in the system
  scope; the user scope and projects are refused as not supported. The
  template unit `<app>@.service` runs
  `<root>/bin/tt instance start --foreground --scope system <app>:%i`, or the
  `tt` that makes it, with a warning, when the scope has no `tt`, with
  `TT_SYSTEM_ROOT` set to the root of the scope, as the user and the group
  `--run-as <user>[:<group>]` names, `tarantool:tarantool` by default, after
  `network.target`. `tt` stops the instance itself, so the
  stop signal of systemd goes to `tt` alone (`KillMode=mixed`). The drop-in
  `<app>@<instance>.service.d/tt.conf` of every instance sets `Restart=` from
  its `restart` and `TimeoutStopSec=` from its `stop_timeout`, 30 seconds by
  default, plus 5 seconds, so that systemd kills nothing before `tt` does.
  `generate` prints the units, or writes them into `--unit-dir`. `install`
  writes them into `/etc/systemd/system`, or `--unit-dir`, records the
  instances they manage and `--run-as` in `<root>/etc/<app>/systemd.yaml`,
  keeps the recorded `--run-as` when the flag is not given, warns when the
  host has no such user or group, removes the
  drop-ins of instances gone from the description, and prints the
  `systemctl` commands to run rather than running them; it refuses a unit file
  it did not write and an instance that runs without a unit. `uninstall`
  removes the units and the record, from the record alone, exits with 0
  saying so when there is no record, and refuses while an instance runs under
  its unit or the record cannot be read. `tt instance start`, `stop`, `restart`,
  `kill` and `tt replicaset rebootstrap` refuse the instances the units
  manage, pointing at `systemctl`, but for the start the unit runs, which it
  names in `TT_SYSTEMD_UNIT`; `tt instance status` shows their units in a
  `UNIT` column and a `unit` field.
- A documentation site in `doc/`: get started, concepts, how-to and
  reference pages for tt 3, built with MkDocs, with the command reference
  rendered from the help of tt by `cli/cmd/clidoc` and `mage docs:build`
  failing on a broken link or a page the nav omits. The pages are drafts,
  `TODO(writers)` marks what is not written yet, and the site carries a
  preview banner and `noindex`. The preview is published to GitHub Pages.

### Changed

- tt takes the binary port of an instance from its config: the first unix
  socket of `iproto.listen`, unless the env of its record sets
  `TT_IPROTO_LISTEN`. `tt connect --binary`, `tt play` and the cleanup at stop
  find the socket the config puts elsewhere than the layout.
- An instance installed into the user or the system scope may have a
  relative path in its config that leads out of its version directory, such
  as `../../../var/lib/<app>/{{ instance_name }}` to the layout of the scope
  root; only one that leads into the version is refused.
- A signed install links `var/lib`, `var/run` and `var/log` of the version
  to `<root>/var/lib/<app>`, `<root>/var/run/<app>` and `<root>/var/log/<app>`.
  Tarantool Enterprise starts with an empty environment when it checks
  integrity, so the `TT_*_DEFAULT` variables tt passes the layout through do
  not reach it, and it puts the files of an instance where the defaults of
  Tarantool say, under the version; through the links they are in the layout
  of the root, and a config with no path runs checked as it runs unchecked.
  The data outlives an upgrade, and an uninstall removes the links, not the
  data. `tt instance start --integrity-check` makes the links a version
  lacks, when it may, and refuses a version with something else there; a
  signed package cannot have its own `var/`. A config may still name the
  paths itself, as the README shows.
- With the integrity checks on, the `env` of the record of a Tarantool
  instance, which does not reach Tarantool Enterprise, is refused by the pack
  of a signed package and by `tt instance start`, and so is a record that
  runs its script, whose launcher takes the script and the paths of the
  instance from the environment.
- `mage build` without `TT_CLI_BUILD_SSL`, or with `default`, builds with
  `CGO_ENABLED=0`: the default TLS is pure Go, so the binary is static and
  needs no C library; the OpenSSL builds still use cgo. `tt binary build tt`
  decides the same way.
- Integrity checks: an instance command checks each application at its own
  directory - the project, or the installed version - and at the
  directories of the runtimes it runs on, rather than at the working
  directory, and runs only what they sign: its tarantool (not one from
  `PATH`), the script of a record, the binary of an external process (looked
  up in `.rocks/bin/` only, not in `PATH`) and the tt of its watchdog. The
  pair of the host in `<root>/etc/<app>/` is not signed and is refused with
  the checks on.
- `github.com/tarantool/tt/sdk/integrity`: `Signer.Sign` signs the tree of a
  package (`SignOptions`) rather than a tt 2 environment, and no longer needs
  `tt.yaml`; `Signer.SignFiles` signs a runtime by the paths it is installed
  at; `Provider.VerifyTree` checks a whole tree before it is installed, and
  takes a symbolic link that leads nowhere for no file; and
  `InitializeIntegrityCheck` takes several roots.
- `InjectedCmds` of `github.com/tarantool/tt/v3/cli/cmd`, through which a
  build of tt replaced commands of tt with its own, is removed: a
  distribution adds its commands as tt modules and chooses its integrity
  provider with `core.WithIntegrity`.
- The instance commands read the cluster config of an application, a
  centralized one included, once per command rather than once per instance.
- `tt instance status`: collect instance statuses in parallel.
- `tt instance stop` and `tt instance restart`: interrupt all selected instance
  supervisors before waiting for them to exit, allowing instances to shut down
  in parallel.
- `tt instance logs --follow` / `tt tcm log --follow`: only complete lines
  are printed. A half-written line stays buffered until its newline arrives
  instead of being split into two records.
- `tt instance`: the commands that act on the instances of an application move
  under `tt instance`: `start`, `stop`, `restart`, `kill`, `status`, `logs`
  (was `tt log`), `logrotate`, `check`, `clean` and `connect`. The top-level
  `tt start`, `tt stop`, `tt restart`, `tt kill`, `tt status`, `tt log`,
  `tt logrotate`, `tt check` and `tt clean` are removed without aliases.
  `tt connect` stays as the facade of `tt instance connect`: the same command
  with the same flags. Every command of the group takes
  `--scope project|user|system` and `--template <name>`, and so do the
  commands of `tt replicaset`, `tt cluster show` and `publish`, `tt play` and
  `tt aeon connect`: an application target there is found, and its pair read,
  as the group finds and reads it, so an application of the user scope is
  reachable and the cluster commands act on the template the instances run
  from; a URI target ignores them. `tt backup start` and `finalize` take them
  for an `<APP>:<INSTANCE>` target as well. `tt cluster topology <APP>` and
  `tt backup plan <APP>` read the config of the pair of the application and
  take a relative unix socket of an instance against the application
  directory the instances run in, and
  `tt restore apply <APP>:<INSTANCE>` restores into the data directories tt
  starts the instance with, refusing one that runs. The watchdog of an
  instance runs as `tt instance start --watchdog`. `--foreground` replaces
  `-i` of `tt start`, for systemd, a container or a terminal: `tt` stays in
  the foreground while every instance runs under a watchdog of its own,
  `tt instance start --watchdog --foreground`, which does not restart it and
  leads a process group of its own with its own pid file, so that
  `tt instance stop`, `kill`, `logrotate` and `status` act on one instance
  from another terminal and Ctrl-C reaches an instance once; the output of the
  instances goes to their `tt.log` and to the standard output, prefixed with
  the instance when there are several; SIGINT, SIGTERM and SIGQUIT stop every
  instance as a stop of its watchdog does; an instance that ends does not stop
  the others, and `tt` writes with what code it exited; `tt` exits once all
  have ended, with 0 when they were stopped in time, a process killed by its
  stop signal included, with 137 when one had to be killed after its
  `stop_timeout`, and with the exit code of the first instance that ended on
  its own with another code otherwise; an instance that runs already is an
  error before anything starts. A command over several instances goes on after
  an instance it fails for, where `tt start` stopped at the first watchdog
  that did not start and `tt check` at the first file with an error, and exits
  with 3 when it failed for some of the instances, with 1 when it failed for
  all of them, and with the code of the error of the instance when it acted on
  one. `-f` is no longer the short form of follow, format or a confirmation in
  the group: `tt instance logs --follow` has no short form,
  `tt instance status -o` selects the format, and `tt instance kill` and
  `tt instance clean` take `--yes` (`-y`) where they took `-f`/`--force`.
  `stop`, `restart`, `kill` and `clean` ask for a confirmation on a terminal
  only: without a terminal on the standard input and without `--yes` they fail
  at once with code 1, pointing at `--yes`, and read no answer from the
  standard input; a no on the terminal is no failure. `--no-prompt` no longer
  confirms `tt instance stop`: `--yes` does. `tt instance clean` asks once for
  all its targets, removes nothing for an instance that never ran instead of
  failing it, and counts a running instance it leaves alone as failed; next
  to `<root>/var/lib/<app>/<instance>/` and `<root>/var/log/<app>/<instance>/`
  it removes the data directories the config of the instance moves elsewhere
  (`wal.dir`, `snapshot.dir`, `vinyl.dir`).
  Completion of a target offers the current project and the applications of
  the system scope, or of the scope `--scope` names, each followed by `:`, and
  then the instances of the pair of the application named; the usage, the
  completion and the errors spell a target `<APP>:<INSTANCE>` and `<APP>:*`,
  as do the usage and the errors of `tt replicaset`, `tt cluster show` and
  `publish` and `tt aeon connect`, which spelled it `<APP_NAME:INSTANCE_NAME>`,
  `app:instance` or `application_name:instance_name`.
  `tt instance status --details` names the tarantool every Tarantool instance
  starts on and where it comes from: the version the lock bundles or the
  highest one `[platform].tarantool` allows in the user and system scopes,
  the tarantool the project selects or the one on `PATH` in a project. The
  messages that suggest a command name the new one, as the follow-up message
  of `tt create` does.

- `tt cluster publish` asks for a confirmation before it writes a
  configuration, as `tt instance stop`, `restart`, `kill` and `clean` do, for
  an application, an instance and a URI alike: it used to replace a config
  without a word. The question names what is replaced where, the config file
  of the pair or the etcd or Tarantool config storage with its endpoint and
  prefix, and comes after the validation and the topology check, so a config
  that would be refused is refused without one; once written, the command
  says what it wrote where, without the credentials of a URI. `--force`
  skips the validation, not the confirmation. The confirmation is asked on a
  terminal only: without a terminal on the standard input the command fails
  with code 1, pointing at `--yes` (`-y`), and writes nothing, so a script
  that publishes has to pass `--yes`.

- `tt instance start`, `stop`, `status`, `restart`, `kill`, `logs`,
  `logrotate`, `check`, `clean` and `connect`, `tt connect`, `tt play`, the
  application targets of `tt replicaset` and `tt cluster`: the instance
  commands no longer use `tt.yaml`. An application is the project found from
  the current directory upward (`app.manifest.toml`,
  `.templates/<name>/instances.yaml` or `.templates/<name>/config.yaml`), or
  `<root>/apps/<app>` of the system scope; it is named by `[package].name` of
  its manifest or after the project directory. Its instances and cluster
  config come from the pair `.templates/default/{instances,config}.yaml`, or
  `<root>/etc/<app>/` for an installed application. The record `"*"` of
  `instances.yaml` stands for every instance of the topology of `config.yaml`
  that the description does not name, started in its place in the order of
  their names, as Tarantool instances with the `restart`, `stop_signal`,
  `stop_timeout` and `env` of `"*"` (`binary` and `script` are refused in it;
  unquoted, `*:` is a YAML alias, and the error says to quote it); a record
  naming one of them replaces `"*"` for it whole. The names of the other
  records are checked against the topology, and a `script` or `binary`
  record named as an instance of the topology is an error rather than a
  silent stand-in for it. A template of `config.yaml`
  alone is the description `"*": {}` and runs the whole cluster; the pair of
  a host, which says what runs on that host, needs its `instances.yaml`,
  `"*"` or not, and is incomplete without it. A
  description with only `script` and `binary` records needs no `config.yaml`
  and does not read one, while `tt cluster show` and `publish` refuse an
  application without it. `tt cluster publish` writes the
  config of an application of the user or the system scope into its pair of
  the host, `<root>/etc/<app>/config.yaml`, and refuses one that runs from a
  template of its installed version, which is never written to, pointing at
  `<root>/etc/<app>/` and at the URI of a config storage. It reads the pair
  with its config as far as the config can be read and without checking it
  against the topology, so a pair out of step or a `config.yaml` that does
  not parse is mended by publishing, and the first config goes into an
  empty storage, and refuses a config that drops a Tarantool instance the
  description names, or that names an instance of the cluster as a `script`
  or `binary` record, naming them, while the instances `"*"` stands for may
  be dropped; publishing to a config storage by its URI checks nothing, as
  before. Into a pair whose `config.yaml` points to a config storage with
  `config.etcd` or `config.storage`, it publishes into that storage, with the
  endpoints, the prefix, the credentials and the TLS settings of the
  reference, and leaves the file and its reference as they are. Tarantool takes
  `config.etcd` and `config.storage` in Enterprise Edition alone: with a
  tarantool of Community Edition, `tt instance start`, `restart`, before it
  stops anything, and `check` refuse a Tarantool instance of the cluster
  config whose config points to a storage, saying why, while tt itself
  reads the storage in either edition. `tt instance stop`,
  `kill`, `status`, `logrotate` and `logs`, the completion of a target and
  `tt replicaset status` read `config.yaml` and the config storage it names
  as far as they can, as they did with `tt.yaml`: they find the instances by
  `instances.yaml` and their pid files, and `"*"` stands for the instances
  with a directory in `<root>/var/run/<app>/`, those that run or have run
  there, when the config cannot be read, so a broken config or an etcd that is
  down does not keep them from the running instances, which then get the
  paths of the layout, after the wait for the storage; a config that can be
  read still moves the console socket and the other paths it sets, and
  `"*"` then stands as well for the instances the topology lacks whose
  directory there holds the pid file `tt.pid`, so an instance dropped from
  the topology while it runs is still listed, stopped and looked at, with
  the fields of `"*"` and the paths of the layout, until it stops. Data,
  logs, pid files and sockets go to
  `<root>/var/{lib,log,run}/<app>/<instance>/`, where `<root>` is `.tarantool`
  in a project. Targets are `<APP>:<INSTANCE>`, `<APP>:*` and
  comma-separated lists of them, or none for every instance of the current
  project; a bare `<APP>` is refused with a hint. The restart policy is the
  `restart` field of the instance record: a restart after a crash stays on the
  version the instance started from and re-reads the pair, while
  `tt instance restart` takes the active version, and checks every target as
  `tt instance start` does, its pair, tarantool and layout, before it stops
  any: a target that cannot start fails the command with code 1, naming it,
  and nothing is stopped. `tt instance check` checks the `app.file` of each
  instance. A record with `script` is a Tarantool
  instance configured by its own Lua script, as `init.lua` and
  `<instance>.init.lua` of tt2 were: `tarantool` runs the script, relative to
  the application directory, in the application directory, and `box.cfg` takes
  the data directory and the binary port of the layout from `TT_WAL_DIR`,
  `TT_MEMTX_DIR`, `TT_VINYL_DIR` and `TT_LISTEN` for the options the script
  does not pass. The console socket and `tt.log` are those of any instance;
  `env` of the record may move the data with the same variables, relative
  paths there being refused in the `user` and `system` scopes. `TARANTOOL_CFG`
  is no longer set. `tt instance check` checks the script. `tt cluster show`
  and `publish` refuse such an instance, and the application targets of
  `tt replicaset` leave it out next to the instances of the cluster config; an
  application of such instances alone keeps them, and `tt replicaset` chooses
  the custom orchestrator for it without `--custom`. `<name>.lua`, `init.lua`
  and `<instance>.init.lua` applications next to `tt.yaml` are not recognized
  any more: a pair with a `script` record runs them.

- `tt binary install tarantool [version]`: install prebuilt Community release
  binaries and matching headers from RWS by default on Linux amd64/arm64 with
  glibc, activating the installed version in the selected scope. Omitting the
  version selects the latest stable release; `X` and `X.Y` select the latest
  matching stable release, and `X.Y.Z` selects a specific release.
  Build from source automatically when the platform or matching packages are
  unavailable. Use `--source-build` to always compile Community releases.
  Git commits, `master`, pull requests, `--local-repo`, `--dynamic`, and
  `--use-docker` also select source builds.
  Installation details about copying files, replacing installations, and
  updating active links are now shown only with `--verbose` (`-V`).
- `tt binary uninstall`: remove versions only from the selected
  `--scope project` (the default), `user`, or `system`, using the same installation
  paths as install. Version completion and automatic selection of a replacement
  after removing the active version use only that scope. Unlinking a local
  Tarantool build preserves its source files. Installation paths no longer
  depend on `env.bin_dir` or `env.inc_dir` in `tt.yaml`.
- `tt binary switch`: select installed versions only in the chosen
  `--scope project` (the default), `user`, or `system`, without falling back
  to other scopes. Switching CE or EE updates both the active executable and
  headers in that scope. Installation paths no longer depend on
  `env.bin_dir` or `env.inc_dir` in `tt.yaml`.
- `tt binary list`: show installations only in the selected `--scope project`
  (the default), `user`, or `system`. Project scope is `.tarantool/` in the
  project directory, as for `tt binary install`, without falling back to
  other scopes. Installation paths no longer depend on `env.bin_dir` in
  `tt.yaml`.
- `tt binary search`: show `[installed]` and `[active]` labels for the selected
  scope only. Scope does not affect the available versions returned by remote
  sources or the local repository.
- `tt binary install` and `tt binary search`: use `--local-dir <dir>` instead
  of `--local-repo` for EE/TCM/SDK archives. The directory contains
  `tarantool-enterprise-sdk-*.tar.gz` or `tcm-*.tar.gz` archives directly.
  For `tt` and `tarantool`, `--local-repo <dir>` expects Git source repositories
  in `<dir>/tt` or `<dir>/tarantool`. Help describes each product's input format.
  Source flags belong to product commands and must follow the product name.
- `tt binary search`: require an explicit local source directory instead of
  reading `repo.distfiles` from `tt.yaml`. Relative paths are resolved from
  the current directory.
- `tt binary install`: no longer require `tt.yaml` for EE, TCM, or SDK. The
  `--local-repo <dir>` and `--local-dir <dir>` flags take the source directory
  instead of reading `repo.distfiles`; relative paths are resolved from the
  current directory.
  Docker builds pass the directory through the flag without generating a
  `tt.yaml` configuration.
- `tt binary install`: keep each installed version under
  `<scope>/versions/<product>/<product>_<version>/`, with the executable directly
  in that directory and Tarantool headers in `include/tarantool/`. Active executable
  links are in `<scope>/bin/` and Tarantool headers selected by
  `<scope>/include/tarantool`. CE and EE keep separate version directories and
  share the active Tarantool links. Add `<scope>/bin` to `PATH` to use the
  selected executables.
  Reinstalling with `--reinstall` replaces only the selected version.
- `tt binary install tarantool-sdk [version]` (aliases: `sdk`, `SDK`) now installs
  and activates Tarantool Enterprise, tt Enterprise, TCM, and headers in the selected
  scope. This replaces downloading
  an archive to `--destination`; SDK archives can be installed from Customer
  Zone or a local directory with `--local-dir`.
  SDK removal preserves independently selected versions and tries to select
  replacements for removed active components. Unusable candidates are skipped;
  a failed replacement warns without failing removal. TCM replacements are
  compared by TCM's own version.
- `tt binary install tt <version>ee`: install tt Enterprise from the same SDK
  archive as Tarantool Enterprise. `tt-ee` has separate version directories and supports
  search, list, switch, and uninstall, sharing `bin/tt` with ordinary tt.
  Removing an active tt-ee version can select a remaining tt-ee or ordinary tt;
  comparisons use the executable's own version rather than its SDK bundle version.
- `tt binary install`: the first successful project installation of any product
  creates `.env/activate.sh` and `.env/deactivate.sh` in the project directory,
  preserving existing scripts.
  Activation sets the project directory, binary search path, and Tarantool header
  prefix and enables tt completion for Bash and for Zsh with `compinit` loaded;
  deactivation restores the previous shell environment. User and system
  scopes do not create these scripts.
- `tt instance start`: a failed periodic integrity check
  (`--integrity-check-period`) stops the instance for good. The watchdog kills
  it and exits, whatever `restart_on_failure` says; starting it again is up to
  an administrator. Before, an instance with `restart_on_failure: true` was
  restarted over the files that had failed the check.
- `tt tcm start --watchdog` runs TCM under the watchdog `tt instance start`
  uses:
  - `tt tcm stop` stops TCM with SIGTERM and kills its process group if it
    still runs 30 seconds later. Before, the watchdog waited for TCM without
    a limit.
  - SIGHUP and SIGQUIT sent to the watchdog stop TCM as SIGINT and SIGTERM
    do. Before, they killed the watchdog and left TCM running without it.
  - The watchdog removes `watchdog.pid` and `tcm.pid` when it exits.
  - With `--integrity-check-period`, the integrity of the environment is
    checked periodically while TCM runs, and a failed check stops TCM for
    good. With `--integrity-check` and no period, the period is one day, as
    for `tt instance start`.
- `tt tcm status` finds TCM the way `tt tcm stop` does: through
  `watchdog.pid` first, and reports TCM as `RUNNING` while the watchdog runs,
  also while it waits to restart TCM; through `tcm.pid` otherwise. With
  neither file it reports `NOT RUNNING` and exits with 0. Before, it read
  `tcm.pid` only, and failed with `path does not exist` without it.
- `tt instance stop`, `tt instance kill --dump`, `tt tcm stop` and
  `tt daemon stop` wait 35 seconds for the process to exit, longer than the 30
  seconds a watchdog gives its child before it kills it. Before, they gave up
  after 30 seconds and reported a failure while the watchdog was completing
  the stop.
- tt logs through `log/slog`. The text log keeps its look with two changes:
  a warning is marked `⚠` instead of `•`, and a message is no longer padded
  with trailing spaces. A debug line is marked `·`, the continuation lines of
  a multi-line message are indented to the message, and colour is used only
  when stderr is a terminal and `NO_COLOR` is not set.
- The spinner shown while a build step runs is drawn on stderr, and only when
  stderr is a terminal: output captured from stdout no longer carries spinner
  frames and carriage returns. It is not shown with `--log-format json` or
  `TERM=dumb`, and log lines printed while it spins stay whole.
- `tt package deps|list|search` and `tt registry list` print a table by
  default also when stdout is not a terminal; use `-o yaml` or `-o json` in
  scripts.
- A failure of the system a command ran on exits 2 from every command, not
  only from the manifest commands: a server that cannot be reached or does
  not answer in time, a host name that does not resolve, a filesystem that
  refuses an operation for want of permission or space. `tt connect` to a
  port nothing listens on exits 2 where it exited 1. Everything else that
  exited 1 still does; `tt help errors` describes the codes for all commands.
- Credentials are masked as `[REDACTED]` in every log record: the userinfo of
  URIs such as `admin:secret@host:3301` or `https://token@host`, in the
  message and in attributes, in both log formats.
- The Go module path is now `github.com/tarantool/tt/v3`, so the v3 release
  tags can be consumed with `go get`. Code importing tt packages must switch
  to the `/v3` path.
- The separate Go modules `lib/cluster`, `lib/connect`, `lib/dial` and
  `lib/integrity` moved to `sdk/` as `github.com/tarantool/tt/sdk/cluster`,
  `github.com/tarantool/tt/sdk/connect`, `github.com/tarantool/tt/sdk/dial`
  and `github.com/tarantool/tt/sdk/integrity`. Their API is alpha and may
  change incompatibly.
- Integrity checks: the root tt hands the integrity provider is the project
  directory, found from the current directory upward, or the current
  directory outside a project, instead of the directory of `tt.yaml`; a
  project that cannot be looked for fails the command while a public key
  enables the checks.
- Updated Go client dependencies to `go-tarantool/v3`, `go-config/v2`,
  `go-storage/v2`, and `go-tlsdialer/v2`.
- TLS build modes are now selected through `TT_CLI_BUILD_SSL`: leave it unset or
  set it to `default` for pure-Go `gostls`, use `openssl` for dynamically linked
  OpenSSL, or `openssl_static` for OpenSSL and a statically linked binary. The
  static mode requires OpenSSL static libraries at build time. The former `no`,
  `shared`, and `static` values are no longer accepted.
- TLS in pure Go, the default build, connects as the OpenSSL builds do
  (`go-tlsdialer/v2` v2.1.0): without a CA file the chain of the server is not
  checked, its name still is, falling back to the common name as OpenSSL
  does; a private key in the traditional encrypted PEM of OpenSSL, an EC key
  and the other PKCS #8 forms OpenSSL loads are taken; the lines of a
  password file are trimmed; and a server that refuses the client is
  reported by its alert, `remote error: tls: handshake failure`, rather than
  `expected ChangeCipherSpec, got content type 21`.
- A rock installs from the file the rock server holds for it (`go-luarocks`
  e4750d3): a `.all.rock` or a `.rock` built for the host is deployed as
  built, a `.src.rock` is built from the sources it carries, and only a bare
  rockspec sends the build to its source. `tt package build`, `fetch` and
  `install` no longer clone every dependency from its repository, and a
  directory `tt package download` wrote builds a project with no network for
  every rock it holds as a `.rock` or `.src.rock`. A command fetches the
  manifest of a rock server once rather than once per rock, keeps its
  connections alive, honours `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY`, and
  a failed LuaRocks command reports the error LuaRocks printed rather than
  only its exit code.
- The multi-application layout of a tt environment, `env.instances_enabled`
  of `tt.yaml`, is no longer supported.
- `tt create` needs no `tt.yaml`: it creates the application directory in
  the current directory, or under `--dst`, and no longer creates a symlink in
  `instances.enabled`. A template of your own is given by its path, a
  directory or a `.tgz`/`.tar.gz` archive (`tt create ./templates/basic`),
  instead of being looked up in the `templates` paths of `tt.yaml`; a name
  without a slash is a built-in template. The `rundir` template variable,
  which came from `app.run_dir` of `tt.yaml`, is gone. The built-in templates
  create a project that starts as it is: the pair it runs from,
  `instances.yaml` and `config.yaml`, is in `.templates/default/` rather than
  next to the code of the application, and there is no `tt.yaml`;
  `single_instance` names the files `.yaml` rather than `.yml`.
  `instances.yaml` holds `"*": {}`, every instance of the topology of
  `config.yaml` in the order of their names, rather than a list of the names
  of the topology, with a comment on giving the instances settings such as
  `restart` and on adding an external process.
- `tt create` refuses an application name that the template turns into a
  `[package].name` of `app.manifest.toml` that is not a package name
  (lowercase letters, digits and dashes, starting with a letter), and creates
  nothing. `vshard_cluster` replaces `_` in `--name` with `-`, so
  `--name my_app` is a project called `my-app`, while `--name My_App` is
  refused. Templates without a manifest take any name, as before.
- The `vshard_cluster` template depends on vshard 1.0.0 instead of 0.1.25,
  which no longer builds with CMake 4.
- `tt enable` and `tt instances` commands removed.
- `tt.yaml` is not read by any command: tt no longer looks for it from the
  current directory upward, nor at `/etc/tarantool/tt.yaml`. The `-S`
  (`--system`), `-L` (`--local`) and `-c` (`--cfg`) flags and the
  `TT_CLI_CFG` and `TT_SYSTEM_CONFIG_DIR` variables, which chose a `tt.yaml`,
  are removed, and so is the `-c` (`--config`) flag of `tt backup start` and
  `tt backup finalize`, which named the `tt.yaml` to resolve an
  `<APP>:<INSTANCE>` target with. tt no longer runs the `tt` of `bin_dir` in
  place of itself;
  `source .env/activate.sh`, which `tt binary install` creates in a project,
  puts the project's `tt` on `PATH` instead, and the `-s` (`--self`) flag,
  which kept tt from doing so, is removed too. When tt asks another `tt` for
  its version, it still passes `--self` first, so that an older `tt` does
  not answer for the `tt` of its `bin_dir`, and asks again without it only
  when that `tt` knows no such flag. The `tarantool` and `tcm` the commands
  run are the project's `.tarantool/bin/tarantool` and `.tarantool/bin/tcm`,
  which `tt binary install` and `switch` set, and otherwise the first on
  `PATH`; `tt rocks` and the `tt package` builds take the headers of a
  project `tarantool` from `.tarantool/include/tarantool`. The project is
  found from the current directory upward, as the instance commands find it.
- The deb and rpm packages no longer install `/etc/tarantool/tt.yaml`, nor
  the system tt environment it described: the `sys_env` directories under
  `/var/lib/tarantool`, `/var/run/tarantool` and `/var/log/tarantool`, and
  `/etc/logrotate.d/tt.conf`, which ran `tt -S logrotate` on their logs.
  Upgrading a deb package leaves the old configuration files in place until
  the package is purged.
- `tt cfg`, `tt cfg dump` and `tt env` commands removed along with
  `tt.yaml`: there is no tt environment left to print or to put on `PATH`.
  `source .env/activate.sh`, which `tt binary install` creates in a project,
  puts the binaries of the project on `PATH` instead of `. <(tt env)`.
- `tt rocks` queries the rock servers of `tt registry`: `TT_REGISTRIES`, or
  `[platform].registries` of `app.manifest.toml` in the current directory,
  replace the servers LuaRocks queries by default, as they replace the
  defaults of `tt package`; without either LuaRocks keeps its own. `repo.rocks`
  of `tt.yaml`, which added a server LuaRocks queried first, is not read any
  more; `TT_CLI_REPO_ROCKS` still adds one.
- `tt run` now runs the package in the current directory rather than an
  instance of a tt environment. The directory must hold `app.manifest.toml`; no
  `tt.yaml` and no tt environment are needed, and none is looked for. The
  interpreter is chosen by the rule the instance commands follow for a project:
  the one `.tarantool/bin/tarantool` in the directory selects (set by
  `tt binary install`/`switch`, and by a with-deps `tt package install` to the
  bundled runtime when the project selects none), and the first `tarantool` on
  `PATH` otherwise, with `TT_USE_SYSTEM_TARANTOOL=1` forcing `PATH` either
  way; `bin_dir` of `tt.yaml` plays no part. An installed version of an
  application (`<root>/versions/<app>/<app>_<ver>` of the user or system
  scope, or its `<root>/apps/<app>` link) is no project: it runs on the
  tarantool its lock names in that scope, never on `PATH`. `tt test` and the
  Tarantool modules get through the SDK follow the same rule. Arguments still reach
  Tarantool untouched,
  `--` included, and tt still replaces itself with the interpreter, so signals
  and the exit code are Tarantool's own.
- `tt init`, `tt pack`, and `tt build` commands removed. Use
  `tt package build` and `tt package pack` for manifest-based applications.
- `tt package list`: the table's `KIND` column is now `ORIGIN`. `kind` names
  what a component is (`library` or `binary`); what this column reports is
  where a package came from — the project itself or an installed archive.
- `tt instance status`: remove the `--pretty` option; use
  `--format pretty-table`.
- tarantoolctl layout is no longer supported.
- `tt create`: cartridge support removed.
- tarantoolctl support has been completely removed.
- Removed support for Tarantool 1.10 and 2.x. Only Tarantool 3.x is supported.
- `tt binary search` and `tt binary install`: Tarantool Enterprise and the
  Enterprise SDK below 3 are no longer listed or installed, as Community
  Edition already is not. The standalone Enterprise names `gc64-<version>` and
  `nogc64-<version>` of 2.x are gone: every version is installed without the GC
  prefix, such as `3.8.1`. Enterprise 2.x installed earlier is still listed by
  `tt binary list` and is switched to or removed by `tt binary switch` and
  `tt binary uninstall` under its installed name, such as `gc64-2.11.1`.
- `lib/cluster`: removed `EnvCollector` and the generated `ConfigEnvPaths`;
  `cli/cluster` now loads config files and environment variables via upstream
  go-config.
- `tt cluster show --validate` and `tt cluster publish` now validate against the embedded
  Tarantool JSON Schema instead of the in-tree enumerated path validator. The new validator
  is stricter (rejects unknown top-level / scope properties) and produces error messages in
  the upstream `<path> [code] <message>` format.
- `tt rocks` now runs on the pure-Go go-luarocks engine
  (`github.com/tarantool/go-luarocks`) instead of the bundled LuaRocks git submodule.
  Behavior is unchanged; the `cli/rocks/third_party/luarocks` submodule is removed.
- The `tt package` dependency pipeline (resolve, fetch, build) now runs on the
  pure-Go rock engine end to end instead of dispatching installs through the
  embedded Lua interpreter. `tt rocks` keeps the Lua engine, which is what
  serves the full LuaRocks command line.
- A rock server may now be a local directory: any entry that is a filesystem
  path or a `file://` URL — in a dependency's `registry` key or in the server
  list — is read off disk, so a directory holding a LuaRocks `manifest` works
  offline exactly as an `https://` server does.
- `tt aeon connect` is a module built on the tt SDK. `APP:INSTANCE` and
  `PATH INSTANCE` read the cluster configuration the way `tt cluster show`
  does, with the `TT_*` environment and the etcd or Tarantool config storage
  the file names; `--scope` and `--template` find the application of
  `APP:INSTANCE` as the instance commands find it, and the SDK gives a module
  the same flags (`sdk.AddAppFlags`, `sdk.ClusterSource.WithLookup`).
  `URI INSTANCE` accepts a storage URI without credentials,
  taking them from `-u`/`-p`, and a storage that cannot be read is reported
  instead of ending in a failed connection to an empty address. The SSL files
  the `--ssl*` flags name take precedence over the advertise parameters in
  every form. An external module named `aeon` replaces the command unless
  `-I` is given.
- External modules are found only in the directories listed in
  `TT_CLI_MODULES_PATH`, separated by colons. tt no longer reads module
  directories from `modules.directory` in `tt.yaml`, nor searches the default
  `modules` directory next to it. This breaks setups that keep external
  modules in the tt environment, next to `tt.yaml` or in a directory it names:
  those modules are not found until their directories are listed in
  `TT_CLI_MODULES_PATH`, and a command such a module replaced, `tt version`
  for one, runs tt's own implementation again. A relative directory in
  `TT_CLI_MODULES_PATH` is taken from the working directory, not from the tt
  environment as `modules.directory` was.
- An external module named like a top-level command replaces it whatever
  built the command, aliases included: with a `replicaset` module, `tt rs`
  runs the module. `-I` keeps every command of tt, its help included. The
  replacement is silent, as for tt's own commands before; `-V` logs it. A
  module named like another command's alias, such as `rs`, is ignored with a
  warning.
- `tt modules`, `tt help`, `tt completion` and `tt version` cannot be replaced
  by an external module: a module named so is ignored with a warning and is
  listed neither in the help nor by `tt modules list`. A module named `modules`
  no longer stops tt from running.
- The root help and the shell completion describe the command of an external
  module with the module's one-line help, as EXTERNAL COMMANDS does: a command
  a module adds had no description, and a command a module replaces kept the
  description of tt's own. tt takes only the first line of a module's `help`,
  in these lists and in `tt modules list`: a `help` of several lines broke the
  lists, and the module's own `--help` is where a longer text goes.
- An external module named like a group of commands, such as `cluster`, takes
  over the whole group: every `tt cluster ...` command line runs the module
  with the arguments that follow `cluster`. The subcommands of the group used
  to stay tt's own.
- tt reads the files of an external module through its integrity checks: the
  manifest, and the executable every time it runs it - for a command line, as
  before, and also for its `--help` and, for a module without a manifest, for
  its description. A module whose manifest or description the checks refuse is
  ignored with a warning; a run they refuse fails with the error, and a help
  they refuse prints the error instead of the module's help.

### Fixed

- `tt instance` commands judge the pid file of an instance by whether its
  watchdog holds it, as it does for its whole life, rather than by whether
  the pid in it names a live process. A pid file left by a watchdog killed
  with SIGKILL, crashed or gone with a reboot failed `tt instance stop` and
  `tt instance kill` with "probing with signal 0: no such process" and kept
  `tt instance clean` from the instance; once its pid was reused by an
  unrelated process, `tt instance status` showed the instance running,
  `tt instance start` said it ran already, and stop, kill and logrotate
  signalled that process, kill its whole process group. Such an instance is
  not running now: status shows `ERROR. The process is dead`, stop, kill,
  clean and start remove the stale pid file and the sockets left with it,
  and nothing is signalled. `tt instance kill` of an instance that does not
  run succeeds, as stop does, and `kill --dump` refuses it as not running.
  `tt package uninstall` and `tt package install --force` no longer refuse
  an application whose stale pid file names a live process.
- `tt binary install tarantool --use-docker` on Linux arm64 failed with
  `cannot start cmake: exec format error`: the build image downloaded CMake
  for x86_64 whatever the host. It takes the archive for the architecture of
  the image.
- `tt cluster publish` and `tt cluster show --validate` refused a valid cluster
  config of Tarantool 3 whose replicaset sets `leader`, or `bootstrap_leader`,
  with "Additional properties 'leader' do not match the schema": the config of
  each instance, folded from every level, was checked against a schema
  that has no place for keys of the replicaset. They are accepted on the
  replicaset, as Tarantool accepts them, and still refused globally, in a
  group and in an instance, where Tarantool refuses them too.
- `tt connect` and the commands that take a URI like it (`tt play`,
  `tt replicaset`) recognise a tcp address with a query, `host:port?k=v`,
  `tcp://host:port?k=v` and `user:password@host:port?k=v`, and the
  `unix/:path` form of a socket. Before, such a string was read as
  `<APP>:<INSTANCE>` and refused with `"..." cannot be an instance name`,
  quoting the password. `tt connect` takes `ssl_key_file`, `ssl_cert_file`,
  `ssl_ca_file`, `ssl_ciphers`, `ssl_password` and `ssl_password_file` from
  the query, as it takes them from the flags of the same names, and
  `transport`, and refuses any other parameter. `transport=ssl` makes the
  connection a TLS one with no other setting, `transport=plain` refuses
  every TLS setting, of the query and of the flags, and with no `transport`
  the connection is a TLS one if a TLS setting is given. No error of a
  target or a URI quotes its password any more: those of `tt connect`,
  `tt play`, `tt instance` and the other commands that take targets,
  `tt replicaset`, `tt cluster` and the TCS endpoints of a cluster config
  hide the credentials of what the user typed.
- `tt rocks` ran Lua files of the directory it was run in: a
  `luarocks/fs/linux.lua`, `lfs.lua` or `luarocks/cmd/external/<name>.lua`
  in the current directory, in a directory `LUA_PATH` names or in the
  committed `.rocks` of a project was executed by a plain `tt rocks list`,
  and a LuaRocks installed under `/usr/local` broke `tt rocks install`
  (#847). The modules LuaRocks looks for on its own are no longer searched
  on disk, and an external command loads only when it is run by name;
  `tt rocks path` prints the same paths as before.
- A `TT_*` environment variable whose config option is not a string was
  read as a string, while Tarantool reads it as the type of the option:
  with `TT_CONFIG_ETCD_ENDPOINTS=http://127.0.0.1:2379` tt found no etcd and
  silently read only the config file, though the instances took their
  config from etcd, and `tt cluster show --validate` refused
  `TT_IPROTO_LISTEN='[{"uri": "127.0.0.1:3301"}]'` as a string where an
  array is expected (#731, #657). tt reads such a variable as Tarantool
  does: a list as JSON or comma-separated, a map as JSON or `k=v,k2=v2`, a
  number, a boolean; a value that cannot be read so stays a string, and
  validation reports it.
- A path the cluster config of an instance sets with `{{ replicaset_name }}`
  or `{{ group_name }}` in it failed the instance commands with "missing
  vars": tt substitutes them as Tarantool does, as it did
  `{{ instance_name }}`, and in every key it reads, `app.file` and the paths
  it checks at start among them.
- The RSA integrity provider takes a private key in PKCS #8, what `openssl
  genrsa` of OpenSSL 3 writes unless told `-traditional`, as well as in
  PKCS #1, and a public key in PKCS #1 as well as in PKIX. A key of another
  algorithm is refused as not an RSA key.
- Signed configurations in etcd and Tarantool config storage keep the keys tt
  2 and Tarantool Enterprise Edition use: `<prefix>/hashes/sha256/<key>` and
  `<prefix>/sig/<key>` next to `<prefix>/config/<key>`. tt 3 wrote and looked
  for `<prefix>/hashes/sha256/config/<key>` and `<prefix>/sig/rsapss/config/<key>`
  instead, so it could not read a configuration tt 2 had published with
  `--with-integrity-check`, and what it published itself was not where the
  instances look for it.
- The modules of a distribution that connect to a Tarantool config storage
  through go-storage reach it over TLS in every build: in pure Go by default,
  through OpenSSL with `TT_CLI_BUILD_SSL=openssl` or `openssl_static`.
  go-storage refused TLS to a config storage unless built with
  `go_storage_ssl`, which no build of tt 3 set. tt itself connects to one
  through `sdk/dial` and was not affected.
- `tt binary install`: recognize boolean flags such as `-f` and `--reinstall`
  before the product name when `--no-prompt` is set, instead of mistaking the
  product for a flag value and rejecting its options.
- `tt binary install tarantool --source-build --dynamic`: generate distribution
  artifacts before installation, fixing Tarantool 3.9 builds that failed on
  missing Lua annotation files.
- `tt cluster`: honor `https://` when connecting to etcd and Tarantool Config
  Storage, enabling TLS even without explicit `ssl_*` URL parameters. Preserve
  HTTPS for configured etcd endpoints passed to go-storage.
- `tt instance status`: include replication errors in instance status alerts.
- `tt instance logs --follow`: possible line loss/duplication on rename,
  hanging after a watched log directory is removed, and lines written just as
  the file was read to the end not showing up until the next write.
- `tt instance logs --follow` / `tt tcm log --follow`: a line could be
  delivered twice right after a log rotation, and the follow could stall,
  never picking up the rotated file (go-tail v1.4.15).
- `tt binary install`: change active executable and header links only after
  preparing all installed files, scope directories, and project environment
  scripts. This also applies to existing installations, SDKs, and `--from-build`.
- `tt binary install tarantool-ee`: reject bundles without Tarantool headers
  before replacing an installed version, and refuse to activate an incomplete
  installation. Installing TCM no longer creates unused header directories.
- `tt instance start`, `restart` and `tt run` refuse a `tarantool` without
  execute permission, the one a project selects in `.tarantool/bin/` or the
  one an installed application runs on under `<root>/versions/`, before
  they start anything. Before, `tt instance start` reported the instance
  started, and only its `tt.log` told that the watchdog could not run it.
- `tt package install --scope user|system` lays the version directory out
  with mode 0755, as every other directory of the installation. Before, it
  was 0700, and the instances of an application root installed into the
  system scope could not run under the units of `tt service systemd`, which
  run as `tarantool`: tt failed to read the application manifest.
- `tt package pack` no longer warns that it bundles "a prerelease build" when
  the runtime it bundles is a build of a release tag, such as tarantool
  `3.8.1-0-ge643f88a5e0c`, which the lock records as `3.8.1`. A build past
  its tag, or of an `-rc` or `-beta` tag, is still warned about.
- A second `tt tcm start --watchdog` in a directory where one runs is refused
  before it starts anything. Before, it started a second TCM and stopped it
  again once it found the pid file taken.
- `tt tcm start` without `--watchdog`, refused because `tcm.pid` names a
  running TCM, no longer leaves the TCM it started running.
- `tt instance stop` sent while the watchdog waits to restart a failed
  instance stops the watchdog. Before, the signal was lost: the instance was
  restarted, and `tt instance stop` gave up after 30 seconds.
- Two `tt instance start` of one instance at the same time no longer start two
  watchdogs. Every tt pid file is now owned through a lock, so of any number of
  processes starting at once exactly one takes the file, and a stale file is
  taken over under that lock instead of being removed and created again.
- A second `tt instance start` of a running instance no longer removes the pid
  file and the sockets of the watchdog that runs it.
- `tt instance kill` no longer removes the pid file and the sockets of a
  watchdog that started after the one it killed: it removes them only while
  the pid file still names the killed watchdog.
- Signals sent to an instance while its watchdog stops it are handled at once
  instead of after the stop, which could take 30 seconds.
- Table formatter: fix a potential panic when the scalar encoder receives a
  `float32` value. Format it with 32-bit precision while preserving the existing
  `float64` formatting.
- `tt package`: dependency resolution prefers released versions over `scm` and
  `dev`. LuaRocks orders a branch above every number, so an ordinary constraint
  like `>=3.0.0` used to select the development branch and pin the lock to code
  that changes underneath it. A branch is chosen only when the constraint names
  one (`==scm`) or when the rock has no released version at all, and that case
  is now reported.
- `tt package build`: a stale lock is re-resolved holding every version it
  already recorded, so a build no longer pulls newer releases from the
  registry behind the user's back. `tt package update` remains the way to move
  dependencies forward. `--locked` on a stale lock now names `tt package
  resolve` in the error instead of only reporting the staleness.
- `tt package`: a dependency declared as `*` — which is what `tt package add`
  writes when no version is given — now resolves to whatever the registry
  serves instead of failing with `cannot parse constraint "*"`. A constraint
  the resolver cannot act on is also refused before the manifest is edited, so
  a rejected `tt package add` no longer leaves a declaration behind with the
  lock out of step.
- `tt`: return non-zero exit code on unknown command.
- `tt run`: report `tarantool executable is not found` instead of a raw
  `open "": no such file or directory` error when Tarantool is missing.
- `tt help <module>` prints an external module's help to stdout, where
  `tt <module> --help` and tt's own help print; it went to stderr.
- Shell completion of the first word after `tt` no longer offers
  `tt <module>` next to the name of every external module, which showed up
  at `tt <TAB>` and after a `t`, and bash and zsh no longer fall back to file
  names there when no command matches: only commands are offered.
- `tt instance clean`: show the files it is going to remove, by instance and
  directory, before asking for confirmation, and every one of them with `-V`
  (`--verbose`). With nothing to remove it asks nothing, and with `--yes` it
  shows nothing.

## [2.11.5] - 2026-03-19

The release includes fixes identified by CVE linters.

## [2.11.4] - 2026-03-04

The auxiliary release just to keep version matching with `tt-ee`
(no functional changes in `tt`).

## [2.11.3] - 2026-02-25

The release updates the dependencies and fixes discovering of the available
versions with `tt search`.

### Fixed

- `tt search`: fix unknown dev tags parsing.

## [2.11.2] - 2026-02-19

The release includes minor fixes identified by Svacer and CVE linters.

## [2.11.1] - 2026-01-19

The release allows `--cartridge-compat` flag for the `tt pack deb|rpm` commands.
Also it includes several fixes for the `tt install` and `tt pack` commands and
docker container used by these commands is upgraded to Ubuntu 20.04.

### Added

- `pack`: if the `--cartridge-compat` flag is set `pack deb` and `pack rpm`
  commands add files with application and tarantool versions to the package.

### Changed

- Container that is used to build tarantool when `--use-docker` is specified with
  `tt install` or `tt pack` command is upgraded to Ubuntu 20.04.

### Fixed

- `tt coredump`: adjust Tarantool GDB-extention to avoid load failure if `main_cord`
  symbol is `optimized out` in gdb session.
- `tt pack`: corrupts relative symbolic links.
- `tt install`: fails to install tarantool by commit hash.
- `tt install`: fails to install tarantool 3.6.0 using docker (`--use-docker`).
- `tt` can be built without linking to OpenSSL.

## [2.11.0] - 2025-09-10

The release supports Tarantool Config Storage in `tt cluster failover` commands and
introduces templates to create Tarantool Config Storage and non-vshard cluster.

### Added

- `tt create`: add template for Tarantool Config Storage.
- `tt create`: add template for non-vshard Cluster.
- `tt cluster failover`: support Tarantool Config Storage.

### Changed

- `tt cluster failover switch`: minor change in output that displays corresponding
  `switch-status` command with quoted URI argument so it could be copy-pasted for
  subsequent launch as-is.
- `tt rs vshard bootstrap`: make more informative error message when sharding roles
  are not configured (for example when launched against non-vshard cluster).

## [2.10.1] - 2025-06-26

The release introduces a fix for the `tt logrotate` command, which now properly
releases the descriptor of the old log file.

### Fixed

- `tt logrotate`: properly release descriptor of the old log file.

## [2.10.0] - 2025-06-09

The release introduces command support for working with Tarantool
Cluster Manager (TCM). Also added support for `fish` shell autocompletion.
In addition, code verification with `pre-commit` hooks has been configured.

### Added

- In commands `tt cat|play <DIR>` added options `-r`/`--recursive` to
  allow find WAL files inside nested subdirectories.
- `tt search tcm` - the command performs a search for tarantool cluster
  manager (TCM) in the customer zone or local `distfiles` directory.
- `tt install tcm` - the command performs an install for tarantool cluster
  manager (TCM) from the customer zone or local `distfiles` directory.
- `tt uninstall tcm [version]` - the command removes installed tarantool
  cluster manager from the `bin` directory.
- `tt tcm status`: added command to check TCM runtime status
  (modes: `watchdog` or `interactive`).
- `tt tcm stop`: add command for graceful termination of TCM processes
  (modes: `watchdog` or `interactive`).
- Add support manage installed `tcm` versions via `tt binaries` CLI.
- Added support for completion with shell `fish` see
  the command `tt completion fish`.
- Repository use `pre-commit` hooks to check code style.
- Added support for showing TCM logs with `tt tcm log` command.

### Changed

- `tt pack`: packs TCM config, if any.

### Fixed

- Fixed a crash in `tt aeon connect` when processing responses
  from certain SQL commands.
- `tt cat|play <DIR>` with directories handles only `.snap` or `.xlog` files.
- `rs vshard bootstrap`: ignore an error and retry within `timeout` flag
  period.
- `pack` with modules include only under root `tt` environment directory.
  Modules outside of the directory with `tt.yaml` will be ignored.
- `tt connect|replicaset|cluster|aeon|play`: fixed using of IPv6 in instance URI.
- `play`: extend error message if space to play is unavailable or user
  does not have permission to work with it, because the `net.box` module does not
  have means to distinguish between these errors.

## [2.9.1] - 2025-04-15

The release includes minor fixes identified by Svacer and CVE linters.

## [2.9.0] - 2025-04-10

The release introduces advanced features to connect to the Aeon database
and start tcm commands. Further improvements on packaging the customized
application. Major changes on working with external modules.

### Added

- `tt aeon connect` added tests for connect file/app.
- `tt modules list` added command to show available modules.
  If support extra flags:
  * `--version` - to show information about version.
  * `--path` - to show module executables.

- `tt aeon connect` added tests for connect file/app.
- `tt aeon connect`: add connection from the etcd/tcs config.
- `tt pack`: support `.packignore` file to specify files that should
  not be included in package (works the same as `.gitignore`).
- `tt tcm start`: add the tcm command.
- `tt tcm start` OR `tt tcm start --path /path/to/tcm`: added the capability
  to run TCM in interactive mode.
- `tt tcm start --watchdog`: implemented Watchdog mode for automatic
  restarting of TCM upon unexpected termination.

### Changed

- The following functions were moved from `cluster/cmd` to `lib/cluster`:
  * CreateCollector           → lib/cluster/cluster.go,
  * ConnectEtcdUriOpts        → lib/cluster/etcd.go,
  * DoOnStorage               → lib/cluster/etcd.go,
  * MakeEtcdOptsFromUriOpts   → lib/cluster/etcd.go,
  * MakeConnectOptsFromUriOpts → lib/cluster/tarantool.go,
  * ConnectTarantool          → lib/cluster/tarantool.go.
- Added new submodule `lib/connect`.

### Fixed

- `tt pack`: added TCM packing when executing the tt pack command, except
  for the flag without-binaries in this case TCM will not be in the archive.

- Arguments of an internal command are not parsed if it is forced over its
  existent external counterpart.
- aeon: fix SSL paths configuration for aeon connection.
- `tt pack rpm`: failed to pack if only one of `--preinst`/`--postinst`
  options is specified.

## [2.8.1] - 2025-03-10

The release introduces minor changes in stabilization of `tt connect`
command. Expanded possibility to connect to `aeon` base.
Improvement in the work of templates.

### Added

- `tt aeon connect`: add connection from the `app:instance_name`.
- Added support for the `{{ metricsPort }}` construct in Go text templates.
  This new function allows template users to generate a monitoring port value
  directly within their templates, providing more flexibility and simplifying
  configuration management.

### Changed

- `tt connect`: allow to disconnect with `Ctrl+C` or `Ctrl+\`
  if script execution hung.
- Moved `cluster.cmd.UriOpts` to `connect.UriOpts`.

### Fixed

- `tt connect`: return Lua parse error.
- `tt connect`: panic on render empty table.
- `tt` can be built without linking to OpenSSL.

## [2.8.0] - 2025-02-19

The release introduces an expanded ways to connect to `aeon` DB using:
configuration file and fixing of using root certificates.
TCM binary could be packed with `pack` subcommand.

### Added

- `tt pack`: added TCM file packaging.
- `tt aeon connect`: add connection from the cluster config.

### Fixed

- `tt aeon`: did not use system CAs by default.

## [2.7.0] - 2025-01-22

The release introduces an experimental support of console for AeonDB and
continues to improve `tt play` command.

### Added

- `tt aeon connect`: add support to connect Aeon database.
- `tt play`: support of the SSL parameters by using next flags:
  * `sslkeyfile` - path to a private SSL key file,
  * `sslcertfile` - path to an SSL certificate file,
  * `sslcafile` - path to a trusted certificate authorities (CA) file,
  * `sslciphers` - colon-separated list of SSL cipher suites the connection.
- `tt play`: support connection to a target instance by `application` name
  or `application:instance` name.
- `tt coredump pack`: add options to customize coredump packing:
  * `-e (--executable)`: specify Tarantool executable path.
  * `-p (--pid)`: specify PID of the dumped process.
  * `-t (--time)`: specify time of dump (seconds since the Epoch).
- `tt.yaml`: allows to specify a list of modules directories.
- Environment variable TT_CLI_MODULES_PATH can be used to specify
  an extra path with modules.

### Changed

- `tt stop/kill/clean/logrotate`: no longer need:
  * Instances scripts for multi-instance applications.
  * Cluster config for tarantool3-based cluster applications.
- `tt logrotate`: don't exit at non-running instance, just warn and proceed
  with the other instances, like `tt stop` and `tt kill` do.
- `tt coredump pack`: if `-e` option is omitted first search tarantool
  executable in tt environment then in `PATH` instead of using the hardcoded
  path `/usr/bin/tarantool`.
- `tt replicaset downgrade`: drop option `-v` (`--version`). Pass version as a
  positional argument rather than option.

### Fixed

- `tt coredump inspect`: fails for tarantool-ee coredump archive if the source
  directory is missing.
- `tt pack`: fails if `etcd` or `tcs` are present in the configuration
  and not available.

## [2.6.0] - 2024-11-29

The release introduces `upgrade` and `downgrade` subcommands for
`tt replicaset` and adds minor improves to `tt cat`, `tt play` and
`tt connect`.

### Added

- `tt replicaset downgrade`: command to downgrade the schema on a Tarantool
  cluster.
  * `-v (--version)`: (required) specify schema version to downgrade to.
  * `-r (--replicaset)`: specify the replicaset name(s) to downgrade.
  * `-t (--timeout)`: timeout for waiting the LSN synchronization (in seconds)
    (default 5).
- `tt replicaset upgrade`: command to upgrade the schema on a Tarantool
  cluster.
  * `-r (--replicaset)`: specify the replicaset name(s) to upgrade.
  * `-t (--timeout)`: timeout for waiting the LSN synchronization (in seconds)
    (default 5).
  * supports upgrading the database schema on remote cluster by upgrading
    each replicaset individually using `tt replicaset upgrade <URI>`.
- New flag `--timestamp` of `tt cat` and `tt play` commands is added to specify
  operations ending with the given timestamp. This value can be specified
  as a number or using [RFC3339/RFC3339Nano](https://go.dev/src/time/format.go)
  time format.
- `tt connect`: add new `--evaler` option to support for customizing the way
  user input is processed.
- `tt cat/play`: allows to specify a list of directories to search WAL files.

### Fixed

- `tt rocks`: don't load local configs.

## [2.5.2] - 2024-11-07

The release updates luarocks and libraries version.

### Fixed

- `tt rocks`: a wrong Lua interpreter is selected.

## [2.5.1] - 2024-10-31

The release updates the MessagePack library in a release build.

### Fixed

- Release packages were built using the outdated and buggy MessagePack
  library.

## [2.5.0] - 2024-10-15

The release introduces a set of subcommands for `replicaset roles`, improves
clarity regarding the version number to install, enhances the status display,
and adds a flag to disable interactivity when the application is stopped.

Additionally, several fixes were implemented to improve stability.

### Added

- `tt status`: display `config`, `box`, and `replication upstream` statuses.
  * `--details`: display detailed reports of errors and warnings from
    instances.
- `tt stop` confirmation prompt. `-y` option is added to accept stop without
  prompting.
- `tt cluster replicaset roles add`: command to add roles in config scope
  provided by flags.
- `tt cluster replicaset roles remove`: command to remove roles from config
  scope provided by flags.
- `tt replicaset roles add`: command to add roles in the tarantool replicaset
  with cluster config (3.0) or cartridge orchestrator.
- `tt replicaset roles remove`: command to remove roles in the tarantool
  replicaset with cluster config (3.0) or cartridge orchestrator.
- `tt install tt|tarantool <version>` - allow <version> be incomplete. So `2.3`
  will install the the last available release with specified
  <major=2>.<minor=3> in <version>.

### Fixed

- `tt console` command `\set delimiter [marker]` don't hang `tt`.
- `tt log -f` crash on removing log directory.
- `tt connect` crash due to an empty response.
- `tt start` error on start Tarantool 3 with encrypted etcd.
- `tt replicaset vshard bootstrap` unable to bootstrap large clusters due to
  a timeout.
- `tt replicaset vshard bootstrap` timeout was 3s instead of 10s.

## [2.4.0] - 2024-08-07

### Added

- `tt log`: a module for viewing instances logs. Supported options:
  * `--lines` number of lines to print.
  * `--follow` print appended data as log files grow.
- `tt connect`: support format for Tarantool tuples for Tarantool
  versions >= 3.2.
- `tt enable`: create a symbolic link in 'instances_enabled' directory to
  a script or an application directory.
- `tt replicaset bootstrap`: command to bootstrap a Cartridge cluster or an
  instance.
- `tt rs rebootstrap`: re-bootstraps an instance.
- `-s (--self)` flag to execute `tt` itself and don't search for other `tt`s
  in bin_dir provided in config.
- `tt start` interactive mode with `-i` option.

### Fixed

- Sorted by name order of columns for `table` and `ttable` formats.
- `tt switch tt`: does not work with `x.x.x` version format.
- `tt install tt` returns expected exit status code on unsuccessful dependency
  check.
- `tt pack`: failed to start instances using systemctl due to
  `permissions denied`.
- `tt uninstall tt`: does not work with `x.y.z` version format.
- Ability to update a latest version of `master` tarantool and tt with
  `tt install`.

### Changed

- Do not create Dockerfile.* in application's directory.

## [2.3.1] - 2024-06-13

### Added

- Building Linux AArch64 `tt` packages.

## [2.3.0] - 2024-06-04

### Changed

- `tt status`: displays the mode of the instance.
- `tt coredump`: enhances coredump inspection:
  * `tt coredump pack`: puts gdb.sh and GDB-extensions into the archive so
    that it contains everything necessary for convenient coredump inspection.
  * `tt coredump inspect`: allows archive path as an argument (archive should
    be created with `tt coredump pack`).
  * `tt coredump inspect`: added `-s` option to specify the location of
    tarantool sources.
- `tt cluster publish`: ability to publish a new instance config.
- `tt pack` does not create unnecessary directories and removes files that are
  required only for building from the resulting package.

### Added

- `tt cluster failover`: added supervised failover management commands.
- `tt status`: added `pretty` option for pretty-formatted table output.
- `TT_CLI_CFG`: environment variable to specify the path to the configuration
  file.
- `tt pack`: systemd unit parameterize support.
- `tt replicaset vshard`: module to manage vshard in the tarantool replicaset.
  * `tt replicaset vshard bootstrap`: command to bootstrap vshard.

### Fixed

- `tt clean` no longer tries to clean files multiple times.
- Tarantool 3 config instance fails to use 108 symbols control socket on
  `tt start`.
- Incorrect application name in case of explicit providing config path without
  directories.
- Application build failure during pack with Tarantool from the current
  environment.

## [2.2.1] - 2024-04-03

### Added

- `tt create`: added single instance application template.
- `tt replicaset promote`: command to promote an instance in the tarantool
  replicaset with cluster config (3.0) or cartridge orchestrator.
- `tt replicaset demote`: command to demote an instance in the tarantool
  replicaset with cluster config (3.0) orchestrator.
- `tt cluster replicaset`: module to manage replicaset via 3.0 cluster config
  storage.
  * `tt cluster replicaset promote`: command to promote an instance in
    the replicaset.
  * `tt cluster replicaset demote`: command to demote an instance in
    the replicaset.
- `tt connect --binary`: connect to instance using binary port.
- `tt kill`: command to stop instance(s) with SIGQUIT and SIGKILL signals.

### Changed

- `tt start` now creates binary port.

## [2.2.0] - 2024-03-06

### Changed

- `tt pack` generates a separate systemd unit for each packed application.
  Common (all instances) unit is removed.
- `tt pack` default data, run, log files location is changed for rpm/deb
  packages to `/var/[log | run | lib]/tarantool/<env_name>`
- create `/var/[log | run | lib]/tarantool/<env_name>` on target system
  for packed applications.

### Fixed

- `tt start`: not working on FreeBSD.
- `tt pack` and `tt build` fail in verbose mode with "invalid argument"
  error.
- `tt pack` packs applications, which are not valid: instances file is
  empty, for example.
- `tt pack` with `--use-docker` fails due to incompatible versions of `tt`
  between local system and docker container. Install current `tt` version
  in docker image if possible.
- `tt binaries list` invalid argument error if `tarantool` is not a symlink.
- if a user provides pre or post install script to `tt pack rpm`, it
  uses file name as a script instead of its content.

## [2.1.2] - 2024-02-02

### Added

- Built-in vshard cluster application template.
- Building tt in Linux-aarch64, FreeBSD environments.
- `tt binaries switch`: switch to installed binary.
- `tt download`: download Tarantool SDK.

### Changed

- `tt replicaset`: prefer cartridge instances without critical issues on
  it during discovery.
- `tt binaries` renamed to `tt binaries list`

### Fixed

- `tt rocks`: not working on macOs.
- `tt install tarantool` fails due to checkout error.
- `tt binaries list`: not showing `active` tag for `master` version.
- missing 3.0 SDK in search results for `tarantool-ee`.

## [2.1.1] - 2024-01-15

### Added

- Module `tt replicaset`, to manage replicasets:
  * `tt replicaset status` to show a cluster status information.

### Changed

- Disable `tt run` tarantool flag parsing.

### Fixed

- `tt start`: not working global `tt` flags.

## [2.1.0] - 2023-12-15

### Changed

- Make cartridge app dependencies less strict.
- `tt connect` auto-completion shows directories and files when there are no
  running apps.
- `tt rocks --server` now accepts several URL's.
- Disable `tt run` tarantool flag parsing.
- Now `tt run` starts instance without our wrapper.

### Added

- `tt env`: add current environment binaries location to the PATH variable.
- `tt cluster`: add an ability to specify a key for `show`/`publish` via URI.
- `tt cluster`: add an ability to publish/show configuration from tarantool
  config storage.

## [2.0.0] - 2023-11-13

### Changed

- Print log messages to stderr.
- Global flags are required to be positioned only before child
  commands. Example: `tt --cfg tt.yaml install tt`.
- tt config format: separate tt environment options from application options.
- tt version: additional version information for non-release builds.
- Working directory is changed to an application source directory.
  If the application is a script, new working directory will be created
  in instances enabled location.
- Re-worked application runtime artifacts layout: `app` section relative
  paths are considered relative to working directory, which is an application
  source directory. Application name sub-directory no longer used for relative
  paths. Default names are changed for PID-files, control sockets and log
  files.
- Enable logging to file by default for `tarantool` cluster instances.
  Default log file name for an instance is `tarantool.log`. `tarantool`'s
  stdout/stderr and `tt` logs go to `tt.log` file.
- Remove URI with credentials from console title and prompt.
- Ignore app-instance delimiters for Tarantool 3.0 instances.
- Don't use dash as an app-instance delimiter. At the same time,
  `cartridge_app-stateboard` treated as a special case.
- Log rotation functionality and configuration is removed from `tt`.
  `tt logrotate` command re-opens a log file and sends SIGHUP to the child
  `tarantool` processes.
- `tt cat`: all diagnostic messages are printed to stderr.
- Print `tarantool` stdout/stderr and watchdog logs to the same log file -
  `tt.log`.

### Added

- tt completion: added luarocks completions.
- tarantool-ee: search and install development builds.
- `tt play`: ability to pass username and password via flags and environment
  variables.
- tt cluster: credentials could be passed via environment variables and command
  flags.

### Fixed

- `tt rocks`: broken `--verbose` option.
- `tt binaries`: tarantool-ee binaries not shown.
- `tt cluster`: recognize app:instance as a etcd URL.

## [1.3.0] - 2023-09-28

### Changed

- Use CLI arg connect string for the prompt line and the title to avoid too
  long prompt line when using 'app:instance' target format.
- `tt rocks`: luarocks version has been updated to 3.9.2.

### Added

- `tt install tarantool/tt`: ability to install tarantool and tt from an
  arbitrary commit. The binary has the name tt/tarantool_ + seven-digit hash.
- New `tt pack` flag `--tarantool-version` is added to specify tarantool
  version for pack in docker. It is supported only with `--use-docker` enabled.
- Module `tt cluster`, to show or publish a cluster or an instance
  configuration.
- `tt connect`: added command `\help` to show the help with a list of available
  commands.
- `tt connect`: added command `\quit` to quit from the console.
- `tt connect`: expanded formatting modes for the interactive console.
- `tt rocks`: added `admin` commands tree.
  `tt rocks admin` implements `luarocks-admin` commands tree.

### Fixed

- Installation failure from a commit hash.
- Crash on `tt install <tool> master`.
- `--with-binaries` flag for `tt pack` not working while packing
  with `--cartridge-compat`.
- `tarantool` binary after `pack` now always named `"tarantool"`.

## [1.2.0] - 2023-08-18

### Changed

- `tt pack` now skips all `.git` files in packed environment, not only in main
  directory.
- `tt connect`: the reverse search function to work consistently with
  tarantool.

### Added

- `tt install tarantool-dev`: ability to install tarantool from the local build
  directory.
- `tt uninstall`: smart auto-completion. It shows installed versions of
  programs.
- `tt uninstall`: when removing symlinks and an existing installed version, the
  symlink will be switched to the latest installed version, so that `tt` can
  continue working with the program.
- `tt connect`: support for multi-line commands in the history.
- New `tt pack` flag `--cartridge-compat` is added to maintain backward
  compatibility with the cartridge-cli. It is supported only by `tgz` type
  packing.
- `tt pack`: added option `--without-modules` allowing not to take external
  modules into the pack bundle.
- `tt connect`: added command `\shortcuts` listing all available
  shortcuts and hotkeys in go-prompt.
- initial support for Tarantool 3.0 instances running using cluster config.

### Fixed

- `tt install tarantool`: symlink to the directory with tarantool headers
  is now updated when installing an existing version.
- `tt connect`: terminal failure after throwing an error.

## [1.1.2] - 2023-06-16

### Changed

- Set `compat.fiber_slice_default` to `new` by default in cartridge application
  template.
- Treat the directory containing the instances file (instances.y[a]ml) as
  an application.

### Added

- `tt connect`: support for the `../` and `~/` at the beginning of the URI,
  when using unix sockets.

### Fixed

- Panic in tarantool 1.10.15 static build by `tt`.
- Removed `--use-docker` flag from `tt uninstall tarantool` since it was added
  by mistake.

## [1.1.1] - 2023-06-08

### Changed

- `tt build` now hides building output if `-V` is not provided.

### Fixed

- `tt start` now does not start an instance if it is already running.
- `tt rocks` uses rocks repo path relative to tt environment config location.
- `tt connect` now does not crash on `\q` input.

### Added

- smart auto-completion for `tt start`, `tt stop`, `tt restart`, `tt connect`,
  `tt build`, `tt clean`, `tt logrotate`, `tt status`. It shows suitable apps,
  in case of the pattern doesn't contain delimiter `:`, and suitable instances
  otherwise.
- support tt environment directories overriding using environment variables:
  * TT_CLI_REPO_ROCKS environment variable value is used as rocks repository
    path if it is set and there is no tt.repo.rocks in tt configuration file or
    tt.repo.rocks directory does not include repository manifest file.
  * TT_CLI_TARANTOOL_PREFIX environment variable value is used for as tarantool
    installation prefix directory for rocks commands if it is set and tarantool
    executable is found in PATH.
- smart auto-completion for `tt create`. It shows a list of built-in templates
  and templates from the config.
- `tt connect`: support for the timestamp format in the history file.

## [1.1.0] - 2023-05-02

### Changed

- `tt install tarantool` without version specification now installs the
  latest release.
- `tt install/search tarantool-ee` now uses credentials from `tarantool.io`
  customer zone. Also, installation now requires specifying the version.
- `tt search tarantool-ee` options changed. A new `--version` flag has been
  added to allow search for a specific release. The `--dev` and `--dbg` options
  have been merged into a single `--debug` option.
- `tt search` now uses subcommands for searching tarantool/tarantool-ee/tt
  binaries

### Added

- `--dynamic` option for `tt install tarantool` command to build non-static
  tarantool executable.

### Fixed

- `tt connect` command does not break a console after executing `os.exit()`
  command anymore.

## [1.0.2] - 2023-04-21

### Fixed

- `tt cartridge` command takes into account run dir path from the `tt`
  environment. So most of the `tt cartridge` sub-commands are able to work
  without specifying `--run-dir` option.
- `tt install` command checks it's write rights to binary and include
  directories before installing binaries.

### Changed

- `tt install/uninstall` command line interface is updated. Program names
  have become sub-commands with their own options.

## [1.0.1] - 2023-04-04

### Added

- A configurable variable `cluster_cookie` for `tt create cartridge` template.
- `tt build` accepts application name for building.
- Creating wal, vinyl and memtx directories for `tt pack`. If these directories
  are not located in the same directory in the environment for packing, the
  result package will contain separate snap/vinyl/wal directories for
  corresponding artifacts.

### Fixed

- Packing symlinks into RPM package.

### Changed

- `tt uninstall` does not ask version if only one version of a program is
  installed.
- `tt rocks init` is disabled.

## [1.0.0] - 2023-03-23

### Added

- Follow-up message support for application templates.
- tarantool_layout config option to enable compatibility mode with tarantoolctl
  artifacts layout. If this option is set to `true`, `tt` will not create
  sub-directories for runtime artifacts such as control socket, pid file and
  log file. This option affects only single instance applications.
- An ability to set different directories for WAL, vinyl and snapshots
  artifacts.
- `tt instances` command to print a list of enabled applications.
- SSL options for `tt connect` command.
- An ability to pass arguments to a connect command.
- `tt binaries` command. It shows a list of installed binaries and their
  versions.

### Changed

- tt config is renamed to tt.yaml.
- Do not use `make` command options for `tarantool` build if `MAKEFLAGS`
  environment variable is set.
- `binaries`, `build`, `check`, `clean`, `create`, `install`, `instances`,
  `logrotate`, `pack`, `restart`, `run`, `start`, `status`, `stop`, `uninstall`
  require environment configuration file.

### Fixed

- Output of the `help` with all commands.
- Allow more characters for URI credentials.

## [0.4.0] - 2022-12-31

### Added

- Support of rocks repository specified in tt config.
- `cfg dump` module. It prints tt environment configuration.
- `--use-docker` option for `tt pack` for packing environments in docker
  container.
- Support of MacOS.

### Changed

- Updated cartridge-cli version to 2.12.4.

## [0.3.0] - 2022-12-05

### Added

- `tt restart` confirmation prompt. `-y` option is added to accept restart
  without prompting.
- `tt pack` will generate systemd unit for rpm and deb packages.
- `--use-docker` option for `tt install` to build Tarantool in
  Ubuntu 16.04 container.
- Ability to use the `start/stop/restart/status/check` commands without
  arguments to interact with all instances of the environment simultaneously.
- Starting from version 2.8.1, we can specify configuration parameters of
  tarantool via special environment variables.
  Added support for this feature when running older versions of tarantools via
  tt.

### Changed

- `tt cartridge` sub-commands `create`, `build`, `pack` are removed.
- `remove` command is renamed to `uninstall`.
- Updated values in system `tarantool.yaml` for `bin_dir`, `inc_dir`
  and `repo: distfiles`.

### Fixed

- Working of the `help` module with multi-level commands (commands with
  several subcommands).
- Using the system `tarantool.yaml` when installing from the repository.

## [0.2.1] - 2022-11-24

### Fixed

- Fixed building for MacOS.
- A unified error writing style has been introduced.

## [0.2.0] - 2022-11-21

### Added

- Module `tt init`, to create tt environment configuration file.
- Module `tt daemon`, to manage the `tt` daemon.
- Built-in application templates support. Cartridge application template is
  added.
- Using `default_cfg` from `.tarantoolctl` for `tarantool.yaml`
  generation in `tt init`.

### Changed

- Modules `tt start`, `tt connect` and `tt cartridge` now use relative
  paths for unix sockets. It allows to use socket paths longer than sun_path
  limit.(108/106 on linux/macOS) e.g foo/bar.sock -> ./bar.sock

## [0.1.0] - 2022-10-12

### Added

- Module `tt version`, to get information about the version of the CLI.
- Module `tt completion`, to generate autocompletion for a specified shell.
- Module `tt help`, to get information about the CLI and its modules.
- Module `tt start`, responsible for launching the instance according to the
  application file.
- Module `tt stop`, responsible for terminating the instance.
- Module `tt status`, to get information about the state of the instance.
- Module `tt restart`, responsible for restarting of the instance.
- Module `tt logrotate`, to rotate instance logs.
- Module `tt check`, to check an application file for syntax errors.
- Module `tt connect`, used to connect to a running instance.
- Module `tt rocks`, LuaRocks package manager.
- Module `tt cat`, to print into stdout the contents of .snap/.xlog files.
- Module `tt play`, to play the contents of .snap/.xlog files to another
  Tarantool instance.
- Module `tt coredump`, to pack/unpack/inspect tarantool coredump.
- Module `tt run`, to start tarantool instance using tt wrapper.
- Module `tt search`, to show available tt/tarantool versions.
- Module `tt create`, to create an application from a template.
- Module `tt build`, to build an application.
- Module `tt install`, to install tarantool/tt.
- Module `tt remove`, to remove tarantool/tt.
