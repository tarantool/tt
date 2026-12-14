"""Check the job graph of the release workflows: the SDK is tagged before tt is released."""

import re
import unittest
from pathlib import Path

import yaml

WORKFLOWS = Path(__file__).resolve().parents[1] / ".github" / "workflows"

STATUS_FUNCTIONS = re.compile(r"\b(success|failure|always|cancelled)\(\)")


def load(name):
    workflow = yaml.safe_load((WORKFLOWS / name).read_text())
    # YAML 1.1 reads the key on as true.
    workflow["on"] = workflow.pop(True)
    return workflow


def needs(job):
    value = job.get("needs", [])
    return [value] if isinstance(value, str) else value


def expression(text):
    text = str(text).strip()
    if text.startswith("${{") and text.endswith("}}"):
        text = text[3:-2]
    return text.strip()


def evaluate(condition, ref, results, cancelled, succeeded):
    """Evaluate the if of a job: the few functions and contexts the release graph uses."""
    text = re.sub(r"needs\.([\w-]+)\.result", lambda match: f"result({match[1]!r})", condition)
    text = re.sub(r"github\.ref\b(?!_)", "ref", text)
    text = text.replace("&&", " and ").replace("||", " or ")
    text = re.sub(r"!(?!=)", " not ", text)
    names = {
        "result": results.__getitem__,
        "ref": ref,
        "success": lambda: succeeded,
        "cancelled": lambda: cancelled,
        "startsWith": lambda value, prefix: value.startswith(prefix),
        "__builtins__": {},
    }
    return eval(text, names)  # The conditions of this repository, nothing else.


def run(workflow, ref, outcomes=None, cancelled=False):
    """Return the result of every job of the workflow, as GitHub decides it.

    A job runs when its if holds. An if without a status function has
    success() added, and success() holds when every job before it, not only
    those it needs, succeeded. outcomes gives the result of a job that runs,
    success by default; a cancelled run cancels every job not started yet.
    """
    jobs = workflow["jobs"]
    outcomes = outcomes or {}
    results = {}

    def ancestors(name):
        found = set()
        for need in needs(jobs[name]):
            found |= {need, *ancestors(need)}
        return found

    while len(results) < len(jobs):
        for name, job in jobs.items():
            if name in results or any(need not in results for need in needs(job)):
                continue
            condition = expression(job.get("if", "success()"))
            if not STATUS_FUNCTIONS.search(condition):
                condition = f"success() && ({condition})"
            succeeded = not cancelled and all(
                results[other] == "success" for other in ancestors(name)
            )
            if evaluate(condition, ref, results, cancelled, succeeded):
                results[name] = outcomes.get(name, "success")
            else:
                results[name] = "skipped"
    return results


class PublishTest(unittest.TestCase):
    def setUp(self):
        self.publish = load("publish.yml")
        self.sdk_release = load("sdk-release.yml")

    def test_a_release_tags_the_sdk_before_anything_else(self):
        self.assertEqual(
            run(self.publish, "refs/tags/v3.0.1"),
            {
                "sdk": "success",
                "validate-tag": "success",
                "packages": "success",
                "draft-release": "success",
            },
        )

    def test_a_failed_tagging_of_the_sdk_stops_the_release(self):
        for outcome in ("failure", "cancelled"):
            with self.subTest(outcome=outcome):
                self.assertEqual(
                    run(self.publish, "refs/tags/v3.0.1", {"sdk": outcome}),
                    {
                        "sdk": outcome,
                        "validate-tag": "skipped",
                        "packages": "skipped",
                        "draft-release": "skipped",
                    },
                )

    def test_a_cancelled_run_starts_nothing(self):
        results = run(self.publish, "refs/tags/v3.0.1", cancelled=True)
        self.assertEqual(set(results.values()), {"skipped"})

    def test_a_branch_builds_the_packages_without_the_sdk(self):
        for ref in ("refs/heads/master", "refs/heads/v3"):
            with self.subTest(ref=ref):
                self.assertEqual(
                    run(self.publish, ref),
                    {
                        "sdk": "skipped",
                        "validate-tag": "success",
                        "packages": "success",
                        "draft-release": "skipped",
                    },
                )

    def test_every_job_waits_for_the_sdk(self):
        jobs = self.publish["jobs"]
        waiting = {"sdk"}
        for name in ("validate-tag", "packages", "draft-release"):
            self.assertTrue(set(needs(jobs[name])) & waiting, name)
            waiting.add(name)

    def test_the_sdk_job_tags_the_release_of_the_tag(self):
        job = self.publish["jobs"]["sdk"]
        self.assertEqual(job["uses"], "./.github/workflows/sdk-release.yml")
        self.assertEqual(expression(job["with"]["tt-version"]), "github.ref_name")
        self.assertEqual(job["permissions"], {"contents": "write"})
        # The other jobs keep the read only token of the workflow.
        self.assertEqual(self.publish["permissions"], {"contents": "read"})
        self.assertEqual(self.publish["jobs"]["validate-tag"].get("permissions"), None)

    def test_the_tags_of_the_sdk_start_no_release(self):
        self.assertEqual(self.publish["on"]["push"]["tags"], ["v*"])

    def test_a_release_is_not_cancelled_halfway(self):
        cancel = expression(self.publish["concurrency"]["cancel-in-progress"])
        self.assertIn("!startsWith(github.ref, 'refs/tags/')", cancel)

    def test_sdk_release_runs_by_hand_and_called_alike(self):
        triggers = self.sdk_release["on"]
        self.assertEqual(
            triggers["workflow_call"]["inputs"],
            triggers["workflow_dispatch"]["inputs"],
        )
        inputs = triggers["workflow_call"]["inputs"]
        self.assertEqual(inputs["tt-version"]["required"], True)
        self.assertEqual(inputs["allow-incompatible-sdk"]["type"], "boolean")
        self.assertEqual(inputs["allow-incompatible-sdk"]["default"], False)

    def test_sdk_release_has_a_concurrency_group_of_its_own(self):
        # Called, github.workflow is the name of the caller.
        group = self.sdk_release["concurrency"]["group"]
        self.assertNotIn("github.workflow", group)
        self.assertTrue(group.startswith("sdk-release-"), group)

    def test_sdk_release_checks_the_commit_before_it_tags(self):
        steps = [step.get("name") for step in self.sdk_release["jobs"]["sdk"]["steps"]]
        self.assertLess(steps.index("Check the commit to tag"), steps.index("Tag the modules"))
        self.assertLess(
            steps.index("Check the SDK API against the release before"),
            steps.index("Tag the modules"),
        )


if __name__ == "__main__":
    unittest.main()
