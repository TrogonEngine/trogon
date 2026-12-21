import unittest
from unittest.mock import patch

import start

REPO = "TrogonEngine/trogon"
HEAD = "a" * 40
BASE = "b" * 40


class GeneratedChecks(unittest.TestCase):
    def setUp(self):
        self.pr = dict(number=15, state="open", user=dict(login=start.BOT), commits=1, changed_files=2,
                       head=dict(repo=dict(full_name=REPO), ref=start.RELEASE, sha=HEAD),
                       base=dict(ref="main", sha=BASE))
        self.commit = dict(parents=[dict(sha=BASE)], files=[
            dict(filename=f, status="modified") for f in ("VERSION", "CHANGELOG.md")])
        self.run = dict(id=123, event="pull_request", path=".github/workflows/ci.yml",
                        actor=dict(login=start.BOT), head_repository=dict(full_name=REPO),
                        head_branch=start.RELEASE, head_sha=HEAD, pull_requests=[dict(number=15)],
                        status="completed", conclusion="action_required")
        self.post = self.enterContext(patch("start.subprocess.run"))
        self.enterContext(patch("start.time.sleep"))

    def check(self, responses=None):
        pair = [[self.pr], self.pr, self.commit]
        runs = {"workflow_runs": [self.run]}
        with patch("start.api", side_effect=responses or [*pair, runs, *pair]):
            start.start(REPO, BASE, self.run["head_branch"], HEAD)

    def test_approve_only_exact_run(self):
        self.check()
        self.post.assert_called_once_with(
            ["gh", "api", "--method", "POST", f"repos/{REPO}/actions/runs/123/approve"], check=True)

    def test_plugins(self):
        self.pr["head"]["ref"] = self.run["head_branch"] = start.PLUGINS
        self.commit["files"][0]["filename"] = "go.mod"
        self.commit["files"][1]["filename"] = "go.sum"
        self.check()
        self.post.assert_called_once()

    def test_running(self):
        self.run.update(status="in_progress", conclusion=None)
        self.check()
        self.post.assert_not_called()

    def test_reject_untrusted_pr(self):
        for field, value in [("user", dict(login="someone")), ("commits", 2),
                             ("base", dict(ref="main", sha=HEAD)),
                             ("head", dict(repo=dict(full_name="fork/repo")))]:
            with patch.dict(self.pr, {field: value}), self.assertRaises(ValueError):
                self.check()
        self.commit["files"][0]["filename"] = ".github/workflows/ci.yml"
        with self.assertRaises(ValueError):
            self.check()
        self.post.assert_not_called()

    def test_stale_or_unrelated_run(self):
        for field, value in [("actor", dict(login="someone")), ("head_sha", BASE),
                             ("path", "other.yml"), ("pull_requests", []), ("event", "push")]:
            with patch.dict(self.run, {field: value}), self.assertRaises(RuntimeError):
                self.check([[self.pr], self.pr, self.commit] + [{"workflow_runs": [self.run]}] * 13)
        self.post.assert_not_called()

    def test_changed_head(self):
        changed = dict(self.pr, head=dict(self.pr["head"], sha="f" * 40))
        with self.assertRaises(ValueError):
            self.check([[self.pr], self.pr, self.commit, {"workflow_runs": [self.run]}, [changed], changed])
        self.post.assert_not_called()
