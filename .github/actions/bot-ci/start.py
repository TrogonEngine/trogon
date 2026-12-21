"""Start only the CI run belonging to a PR just generated on trusted main.

Never check out PR code here. This job can start Actions runs but cannot
write repository contents, submit PR reviews, merge changes or tag releases.
"""
import json
import os
import re
import subprocess
import time

BOT = "github-actions[bot]"
RELEASE = "release/next"
PLUGINS = "deps/plugin-versions"


def api(endpoint):
    return json.loads(subprocess.check_output(["gh", "api", endpoint], text=True))


def verify(repo, base, branch, head):
    if not repo.startswith("TrogonEngine/") or not re.fullmatch("[0-9a-f]{40}", head):
        raise ValueError("unexpected repository or commit")
    if branch != RELEASE and not (branch == PLUGINS and repo == "TrogonEngine/trogon"):
        raise ValueError("unexpected generated branch")
    pulls = api(f"repos/{repo}/pulls?state=open&base=main&head=TrogonEngine:{branch}")
    if len(pulls) != 1:
        raise ValueError("expected a single open generated PR")
    pr = api(f"repos/{repo}/pulls/{pulls[0]['number']}")
    if (pr["state"] != "open" or pr["user"]["login"] != BOT or pr["head"]["repo"]["full_name"] != repo
            or pr["head"]["ref"] != branch or pr["head"]["sha"] != head
            or pr["base"]["ref"] != "main" or pr["base"]["sha"] != base
            or pr["commits"] != 1 or pr["changed_files"] not in (1, 2)):
        raise ValueError("PR does not match the generated change")
    commit = api(f"repos/{repo}/commits/{head}")
    if [p["sha"] for p in commit["parents"]] != [base]:
        raise ValueError("generated commit is not based on tested main")
    files = commit["files"]
    names = {f["filename"] for f in files}
    allowed = (names == {"VERSION", "CHANGELOG.md"} if branch == RELEASE
               else names <= {"go.mod", "go.sum"})
    if not allowed or len(files) != pr["changed_files"] or any(f["status"] != "modified" for f in files):
        raise ValueError("unexpected generated files")
    return pr["number"]


def start(repo, base, branch, head):
    number = verify(repo, base, branch, head)
    endpoint = f"repos/{repo}/actions/workflows/ci.yml/runs?event=pull_request&head_sha={head}"
    # GitHub can take a few seconds to create the run after the push.
    for attempt in range(13):
        if attempt:
            time.sleep(5)
        for run in api(endpoint)["workflow_runs"]:
            if (run["event"] != "pull_request" or run["path"] != ".github/workflows/ci.yml"
                    or run["actor"]["login"] != BOT or run["head_repository"]["full_name"] != repo
                    or run["head_branch"] != branch or run["head_sha"] != head
                    or [pr["number"] for pr in run["pull_requests"]] != [number]):
                continue
            if run["conclusion"] == "action_required" or run["status"] == "action_required":
                if verify(repo, base, branch, head) != number:
                    raise ValueError("generated PR changed")
                subprocess.run(["gh", "api", "--method", "POST",
                                f"repos/{repo}/actions/runs/{run['id']}/approve"], check=True)
                print("Started CI for", repo, number, head)
                return
            if run["status"] in ("queued", "in_progress", "completed"):
                print("CI already started for", repo, number, head)
                return
    raise RuntimeError(f"No matching CI run for {repo}#{number} at {head}. Check Actions manually.")


if __name__ == "__main__":
    env = os.environ
    if env["GITHUB_REF"] != "refs/heads/main" or env["GITHUB_EVENT_NAME"] not in (
            "push", "schedule", "workflow_dispatch"):
        raise ValueError("only trusted main jobs may start generated checks")
    start(env["GITHUB_REPOSITORY"], env["GITHUB_SHA"], env["BOT_BRANCH"], env["BOT_HEAD"])
