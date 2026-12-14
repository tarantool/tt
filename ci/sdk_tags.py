"""List the Go modules under sdk/ of tt and their tags, and check the release binding.

The SDK modules are released with Go tags before tt itself is released. The
SDK is major version 0: its module paths have no major suffix (sdk ->
github.com/tarantool/tt/sdk, sdk/build -> github.com/tarantool/tt/sdk/build),
and it makes no promise of compatibility from one minor of tt to the next.
The minor of a module packs the major and minor of the release of tt it
belongs to, X*100+Y: tt v3.0.Z has v0.300.P, tt v3.12.Z has v0.312.P, tt
v4.0.Z has v0.400.P. The patch P counts the changes of the module itself. A
pre-release of a new minor, tt vX.Y.0-rc.N, gives every module v0.XYY.0-rc.N.
The tag of a module is prefixed by its directory: sdk/v0.300.0,
sdk/cluster/v0.300.0.

The tools find the modules by their go.mod files, not by a list here. They are
used by sdk-release.yml, which tags the modules on the commit of the tag of tt
when publish.yml calls it on the push of that tag, and by publish.yml, which
then refuses a release of tt whose SDK is not tagged at the version its go.mod
requires.
"""

import argparse
import dataclasses
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
PREFIX = "github.com/tarantool/tt/sdk"

# A release tag: vMAJOR.MINOR.PATCH with an optional pre-release suffix.
RELEASE = re.compile(r"v(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?")
MODULE = re.compile(r"^module\s+(\S+)$", re.MULTILINE)
MAJOR = re.compile(r"/v(\d+)$")

# The minor of the SDK is MAJOR*MINORS+MINOR of tt: a minor of tt must stay
# below it, or two releases of tt would share the versions of the SDK.
MINORS = 100


def command(*args, cwd=ROOT):
    result = subprocess.run(args, cwd=cwd, capture_output=True, text=True)
    result.check_returncode()
    return result.stdout


def git(*args, cwd=ROOT):
    return command("git", *args, cwd=cwd)


@dataclasses.dataclass(frozen=True)
class Module:
    """One Go module of the SDK: its directory and module path."""

    directory: str
    path: str

    @property
    def tag_prefix(self):
        """The prefix of the tags of the module: its directory, as the repository lays it out."""
        return self.directory

    def tag(self, version):
        return f"{self.tag_prefix}/{version}"


@dataclasses.dataclass(frozen=True)
class Release:
    """A release tag of tt and the versions of the SDK it gives."""

    tag: str
    major: int
    minor: int
    patch: int
    # The pre-release suffix, rc.1, or "" for a stable release.
    pre: str

    @property
    def sdk_minor(self):
        """The minor of the SDK for the release: 300 for tt 3.0, 312 for tt 3.12."""
        return self.major * MINORS + self.minor

    @property
    def sdk_series(self):
        """The versions of the SDK of the minor of tt, v0.300 for tt 3.0."""
        return f"v0.{self.sdk_minor}"

    def sdk_version(self, patch):
        """The version of a module of the SDK with the patch, and the suffix of the release."""
        version = f"{self.sdk_series}.{patch}"
        return f"{version}-{self.pre}" if self.pre else version

    def sdk_patch(self, version):
        """The patch of a version of the SDK of this minor of tt, or None for another one."""
        match = re.fullmatch(rf"v0\.{self.sdk_minor}\.(\d+)(?:-.+)?", version or "")
        return int(match.group(1)) if match else None


def modules(root=ROOT):
    """Return the modules under sdk/, by directory, in the order of their go.mod paths."""
    found = {}
    for path in sorted((root / "sdk").rglob("go.mod")):
        match = MODULE.search(path.read_text())
        if match is None:
            raise SystemExit(f"{path}: no module path")
        relative = path.parent.relative_to(root).as_posix()
        module = Module(relative, match.group(1))
        if MAJOR.search(module.path):
            raise SystemExit(
                f"{path}: {module.path} has a major version in its path: "
                "the SDK is major version 0, released as sdk/<name>/v0.XYY.P "
                "under a path without /vN",
            )
        found[relative] = module
    return found


