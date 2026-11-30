#!/usr/bin/env python3
"""Select the CI artifacts for the exact tree of a signed, merged release."""

import argparse
import json
import os
import re
import subprocess
import sys

WORKFLOW = ".github/workflows/ci.yml"


def github(path, paginate=False):
    repo = os.environ["GITHUB_REPOSITORY"]
    options = ["--paginate", "--slurp"] if paginate else []
    return json.loads(subprocess.check_output(["gh", "api", *options, f"repos/{repo}/{path}"]))


def matching_artifact(artifacts, tree, mode, run_attempt):
    prefix = re.compile(rf"go-release-{re.escape(tree)}-{re.escape(mode)}-([1-9][0-9]*)")
    matches = {}
    for artifact in artifacts:
        name = prefix.fullmatch(artifact["name"])
        if not name or artifact["expired"] or not re.fullmatch(r"sha256:[a-f0-9]{64}", artifact.get("digest") or ""):
            continue
        attempt = int(name[1])
        if attempt <= run_attempt:
            matches.setdefault(attempt, []).append(artifact["id"])
    for attempt in sorted(matches, reverse=True):
        if len(matches[attempt]) == 1:
            return matches[attempt][0]
    return None


def select(source, tree, mode, pr_only):
    repo_id = int(os.environ["GITHUB_REPOSITORY_ID"])
    commit = github(f"commits/{source}")
    if not commit["commit"]["verification"]["verified"] or commit["commit"]["tree"]["sha"] != tree:
        raise ValueError("release source is not a verified commit with the expected tree")
    pulls = github(f"commits/{source}/pulls?per_page=100", paginate=True)
    merged = [
        pr for page in pulls for pr in page
        if pr["merged_at"] and pr["merge_commit_sha"] == source
        and pr["base"]["ref"] == "main" and pr["base"]["repo"]["id"] == repo_id
        and (pr["head"]["repo"] or {}).get("id") == repo_id
    ]
    if len(merged) != 1:
        raise ValueError("expected one merged release PR from this repository into main")
    pr = merged[0]
    workflow_id = github("actions/workflows/ci.yml")["id"]
    candidates = [("pull_request", pr["head"]["sha"], pr["head"]["ref"])]
    if not pr_only:
        # Recover an expired artifact or a landing with a different tree using
        # CI on the same signed main commit.
        candidates.extend((event, source, "main") for event in ("push", "workflow_dispatch"))
    for event, head, branch in candidates:
        run_pages = github(
            f"actions/workflows/{workflow_id}/runs?head_sha={head}&event={event}&status=success&per_page=100",
            paginate=True,
        )
        for page in run_pages:
            for run in page["workflow_runs"]:
                if (run["path"].split("@")[0] != WORKFLOW or run["workflow_id"] != workflow_id
                        or run["head_sha"] != head or run["head_branch"] != branch or run["event"] != event
                        or run["status"] != "completed" or run["conclusion"] != "success"
                        or run["repository"]["id"] != repo_id or (run["head_repository"] or {}).get("id") != repo_id):
                    continue
                artifact_pages = github(f"actions/runs/{run['id']}/artifacts?per_page=100", paginate=True)
                artifacts = [artifact for page in artifact_pages for artifact in page["artifacts"]]
                artifact_id = matching_artifact(artifacts, tree, mode, run["run_attempt"])
                if artifact_id:
                    return {"run_id": run["id"], "artifact_id": artifact_id}
    raise ValueError("no retained successful CI artifacts for the reviewed tree")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", help="signed merge commit")
    parser.add_argument("tree", help="Git tree of the signed merge commit")
    parser.add_argument("--mode", choices=("public", "staged"), required=True)
    parser.add_argument("--pr-only", action="store_true", help="look for CI reuse from the PR")
    args = parser.parse_args()
    try:
        selected = select(args.source, args.tree, args.mode, args.pr_only)
    except (ValueError, subprocess.CalledProcessError) as error:
        sys.exit(f"select release artifacts: {error}")
    print(json.dumps(selected))


if __name__ == "__main__":
    main()
