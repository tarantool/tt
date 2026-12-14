"""Exercise the SDK tags of ci/sdk_tags.py without Go, network or tags pushed."""

import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from ci import sdk_tags

ROOT_MODULE = "github.com/tarantool/tt/sdk"

# The go.mod of every SDK module and of the root, as the release of v3.0.0
# leaves them: the modules at v0.300.0, the root requiring them.
SDK = {
    "sdk": {"require": []},
    "sdk/build": {"require": []},
    "sdk/connect": {"require": []},
    "sdk/cluster": {"require": ["sdk/connect"]},
    "sdk/backup": {"require": []},
    "sdk/dial": {"require": []},
    "sdk/fetch": {"require": []},
    "sdk/integrity": {"require": []},
    "sdk/tuple": {"require": []},
}


def module_path(directory):
    return f"github.com/tarantool/tt/{directory}"


class Tree:
    """A checkout of tt with the modules of the SDK and a root go.mod."""

    def __init__(self, temporary, modules=None, version="v0.300.0"):
        self.root = Path(temporary)
        # A runner has no git identity, and a commit or a tag needs one.
        self.identity = [
            "-c",
            "user.name=tt",
            "-c",
            "user.email=tt@example.com",
        ]
        self.modules = dict(SDK if modules is None else modules)
        (self.root / "go.mod").write_text(
            "module github.com/tarantool/tt/v3\n\ngo 1.27.4\n\nrequire (\n"
            + "".join(f"\t{module_path(directory)} {version}\n" for directory in self.modules)
            + ")\n\nreplace (\n"
            + "".join(
                f"\t{module_path(directory)} => ./{directory}\n" for directory in self.modules
            )
            + ")\n",
        )
        for directory, spec in self.modules.items():
            path = self.root / directory / "go.mod"
            path.parent.mkdir(parents=True, exist_ok=True)
            (path.parent / "module.go").write_text(f"package {path.parent.name}\n")
            path.write_text(
                f"module {module_path(directory)}\n\ngo 1.27.0\n\nrequire (\n"
                + "".join(f"\t{module_path(required)} {version}\n" for required in spec["require"])
                + ")\n",
            )
        # A module of tt that requires the SDK, as modules/aeon does.
        (self.root / "modules" / "aeon").mkdir(parents=True)
        (self.root / "modules" / "aeon" / "go.mod").write_text(
            "module github.com/tarantool/tt/modules/aeon\n\ngo 1.27.0\n\nrequire (\n"
            f"\t{module_path('sdk')} {version}\n"
            "\tgithub.com/stretchr/testify v1.11.1\n"
            ")\n",
        )
        # A fixture of a test: no module of tt, and not looked at.
        (self.root / "testdata" / "fixture").mkdir(parents=True)
        (self.root / "testdata" / "fixture" / "go.mod").write_text(
            f"module example.com/fixture\n\nrequire {module_path('sdk')} v0.0.0\n",
        )

    def git(self, *args, cwd=None):
        result = subprocess.run(
            ("git", *self.identity, *args),
            cwd=cwd or self.root,
            capture_output=True,
            text=True,
        )
        if result.returncode:
            raise subprocess.CalledProcessError(
                result.returncode,
                args,
                result.stdout,
                result.stderr,
            )
        return result.stdout

    def commit(self, message="change"):
        self.git("add", "-A")
        self.git("commit", "-qm", message)

    def tag(self, name):
        self.git("tag", "-a", name, "-m", name)

    def rewrite(self, directory, old, new, files=None):
        """Move the version of the module in directory in the go.mod files."""
        for path in files or self.go_mods():
            path.write_text(
                path.read_text().replace(
                    f"{module_path(directory)} {old}",
                    f"{module_path(directory)} {new}",
                ),
            )

    def go_mods(self):
        return [
            self.root / "go.mod",
            self.root / "modules" / "aeon" / "go.mod",
            *(self.root / directory / "go.mod" for directory in self.modules),
        ]


class ModulesTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.tree = Tree(temporary.name)

    def test_modules_are_found_by_their_go_mod_files(self):
        found = sdk_tags.modules(self.tree.root)
        self.assertEqual(set(found), set(SDK))
        self.assertEqual(found["sdk"].path, ROOT_MODULE)
        self.assertEqual(found["sdk/build"].path, "github.com/tarantool/tt/sdk/build")
        self.assertEqual(found["sdk/build"].tag("v0.300.1"), "sdk/build/v0.300.1")
        self.assertEqual(found["sdk"].tag("v0.300.0"), "sdk/v0.300.0")

    def test_a_module_with_a_major_version_in_its_path_stops_the_run(self):
        for suffix in ("/v3", "/v2", "/v0"):
            with self.subTest(suffix=suffix):
                path = self.tree.root / "sdk" / "tuple" / "go.mod"
                original = path.read_text()
                path.write_text(
                    original.replace(
                        f"module {module_path('sdk/tuple')}",
                        f"module {module_path('sdk/tuple')}{suffix}",
                    ),
                )
                with self.assertRaises(SystemExit) as raised:
                    sdk_tags.modules(self.tree.root)
                self.assertIn("major version 0", str(raised.exception))
                path.write_text(original)