def release(tag):
    """Return the release of tt a tag names, refusing another tag."""
    match = RELEASE.fullmatch(tag)
    if match is None:
        raise SystemExit(f"{tag} is not a release tag of tt, vX.Y.Z[-PRE]")
    major, minor, patch = (int(part) for part in match.groups()[:3])
    pre = match.group(4) or ""
    if minor >= MINORS:
        raise SystemExit(
            f"{tag}: the minor of tt must be below {MINORS}, the SDK of tt vX.Y "
            f"is v0.XYY with XYY = X*{MINORS}+Y",
        )
    if pre and patch != 0:
        raise SystemExit(f"{tag}: a pre-release belongs to a new minor, v{major}.{minor}.0-{pre}")
    return Release(tag, major, minor, patch, pre)


def required(go_mod, module):
    """Return the version the go.mod requires of the module, or None."""
    for line in go_mod.read_text().splitlines():
        fields = line.split()
        if (
            len(fields) >= 2
            and fields[0] == module.path
            and "=>" not in line
            and not line.lstrip().startswith("//")
        ):
            return fields[1]
    return None


def blobs(root, revision, module, nested):
    """Return the id, mode and path of every file of a module at a revision.

    The files of the modules nested in its directory, sdk/build in sdk say,
    are not files of the module: Go leaves them out of it.
    """
    listed = git("ls-tree", "-r", revision, "--", module.directory, cwd=root)
    return [
        line
        for line in listed.splitlines()
        if not any(line.split("\t", 1)[1].startswith(f"{other}/") for other in nested)
    ]


def nested_in(module, found):
    """Return the directories of the modules nested in the directory of the module."""
    return [directory for directory in found if directory.startswith(f"{module.directory}/")]


def check_release(tag, root=ROOT):
    """Check that the SDK the tag releases is bound to the tags of its modules.

    Return the problems: a module whose version in the go.mod of the release
    is not its tag, a version of another minor of tt, or a tree that differs
    from the one the tag was made at.
    """
    version = release(tag)
    problems = []
    go_mod = root / "go.mod"
    found = modules(root)
    for module in found.values():
        wanted = required(go_mod, module)
        if wanted is None:
            problems.append(f"{module.directory}: go.mod does not require {module.path}")
            continue
        if version.pre:
            # A pre-release is tagged on the go.mod of the release exactly:
            # the stable version of the same minor is another release of the
            # SDK, tagged apart.
            exact = version.sdk_version(0)
            if wanted != exact:
                problems.append(
                    f"{module.directory}: go.mod requires {wanted}, "
                    f"and the pre-release {tag} tags it {exact}",
                )
                continue
        elif "-" in wanted:
            problems.append(
                f"{module.directory}: go.mod requires the pre-release {wanted}, "
                f"and the release {tag} is stable",
            )
            continue
        elif version.sdk_patch(wanted) is None:
            problems.append(
                f"{module.directory}: go.mod requires {wanted}, "
                f"and the SDK of the release {tag} is {version.sdk_series}.*",
            )
            continue
        problems += check_tag(root, module, wanted, nested_in(module, found))
    return problems


def check_tag(root, module, version, nested=()):
    """Check that the tag of the module exists and matches the released tree."""
    tag = module.tag(version)
    listed = git("tag", "--list", tag, cwd=root).split()
    if not listed:
        return [
            f"{module.directory}: {tag} is not a tag: publish.yml tags the SDK "
            f"on the tag of the release first, with sdk-release.yml",
        ]
    try:
        tagged = git("rev-parse", "--verify", f"refs/tags/{tag}^{{commit}}", cwd=root).strip()
    except subprocess.CalledProcessError as error:
        return [f"{module.directory}: {tag} cannot be resolved: {error.stderr.strip()}"]
    if blobs(root, tagged, module, nested) != blobs(root, "HEAD", module, nested):
        return [
            f"{module.directory}: the tree of the module in the release differs from "
            f"{tag}: move the version of the module in go.mod, or tag the change "
            "with sdk-release.yml",
        ]
    return []


def planned(tt_tag, root=ROOT):
    """Return the version each module gets with the release of tt, by directory.

    A module gets v0.XYY.P for tt vX.Y.Z. P is the patch of the version the
    module has in the go.mod while that version is of the same minor of tt:
    the patch grows only when the module changed, which bumps the go.mod. A
    new minor of tt gives every module its v0.XYY.0.

    A pre-release, vX.Y.0-rc.N, is the pre-release of a new minor only, and
    every module takes v0.XYY.0-rc.N, changed or not: a module of the release
    before the stable one has no version of that minor to keep.
    """
    version = release(tt_tag)
    go_mod = root / "go.mod"
    versions = {}
    for module in modules(root).values():
        patch = None if version.pre else version.sdk_patch(required(go_mod, module))
        versions[module.directory] = version.sdk_version(0 if patch is None else patch)
    return versions


