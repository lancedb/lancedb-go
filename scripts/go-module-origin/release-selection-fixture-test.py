#!/usr/bin/env python3
"""Exercise artifact promotion with GitHub API-shaped fixtures."""

import importlib.util
import os
from pathlib import Path
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location(
    "release_selection", Path(__file__).with_name("select-release-artifacts.py")
)
selection = importlib.util.module_from_spec(spec)
spec.loader.exec_module(selection)

SOURCE = "a" * 40
PR_HEAD = "b" * 40
TREE = "c" * 40
REPO = {"id": 42}


def run(run_id, event="pull_request", **overrides):
    return {
        "id": run_id, "path": ".github/workflows/ci.yml", "workflow_id": 11,
        "head_sha": PR_HEAD if event == "pull_request" else SOURCE,
        "head_branch": "release-branch" if event == "pull_request" else "main",
        "event": event, "status": "completed", "conclusion": "success", "run_attempt": 2,
        "repository": REPO, "head_repository": REPO, **overrides,
    }


def artifact(artifact_id, tree=TREE, mode="staged", attempt=1, expired=False):
    return {
        "id": artifact_id, "name": f"go-release-{tree}-{mode}-{attempt}",
        "expired": expired, "digest": "sha256:" + "0" * 64,
    }


class ReleaseSelectionTests(unittest.TestCase):
    def setUp(self):
        self.commit = {"commit": {"verification": {"verified": True}, "tree": {"sha": TREE}}}
        self.pr = {
            "merged_at": "2026-01-01T00:00:00Z", "merge_commit_sha": SOURCE,
            "base": {"repo": REPO, "ref": "main"},
            "head": {"repo": REPO, "ref": "release-branch", "sha": PR_HEAD},
        }
        self.runs = {"pull_request": [], "push": [], "workflow_dispatch": []}
        self.artifacts = {}
        token = patch.dict(os.environ, {"GITHUB_REPOSITORY_ID": str(REPO["id"])})
        mock_api = patch.object(selection, "github", side_effect=self.api)
        self.addCleanup(token.stop)
        self.addCleanup(mock_api.stop)
        token.start()
        mock_api.start()

    def api(self, path, paginate=False):
        if path == f"commits/{SOURCE}":
            return self.commit
        if path == f"commits/{SOURCE}/pulls?per_page=100" and paginate:
            return [[self.pr]]
        if path == "actions/workflows/ci.yml":
            return {"id": 11}
        for event, runs in self.runs.items():
            if f"&event={event}&" in path and paginate:
                return [{"workflow_runs": runs}]
        for run_id, artifacts in self.artifacts.items():
            if path == f"actions/runs/{run_id}/artifacts?per_page=100" and paginate:
                return [{"artifacts": artifacts}]
        self.fail(f"unexpected GitHub API request {path}")

    def test_signed_squash_reuses_only_successful_same_tree_pr_stage(self):
        self.runs["pull_request"] = [
            run(1, head_repository={"id": 43}),
            run(2, path=".github/workflows/other.yml"),
            run(3, conclusion="failure"),
            run(4, head_sha=SOURCE),
            run(5),
        ]
        self.artifacts[5] = [artifact(50, tree="d" * 40), artifact(51), artifact(52, attempt=2, expired=True)]
        self.assertEqual(selection.select(SOURCE, TREE, "staged", True), {"run_id": 5, "artifact_id": 51})

    def test_same_tree_from_staging_does_not_prove_public_resolution(self):
        self.runs["pull_request"] = [run(5)]
        self.artifacts[5] = [artifact(51)]
        self.runs["push"] = [run(6, "push")]
        self.artifacts[6] = [artifact(61, mode="public")]
        with self.assertRaisesRegex(ValueError, "no retained successful CI artifacts"):
            selection.select(SOURCE, TREE, "public", True)
        self.assertEqual(selection.select(SOURCE, TREE, "public", False), {"run_id": 6, "artifact_id": 61})

    def test_expired_pr_stage_can_be_restaged_on_signed_main(self):
        self.runs["pull_request"] = [run(5)]
        self.artifacts[5] = [artifact(51, expired=True)]
        self.runs["workflow_dispatch"] = [run(6, "workflow_dispatch", head_branch="unmerged"), run(7, "workflow_dispatch")]
        self.artifacts[7] = [artifact(71, attempt=2)]
        with self.assertRaisesRegex(ValueError, "no retained successful CI artifacts"):
            selection.select(SOURCE, TREE, "staged", True)
        self.assertEqual(selection.select(SOURCE, TREE, "staged", False), {"run_id": 7, "artifact_id": 71})

    def test_unsigned_or_unassociated_source_is_rejected(self):
        self.commit["commit"]["verification"]["verified"] = False
        with self.assertRaisesRegex(ValueError, "verified commit"):
            selection.select(SOURCE, TREE, "staged", False)
        self.commit["commit"]["verification"]["verified"] = True
        self.pr["merge_commit_sha"] = PR_HEAD
        with self.assertRaisesRegex(ValueError, "merged release PR"):
            selection.select(SOURCE, TREE, "staged", False)


if __name__ == "__main__":
    unittest.main()
