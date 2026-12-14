# Contributing

## Build

```console
$ git clone --branch v3 https://github.com/tarantool/tt
$ cd tt
$ mage build
```

See [Install](get-started/install.md#build-from-source) for the TLS
backends.

## Test

The tests need:

- Python 3 with the packages of `test/requirements.txt`;
- Tarantool 3.3 or newer;
- [golangci-lint](https://golangci-lint.run/usage/install/#local-installation)
  2.15.0: `mage lint:golang` refuses another version, and `GOLANGCI_LINT`
  names the executable when it is not `golangci-lint` on `PATH`;
- [lichen](https://github.com/uw-labs/lichen#install), in `~/go/bin`;
- Docker;
- etcd 3 or newer, with its service stopped: the tests start their own.

```console
$ systemctl stop etcd && systemctl disable etcd
$ python3 -m venv .venv
$ source .venv/bin/activate
$ pip install -r test/requirements.txt
$ mage test          # the linters, the unit tests and the integration tests, slow ones excepted
$ mage testfull      # every test
```

### Another Tarantool

The tests run against the `tarantool` on `PATH`. `TT_TEST_TARANTOOL` picks
another one for the targets that run Tarantool CE: `unit:full`,
`unit:fullSkipDocker`, `unit:coverage` and the `integration:` ones but
`integration:ee` and `integration:noTarantool`, `test` and `testfull` with
them. `mage integration` is `integration:default`, as `mage unit` is
`unit:default`:

```console
$ TT_TEST_TARANTOOL=3.6 mage integration       # the newest 3.6
$ TT_TEST_TARANTOOL=min mage unit:full         # the oldest version CI tests
$ TT_TEST_TARANTOOL=latest mage integration    # the newest version CI tests
$ TT_TEST_TARANTOOL=master mage integration    # built from the sources
$ TT_TEST_TARANTOOL=~/src/tarantool/build/src/tarantool mage integration
```

`min` and `latest` are the versions of `ci/tarantool-versions.env`. tt
installs a version the first time into a directory of its own in
`tarantool/` of the test cache, and puts it first on `PATH` with
`TT_CLI_TARANTOOL_PREFIX` at its headers. The test cache is `tt-test` in the
cache directory of the user, `~/.cache` on Linux and `~/Library/Caches` on
macOS, or `TT_TEST_CACHE`. A version stays there, `master` too: delete its
directory to install it again.

### LuaRocks of tt 2

`test/integration/rocks/test_luarocks_compat.py` builds the source rocks of
tt packages with `tt rocks` of tt 2, a plain LuaRocks 3.9.2, and is skipped
unless `TT_TEST_TT2` names a tt 2 executable: that of a
[release](https://github.com/tarantool/tt/releases/tag/v2.15.2) on Linux,
the `tt` of Homebrew on macOS, where tt 2 has no release for arm64. It
builds against the headers of the `tarantool` on `PATH` as tt 2 finds them,
those of `TT_CLI_TARANTOOL_PREFIX` or of the prefix `tarantool --version`
names, and is skipped without them.

### The LuaRocks corpus

`test/integration/luarocks_corpus` checks the same on real rocks, those of
`test/luarocks-corpus.yaml`: rocks of GitHub, each at a pinned commit with an
`app.manifest.toml` of `test/integration/luarocks_corpus/manifests/`, and
rocks in Go, Rust and Zig of `test/integration/luarocks_corpus/fixtures/`.
tt packs each into its binary rock and its source rock; `tt rocks` of tt 2
installs the source rock and builds the bare rockspec from git, tt installs
the binary rock, and the three trees must have the same files, the main
module loading from the first. tt 2 and tt build against the same headers,
those of `TT_CLI_TARANTOOL_PREFIX` or `include/tarantool` beside the `bin/`
of the `tarantool` on `PATH`. Besides `TT_TEST_TT2` and the headers, the
corpus needs the network and what the rocks build with: cmake, a C++
compiler, Go, Rust and zig 0.17.1. A rock is skipped where a tool it needs
is not on `PATH`, or when it needs a newer Tarantool than the `tarantool` on
`PATH`. The rocks are slow tests, which `mage integration` leaves out:

```console
$ export TT_TEST_TT2=~/tt-2.15.2/tt
$ python3 -m pytest test/integration/luarocks_corpus -m luarocks_corpus --tt-cmd ./tt -n 4
$ python3 -m pytest test/integration/luarocks_corpus -m luarocks_corpus --tt-cmd ./tt -k mqtt
```

`TT_TEST_CORPUS_GIT_SSH=1` fetches from `git@github.com:` instead of
`https://github.com/`, the submodules that tt 2 fetches included, and
`TT_TEST_CORPUS_LOGS` names a directory for the log of each rock.

CI checks the corpus on a pull request labelled `ci-rocks`, in
`.github/workflows/rocks.yml`: in the jobs of the project level, on Ubuntu
24.04 of amd64 and arm64 and on macOS of arm64, and of the user level, in the
containers of the other distributions. `ci/luarocks-corpus-tools.sh`
installs tt 2, zig, and Go and Rust where there are none. An entry of
`test/luarocks-corpus.yaml` says where its rock comes from and what it
needs, and why it is skipped on a system; the file says how.

### In a container

`mage docker` runs targets in a container that has what CI installs: Go,
Python with the packages of `test/requirements.txt`, etcd, golangci-lint,
the shells of the completion tests and what a source build of Tarantool
needs. The machine needs Docker and what runs the magefile, Go and mage,
only. The image is built from `ci/Dockerfile` the first time; its tag
follows the Dockerfile, the requirements and the Go version of `go.mod`, so
a change to any of them builds a new one.

```console
$ mage docker integration
$ TT_TEST_TARANTOOL=min mage docker integration:full
$ mage docker "lint:full unit:full"
$ PYTEST_ADDOPTS="-k test_status -x" mage docker integration
$ mage docker integration:noTarantool
```

The image has no Tarantool: `TT_TEST_TARANTOOL`, `latest` unless set, picks
it as above, and a path names an executable in the container.
`integration:noTarantool` installs none, so it runs with no Tarantool at all.

The container works in the checkout, mounted at its own path, as your user,
so what the tests write stays yours. It has the network of the host and its
Docker daemon, whose socket is mounted: the docker tests start containers
that mount the temporary directories of the tests, which are in
`/tmp/tt-test-<uid>` on the host for that, and listen on `localhost`. The
socket gives the tests what it gives you. `TT_TEST_TMPDIR` moves the
temporary directories, as when `/tmp` is a small `tmpfs`: a source build of
Tarantool takes gigabytes. Keep the path short, the unix sockets of the
instances are made under it. Go, mage and the versions of Tarantool stay in
`docker/` of the test cache between runs; delete it to start over. On
macOS, Docker Desktop needs host networking turned on in its settings.

## Before committing

CI runs the same checks:

```console
$ mage lint:full     # all of the below
$ mage lint:golang
$ mage lint:python   # ruff check and ruff format --check over test/; --fix fixes
$ mage lint:spell
$ mage lint:modules  # go.mod and go.sum are tidy and verified
```

## Pull requests

CI checks the head of a pull request: `ci-ok` sums up the tests and the
linters, and `sdk-api` checks the API of the SDK. The notes of the
`pr-notes` job, gitlint of the commit messages and whether `CHANGELOG.md`
changed, never fail. Labels of the pull request change what runs:

- `full-ci` runs the full CI as well, whose status is `full-ok`;
- `no-changelog` tells the notes that the change needs no entry in
  `CHANGELOG.md`;
- `sdk-breaking` lets an incompatible change of the SDK API through.

### The API of the SDK

A tt module written outside this repository builds on the SDK, the Go
modules under `sdk/`, at their tagged versions (see
[Write a tt module](how-to/write-a-module.md)). `sdk-api` compares the API
of every SDK module of a pull request with that of its merge base, with
[apidiff](https://pkg.go.dev/golang.org/x/exp/cmd/apidiff), and fails on an
incompatible change: an exported name removed or changed, a constant given
another value, a method added to an interface that a module could
implement, `sdk.Services` or `sdk.Project` say, a package or a module
removed. A compatible change - a new name, package or module - passes and
is listed in the summary of the check. A pull request that changes nothing
under `sdk/`, where the `go.mod` and `go.sum` of the modules are too, passes
at once.

An incompatible change made on purpose needs the `sdk-breaking` label:
adding or removing a label runs the check again, and with the label it
passes and lists the changes. The check runs locally too, with the apidiff
CI installs:

```console
$ go install golang.org/x/exp/cmd/apidiff@v0.0.0-20261014143641-f0251eb4aa3e
$ python3 ci/pr_notes.py api --base origin/v3 --head HEAD
```

It exits with 1 on an incompatible change; `--allow-incompatible` reports
the change and exits with 0. The label is about the pull request only:
whether the release that carries the change may break the SDK is checked
again at the release, below.

### Releases

The SDK is major version 0: the paths of its modules have no major suffix,
and its versions follow the minor of tt. For tt `vX.Y.Z` a module gets
`v0.XYY.P`, `XYY` being `X*100+Y`: tt 3.0 gives `v0.300.P`, tt 3.12
`v0.312.P`, tt 4.0 `v0.400.P`. A minor of tt of 100 or more is refused. The
tag of a module is prefixed by its directory, `sdk/v0.300.0` or
`sdk/cluster/v0.300.0`.

A release of tt is the push of its tag, and nothing else:

```console
$ python3 ci/sdk_tags.py plan v3.1.0       # the version of every module
$ python3 ci/sdk_tags.py check-sdk v3.1.0  # the go.mod files name them
$ git tag -a v3.1.0 -m v3.1.0 && git push origin v3.1.0
```

`publish.yml` runs on the tag. Its first job, `sdk-release.yml`, tags every
module of the SDK on the commit of the tag of tt (`ci/sdk_tags.py create`),
and only then are the packages built and the draft release made, on the SDK
at those tags: the go.mod of tt requires every module at its tag. A module
whose tag exists and that has not changed since keeps the tag, so the run
repeated on the same tag tags nothing again. A failed tagging stops the
release before anything is built, and the release is repeated by running
`publish.yml` on the tag again. `sdk-release.yml` run by hand on the tag of
tt tags the SDK alone:

```console
$ gh workflow run publish.yml --ref v3.1.0
$ gh workflow run sdk-release.yml --ref v3.1.0 -f tt-version=v3.1.0
```

`sdk-release.yml` tags the commit it runs on, and refuses one that is not
the commit of the tag of tt, once that tag exists, or that belongs to
neither `v3` nor `master`.

The patch `P` of a module is the one of the version its go.mod names in v3,
which moves only with a change of the module: a module that changed in a
patch release of tt has its version moved by hand in the go.mod of tt, and
`ci/sdk_tags.py bump v3.1.0` writes the versions into every go.mod of the
repository, the requires of the modules of the SDK of each other among them;
the `replace` directives stay. The release commit carries it. A new minor of
tt gives every module its `v0.XYY.0`. A module that changed after its tag
fails `check-release`, and takes the next patch.

A pre-release goes to a new minor only, the push of the tag `v3.1.0-rc.1`:
every module is tagged `v0.301.0-rc.1`, changed or not, and the stable release of the minor tags
them all again, `v0.301.0`. `check-release` wants the version of the
pre-release exactly, so the go.mod of an rc release names the suffix the
tags carry, and the go.mod of a stable release names none.

The tags are never moved. After the tagging, `publish.yml` runs
`ci/sdk_tags.py check-release` on the tag of tt before it builds anything:
the path of every module has no major suffix, the go.mod of tt requires the
module at `v0.XYY.*` of the release, the module has its tag, and the tree of
the module is the one the tag was made at. A release without the tags stops
there.

The SDK stays compatible within one minor of tt only. `sdk-release.yml`
before it makes the tags, and `publish.yml` after them, compare the SDK of
the release with a release before it of the same major version of tt:

- a patch release, `vX.Y.Z` with `Z > 0`, with the stable release before it
  of the same minor, and fail on an incompatible change: a patch of the SDK,
  `v0.XYY.P` with `P > 0`, keeps the API of its minor;
- a new minor, `vX.Y.0`, with the stable release before it, and only report
  an incompatible change: a new minor of tt may break the SDK;
- a pre-release, such as `v3.1.0-rc.1`, and the first stable release of a
  major version, with the release just before it, and only report as well;
- the first release of a major version with nothing.

An incompatible change in a patch release fails the run of the tag before
the SDK is tagged. To release it on purpose, run `publish.yml` on the tag
with `allow-incompatible-sdk`, which it passes on to the tagging of the SDK:

```console
$ gh workflow run publish.yml --ref v3.1.1 -f allow-incompatible-sdk=true
```

`sdk-release.yml` takes `allow-incompatible-sdk` as well, to tag the SDK
alone.

`python3 ci/pr_notes.py api --release v3.1.1 --head HEAD` tells beforehand
what the check says of `HEAD` released as `v3.1.1`.

## The documentation

The site is built from `doc/` with [Zensical](https://zensical.org/)
(`zensical.toml`, `doc/requirements.txt`) and published from the `v3` branch
to <https://tarantool.github.io/tt/>.

```console
$ pip install -r doc/requirements.txt
$ mage docs:serve    # http://127.0.0.1:8000/tt/, rebuilds on changes
$ mage docs:build    # site/, failing on a broken link
```

The [command reference](reference/commands/index.md) is generated from the
help of tt by `mage docs:reference`: edit the help of a command, not its
page. A new top-level command needs its page added to the nav of
`zensical.toml`; the build fails until it is. The reference is not in git, and
`go test ./core -run TestCLIReferenceMatchesDocs` checks the documentation
against the reference of the tt it builds: the nav lists exactly its pages,
every link to it and its anchors resolve, and a copy an earlier
`mage docs:reference` left in `doc/reference/commands/` is not stale.

### Translations

The site has an English and a Russian version, the English one at the root
and the Russian one under `/ru/`. A translation of a page lives next to it,
with the locale before the extension: `get-started/install.ru.md`
translates `get-started/install.md`. The Russian site shows the English page
wherever there is no translation, so a page can be translated at any time
and the nav of `zensical.toml` lists the English pages only. The titles the
nav sets explicitly and the description of the site are translated in
`zensical.ru.toml`, beside `zensical.toml`.
A translation keeps the headings of the English page and pins their anchors
to the English ones, `## Сборка из исходников {#build-from-source}`, so that
the links to a section work in both languages; a first-level heading needs
none. The command reference stays in English.

Zensical builds a site in one language, so `ci/doc_site.py`, which
`mage docs:build` and `mage docs:serve` run, builds the Russian one from a
copy of `doc/` in `.zensical/ru/doc/`, where a page is its translation when
it has one, and from `zensical.toml` with the changes of `zensical.ru.toml`,
and puts it in `site/ru/`. The build fails on a broken link of
either site, and on a link of a translated page to an anchor the Russian
site does not have. An English page shown in the Russian site may link to a
section the translation has not caught up with yet: that is a warning, as
a stale translation is. `mage docs:serve` reloads an English page in the
browser on a change and rebuilds the Russian site within a few seconds,
which a reload of the page shows.

A term is translated as [the glossary](translations/glossary.md) fixes it,
which also holds the punctuation and the phrases the translations avoid.

`mage docs:stale` lists the translations whose English page changed in git
after the translation last did, with the commits to catch up on, and the
translations whose English page is gone. CI runs it as a warning.