def bump(tt_tag, root=ROOT):
    """Write the planned versions of the modules into the requires of every go.mod."""
    versions = planned(tt_tag, root)
    by_path = {module.path: versions[module.directory] for module in modules(root).values()}
    edited = []
    for path in go_mods(root):
        text = path.read_text()
        lines = []
        for line in text.splitlines(keepends=True):
            fields = line.split()
            if len(fields) >= 2 and fields[0] in by_path and "=>" not in line:
                version = by_path[fields[0]]
                if fields[1] != version:
                    line = line.replace(fields[0] + " " + fields[1], f"{fields[0]} {version}", 1)
            lines.append(line)
        new = "".join(lines)
        if new != text:
            path.write_text(new)
            edited.append(path.relative_to(root).as_posix())
    return edited


def go_mods(root=ROOT):
    """Return every go.mod of the repository, not those of test fixtures."""
    for path in sorted(root.rglob("go.mod")):
        # The directories inside the checkout, not those above it: a worktree
        # may live in .claude/worktrees of another checkout.
        parts = set(path.relative_to(root).parts)
        if {".git", ".claude", ".worktrees", "testdata", "vendor", "third_party"} & parts:
            continue
        yield path


def check_modules(tt_tag, root=ROOT):
    """Check that every go.mod requires the planned versions of the modules."""
    versions = planned(tt_tag, root)
    by_path = {module.path: versions[module.directory] for module in modules(root).values()}
    problems = []
    for path in go_mods(root):
        for line in path.read_text().splitlines():
            fields = line.split()
            if len(fields) >= 2 and fields[0] in by_path and "=>" not in line:
                version = by_path[fields[0]]
                if fields[1] != version:
                    problems.append(
                        f"{path.relative_to(root).as_posix()}: {fields[0]} at {fields[1]}, "
                        f"the release {tt_tag} gives it {version}",
                    )
    return problems


def create(tt_tag, push, root=ROOT):
    """Tag every module at its planned version and return the tags made.

    A tag that exists is kept when the module is the same as at the tag: an
    unchanged module of a patch release, or a run repeated after its tags were
    pushed. A module changed since its tag stops the run before any tag is
    made: a tag is never moved, so the module needs the next patch in go.mod.
    """
    versions = planned(tt_tag, root)
    found = modules(root)
    missing = []
    problems = []
    for module in found.values():
        tag = module.tag(versions[module.directory])
        if not git("tag", "--list", tag, cwd=root).split():
            missing.append(tag)
            continue
        problems += check_tag(root, module, versions[module.directory], nested_in(module, found))
    if problems:
        raise SystemExit("\n".join(problems))
    for tag in missing:
        git(
            "tag",
            "-a",
            tag,
            "-m",
            f"SDK of tt {tt_tag}",
            cwd=root,
        )
    if push and missing:
        git("push", "origin", *missing, cwd=root)
    return missing


def main(argv=None):
    parser = argparse.ArgumentParser(
        description=__doc__,
        formatter_class=argparse.RawDescriptionHelpFormatter,
    )
    sub = parser.add_subparsers(dest="check", required=True)
    for name, help_text in (
        ("plan", "the version each module gets with the release of tt"),
        ("bump", "write the planned versions into the go.mod files"),
        ("check-sdk", "check that the go.mod files require the planned versions"),
        ("create", "tag the modules at their planned versions"),
        ("check-release", "check that the release of tt is bound to the module tags"),
    ):
        command_parser = sub.add_parser(name, help=help_text)
        command_parser.add_argument("tag", help="the release tag of tt, vX.Y.Z")
        if name == "create":
            command_parser.add_argument(
                "--push",
                action="store_true",
                help="push the tags after making them",
            )
    args = parser.parse_args(argv)
    if args.check == "plan":
        for directory, version in planned(args.tag).items():
            print(f"{directory}\t{version}")
        return 0
    if args.check == "bump":
        for path in bump(args.tag):
            print(path)
        return 0
    if args.check == "check-sdk":
        problems = check_modules(args.tag)
    elif args.check == "create":
        for tag in create(args.tag, args.push):
            print(tag)
        return 0
    else:
        problems = check_release(args.tag)
    for problem in problems:
        print(problem, file=sys.stderr)
    return int(bool(problems))


if __name__ == "__main__":
    raise SystemExit(main())