class ReleaseVersionTest(unittest.TestCase):
    def test_the_minor_of_the_sdk_packs_the_major_and_minor_of_tt(self):
        for tag, series in (
            ("v3.0.0", "v0.300"),
            ("v3.0.7", "v0.300"),
            ("v3.1.0", "v0.301"),
            ("v3.12.0", "v0.312"),
            ("v3.99.4", "v0.399"),
            ("v4.0.0", "v0.400"),
            ("v10.5.0", "v0.1005"),
        ):
            with self.subTest(tag=tag):
                self.assertEqual(sdk_tags.release(tag).sdk_series, series)

    def test_a_minor_of_100_or_more_is_refused(self):
        for tag in ("v3.100.0", "v3.123.1", "v3.100.0-rc.1"):
            with self.subTest(tag=tag), self.assertRaises(SystemExit) as raised:
                sdk_tags.release(tag)
            self.assertIn("below 100", str(raised.exception))

    def test_another_tag_is_refused(self):
        for tag in ("sdk/v0.300.0", "3.0.0", "v3.0", "v3.0.0+build", "nightly"):
            with self.subTest(tag=tag), self.assertRaises(SystemExit):
                sdk_tags.release(tag)

    def test_the_patch_of_a_version_of_the_minor(self):
        version = sdk_tags.release("v3.1.2")
        self.assertEqual(version.sdk_patch("v0.301.4"), 4)
        self.assertEqual(version.sdk_patch("v0.301.0-rc.1"), 0)
        for other in ("v0.300.4", "v0.3010.4", "v3.1.4", "v0.0.0-0", None):
            with self.subTest(other=other):
                self.assertIsNone(version.sdk_patch(other))


class PlanTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.tree = Tree(temporary.name)

    def test_the_first_release_gives_every_module_its_version(self):
        self.assertEqual(
            set(sdk_tags.planned("v3.0.0", self.tree.root).values()),
            {"v0.300.0"},
        )

    def test_the_placeholders_of_the_repository_take_the_first_patch(self):
        # Before the first release the go.mod files require the SDK at
        # v0.0.0-0, which only the replace directives resolve.
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        tree = Tree(temporary.name, version="v0.0.0-0")
        self.assertEqual(set(sdk_tags.planned("v3.0.0", tree.root).values()), {"v0.300.0"})
        self.assertEqual(len(sdk_tags.check_modules("v3.0.0", tree.root)), 11)
        sdk_tags.bump("v3.0.0", tree.root)
        self.assertEqual(sdk_tags.check_modules("v3.0.0", tree.root), [])
        # The replace directives stay.
        self.assertIn(
            f"{module_path('sdk/connect')} => ./sdk/connect",
            (tree.root / "go.mod").read_text(),
        )

    def test_a_new_minor_gives_every_module_its_own(self):
        self.tree.rewrite("sdk/connect", "v0.300.0", "v0.300.3")
        for tag, version in (
            ("v3.1.0", "v0.301.0"),
            ("v3.12.0", "v0.312.0"),
            ("v4.0.0", "v0.400.0"),
        ):
            with self.subTest(tag=tag):
                self.assertEqual(
                    set(sdk_tags.planned(tag, self.tree.root).values()),
                    {version},
                )

    def test_the_patch_of_a_bumped_module_stays(self):
        self.tree.rewrite("sdk/connect", "v0.300.0", "v0.300.1")
        for tag in ("v3.0.0", "v3.0.5"):
            with self.subTest(tag=tag):
                versions = sdk_tags.planned(tag, self.tree.root)
                self.assertEqual(versions["sdk/connect"], "v0.300.1")
                self.assertEqual(versions["sdk/build"], "v0.300.0")

    def test_a_pre_release_gives_every_module_its_suffix(self):
        self.tree.rewrite("sdk/connect", "v0.300.0", "v0.300.3")
        for tag, version in (
            ("v3.1.0-rc.1", "v0.301.0-rc.1"),
            ("v3.0.0-rc.2", "v0.300.0-rc.2"),
            ("v3.12.0-alpha.1", "v0.312.0-alpha.1"),
            ("v4.0.0-rc.1", "v0.400.0-rc.1"),
        ):
            with self.subTest(tag=tag):
                self.assertEqual(set(sdk_tags.planned(tag, self.tree.root).values()), {version})

    def test_a_pre_release_of_a_patch_is_refused(self):
        with self.assertRaises(SystemExit) as raised:
            sdk_tags.planned("v3.0.1-rc.1", self.tree.root)
        self.assertIn("belongs to a new minor, v3.0.0-rc.1", str(raised.exception))

    def test_the_stable_release_after_a_pre_release_drops_the_suffix(self):
        self.tree.rewrite("sdk/connect", "v0.300.0", "v0.300.0-rc.1")
        versions = sdk_tags.planned("v3.0.0", self.tree.root)
        self.assertEqual(set(versions.values()), {"v0.300.0"})

    def test_another_release_tag_is_refused(self):
        with self.assertRaises(SystemExit):
            sdk_tags.planned("sdk/v0.300.0", self.tree.root)

    def test_a_minor_of_100_is_refused(self):
        with self.assertRaises(SystemExit):
            sdk_tags.planned("v3.100.0", self.tree.root)


class BumpTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.tree = Tree(temporary.name)

    def test_bump_writes_the_planned_version_everywhere(self):
        root = self.tree.root
        # The module sdk/connect changed in this release, so its patch is the
        # one its version in the go.mod names: the go.mod files that require
        # it follow when bump runs. Here only the go.mod of the root already
        # names the new patch, and bump leaves it where it is.
        root_go_mod = root / "go.mod"
        self.tree.rewrite("sdk/connect", "v0.300.0", "v0.300.1", [root_go_mod])
        changed = root_go_mod.read_text()
        self.assertEqual(sdk_tags.planned("v3.0.1", root)["sdk/connect"], "v0.300.1")
        # sdk/cluster requires sdk/connect too, and still names v0.300.0.
        self.assertEqual(sdk_tags.bump("v3.0.1", root), ["sdk/cluster/go.mod"])
        self.assertEqual(root_go_mod.read_text(), changed)
        self.assertIn(
            f"{module_path('sdk/connect')} v0.300.1",
            (root / "sdk" / "cluster" / "go.mod").read_text(),
        )
        self.assertEqual(sdk_tags.check_modules("v3.0.1", root), [])

    def test_bump_moves_every_module_to_a_new_minor(self):
        root = self.tree.root
        self.tree.rewrite("sdk/connect", "v0.300.0", "v0.300.2")
        edited = sdk_tags.bump("v3.1.0", root)
        self.assertEqual(
            edited,
            ["go.mod", "modules/aeon/go.mod", "sdk/cluster/go.mod"],
        )
        self.assertEqual(sdk_tags.check_modules("v3.1.0", root), [])
        self.assertNotIn("v0.300.", (root / "go.mod").read_text())

    def test_check_sdk_reports_a_go_mod_left_behind(self):
        aeon = self.tree.root / "modules" / "aeon" / "go.mod"
        self.tree.rewrite("sdk", "v0.300.0", "v0.300.1", [aeon])
        problems = sdk_tags.check_modules("v3.0.0", self.tree.root)
        self.assertEqual(len(problems), 1)
        self.assertIn("modules/aeon/go.mod", problems[0])
        self.assertIn("gives it v0.300.0", problems[0])

    def test_a_checkout_inside_a_skipped_directory_is_checked(self):
        # A worktree of tt may live in .claude/worktrees of another checkout:
        # the directories the check skips are those inside the checkout, not
        # the ones above it.
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        root = Path(temporary.name) / ".claude" / "worktrees" / "tt"
        root.mkdir(parents=True)
        tree = Tree(root)
        aeon = tree.root / "modules" / "aeon" / "go.mod"
        tree.rewrite("sdk", "v0.300.0", "v0.300.1", [aeon])
        problems = sdk_tags.check_modules("v3.0.0", tree.root)
        self.assertEqual(len(problems), 1)
        self.assertIn("modules/aeon/go.mod", problems[0])


class ReleaseTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.tree = Tree(temporary.name)
        self.tree.git("init", "-q")
        self.tree.commit("the release")
        self.tree.tag("v3.0.0")

    def create(self, tag="v3.0.0"):
        with patch.object(sdk_tags, "git", side_effect=self.tree.git):
            return sdk_tags.create(tag, push=False, root=self.tree.root)

    def check(self, tag="v3.0.0"):
        with patch.object(sdk_tags, "git", side_effect=self.tree.git):
            return sdk_tags.check_release(tag, root=self.tree.root)

    def test_the_tags_are_made_once_and_check_out(self):
        self.assertEqual(
            self.create(),
            [
                "sdk/backup/v0.300.0",
                "sdk/build/v0.300.0",
                "sdk/cluster/v0.300.0",
                "sdk/connect/v0.300.0",
                "sdk/dial/v0.300.0",
                "sdk/fetch/v0.300.0",
                "sdk/v0.300.0",
                "sdk/integrity/v0.300.0",
                "sdk/tuple/v0.300.0",
            ],
        )
        self.assertEqual(self.create(), [])
        self.assertEqual(self.check(), [])

    def test_the_first_release_tags_the_commit_of_the_tag_of_tt(self):
        # The tag of tt is pushed first, and no tag of the SDK exists yet:
        # publish.yml tags every module on the checkout of the tag.
        self.assertEqual(self.tree.git("tag", "--list", "sdk/*"), "")
        made = self.create()
        self.assertEqual(len(made), len(SDK))
        release = self.tree.git("rev-parse", "v3.0.0^{commit}").strip()
        for tag in made:
            self.assertEqual(self.tree.git("rev-parse", f"{tag}^{{commit}}").strip(), release)

    def test_a_release_without_the_tags_fails(self):
        problems = self.check()
        self.assertEqual(len(problems), len(SDK))
        self.assertIn("sdk/backup/v0.300.0 is not a tag", problems[0])
        self.assertIn("sdk/connect", " ".join(problems))

    def test_a_module_changed_after_its_tag_fails(self):
        self.create()
        path = self.tree.root / "sdk" / "connect" / "module.go"
        path.write_text("package connect // changed\n")
        self.tree.commit("a change")
        problems = self.check()
        # Only the tree of sdk/connect changed: sdk/connect is a module of
        # its own, and no file of the module sdk, whose directory holds it.
        self.assertEqual([problem.split(":")[0] for problem in problems], ["sdk/connect"])
        self.assertIn("differs from sdk/connect/v0.300.0", problems[0])

    def test_a_change_of_the_root_module_is_its_own(self):
        self.create()
        path = self.tree.root / "sdk" / "module.go"
        path.write_text("package sdk // changed\n")
        self.tree.commit("a change")
        problems = self.check()
        self.assertEqual([problem.split(":")[0] for problem in problems], ["sdk"])
        self.assertIn("differs from sdk/v0.300.0", problems[0])

    def test_a_patch_release_takes_the_tags_of_its_minor(self):
        # tt v3.0.1 changes sdk/connect only: the module and the go.mod files
        # requiring it move to v0.300.1, sdk/cluster with it, whose go.mod
        # changed, and the other modules keep the tags of v3.0.0.
        self.create()
        root = self.tree.root
        (root / "sdk" / "connect" / "module.go").write_text("package connect // changed\n")
        self.tree.rewrite("sdk/connect", "v0.300.0", "v0.300.1")
        self.tree.rewrite("sdk/cluster", "v0.300.0", "v0.300.1")
        self.tree.commit("the patch release")
        self.assertEqual(sdk_tags.check_modules("v3.0.1", root), [])
        self.assertEqual(
            sorted(self.create("v3.0.1")),
            ["sdk/cluster/v0.300.1", "sdk/connect/v0.300.1"],
        )
        self.tree.tag("v3.0.1")
        self.assertEqual(self.check("v3.0.1"), [])

    def test_a_patch_release_without_a_change_of_the_sdk_makes_no_tag(self):
        # tt v3.0.1 leaves the SDK alone: every module keeps its tag of v3.0.0,
        # and the run passes instead of stopping on the tags that exist.
        self.create()
        (self.tree.root / "main.go").write_text("package main // changed\n")
        self.tree.commit("the patch release")
        self.assertEqual(self.create("v3.0.1"), [])
        self.tree.tag("v3.0.1")
        self.assertEqual(self.check("v3.0.1"), [])

    def test_a_module_changed_since_its_tag_stops_the_run(self):
        # sdk/connect changed without the next patch in go.mod: its tag of
        # v3.0.0 would not hold the release, and no tag is made at all, even
        # for sdk/cluster, which did move to its next patch.
        self.create()
        root = self.tree.root
        (root / "sdk" / "connect" / "module.go").write_text("package connect // changed\n")
        (root / "sdk" / "cluster" / "module.go").write_text("package cluster // changed\n")
        self.tree.rewrite("sdk/cluster", "v0.300.0", "v0.300.1")
        self.tree.commit("the patch release")
        with self.assertRaises(SystemExit) as raised:
            self.create("v3.0.1")
        self.assertIn("sdk/connect: the tree of the module", str(raised.exception))
        self.assertNotIn("sdk/cluster", str(raised.exception))
        self.assertEqual(self.tree.git("tag", "--list", "sdk/cluster/v0.300.1"), "")

    def test_a_go_mod_of_another_minor_fails(self):
        self.create()
        self.tree.rewrite("sdk", "v0.300.0", "v0.301.0", [self.tree.root / "go.mod"])
        self.tree.commit("another minor")
        problems = self.check()
        self.assertEqual(
            problems,
            ["sdk: go.mod requires v0.301.0, and the SDK of the release v3.0.0 is v0.300.*"],
        )

    def test_a_stable_release_on_the_go_mod_of_a_pre_release_fails(self):
        self.create()
        self.tree.rewrite("sdk/dial", "v0.300.0", "v0.300.0-rc.1", [self.tree.root / "go.mod"])
        self.tree.commit("the go.mod of rc.1")
        self.assertEqual(
            self.check(),
            [
                "sdk/dial: go.mod requires the pre-release v0.300.0-rc.1, "
                "and the release v3.0.0 is stable",
            ],
        )

    def test_a_go_mod_of_the_scheme_of_tt_fails(self):
        self.tree.rewrite("sdk/tuple", "v0.300.0", "v3.0.0", [self.tree.root / "go.mod"])
        self.tree.commit("the version of tt")
        problems = self.check()
        self.assertIn(
            "sdk/tuple: go.mod requires v3.0.0, and the SDK of the release v3.0.0 is v0.300.*",
            problems,
        )


class PreReleaseTest(unittest.TestCase):
    """The rc.1 of tt v3.0.0 and the stable release after it."""

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.tree = Tree(temporary.name, version="v0.0.0-0")
        self.tree.git("init", "-q")
        self.tree.git("checkout", "-q", "-B", "v3")
        self.tree.commit("before the release")

    def call(self, function, tag, **kwargs):
        with patch.object(sdk_tags, "git", side_effect=self.tree.git):
            return function(tag, root=self.tree.root, **kwargs)

    def release(self, tag):
        """Bump the go.mod files to the release, commit, tag the SDK and tt."""
        self.assertTrue(sdk_tags.bump(tag, self.tree.root))
        self.assertEqual(sdk_tags.check_modules(tag, self.tree.root), [])
        self.tree.commit(tag)
        tags = self.call(sdk_tags.create, tag, push=False)
        self.tree.tag(tag)
        return tags

    def test_a_pre_release_tags_the_go_mod_of_the_release(self):
        tags = self.release("v3.0.0-rc.1")
        self.assertEqual(len(tags), len(SDK))
        self.assertIn("sdk/v0.300.0-rc.1", tags)
        self.assertIn("sdk/cluster/v0.300.0-rc.1", tags)
        self.assertIn(
            f"{module_path('sdk/connect')} v0.300.0-rc.1",
            (self.tree.root / "sdk" / "cluster" / "go.mod").read_text(),
        )
        self.assertEqual(self.call(sdk_tags.check_release, "v3.0.0-rc.1"), [])

    def test_the_two_versions_of_a_minor_do_not_stand_for_each_other(self):
        self.release("v3.0.0-rc.1")
        # The stable release needs its bump, and its tags.
        problems = self.call(sdk_tags.check_release, "v3.0.0")
        self.assertEqual(len(problems), len(SDK))
        self.assertIn("requires the pre-release v0.300.0-rc.1", problems[0])
        tags = self.release("v3.0.0")
        self.assertEqual(len(tags), len(SDK))
        self.assertIn("sdk/v0.300.0", tags)
        self.assertEqual(self.call(sdk_tags.check_release, "v3.0.0"), [])
        # And the pre-release does not pass on the go.mod of the stable one:
        # its tags carry the other version.
        problems = self.call(sdk_tags.check_release, "v3.0.0-rc.1")
        self.assertEqual(len(problems), len(SDK))
        self.assertIn(
            "go.mod requires v0.300.0, and the pre-release v3.0.0-rc.1 tags it v0.300.0-rc.1",
            problems[0],
        )

    def test_a_pre_release_of_a_patch_is_refused(self):
        with self.assertRaises(SystemExit):
            sdk_tags.release("v3.0.1-rc.1")
        with self.assertRaises(SystemExit):
            self.call(sdk_tags.check_release, "v3.0.1-rc.1")


if __name__ == "__main__":
    unittest.main()
