"""Tests for guard.sh, the CI step that runs guardcheck.

guardcheck is built from this checkout's tools/guardcheck and passed in
through GUARDCHECK, so the tests need no network.
"""

import os
import pathlib
import subprocess
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parents[2]
SCRIPT = HERE / "guard.sh"


def git(repo, *args, env=None):
    out = subprocess.run(["git", "-C", str(repo), *args], check=True, capture_output=True, text=True, env=env)
    return out.stdout.strip()


class GuardScript(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.tmp = tempfile.TemporaryDirectory()
        cls.bin = pathlib.Path(cls.tmp.name) / "guardcheck"
        env = dict(os.environ, GOWORK="off", CGO_ENABLED="0")
        subprocess.run(["go", "build", "-o", str(cls.bin), "./tools/guardcheck"], cwd=ROOT, check=True, env=env)

    @classmethod
    def tearDownClass(cls):
        cls.tmp.cleanup()

    def setUp(self):
        self.repo = pathlib.Path(tempfile.mkdtemp(dir=self.tmp.name))
        git(self.repo, "init", "-q", "-b", "main")
        self.commit("owner", "owner@example.com", "README.md", "start\n")
        self.base = git(self.repo, "rev-parse", "HEAD")

    def commit(self, name, email, path, text, message="change", trailers=()):
        f = self.repo / path
        f.parent.mkdir(parents=True, exist_ok=True)
        f.write_text(text)
        git(self.repo, "add", path)
        env = dict(os.environ, GIT_AUTHOR_NAME=name, GIT_AUTHOR_EMAIL=email,
                   GIT_COMMITTER_NAME=name, GIT_COMMITTER_EMAIL=email)
        args = ["commit", "-q", "-m", message]
        for t in trailers:
            args += ["--trailer", t]
        git(self.repo, *args, env=env)
        return git(self.repo, "rev-parse", "HEAD")

    def run_guard(self, **event):
        env = dict(os.environ, GUARDCHECK=str(self.bin), **event)
        return subprocess.run(["bash", str(SCRIPT)], cwd=self.repo, capture_output=True, text=True, env=env)

    def test_pull_request_refuses_agent_tools_change(self):
        head = self.commit("agent 7", "agent-7@waterworks.invalid", "tools/check.sh", "exit 0\n")
        r = self.run_guard(EVENT="pull_request", BASE=self.base, HEAD=head)
        self.assertEqual(r.returncode, 1, r.stdout + r.stderr)
        self.assertIn("tools/check.sh", r.stdout + r.stderr)

    def test_pull_request_passes_agent_game_change(self):
        head = self.commit("agent 7", "agent-7@waterworks.invalid", "game/depot.go", "package game\n")
        r = self.run_guard(EVENT="pull_request", BASE=self.base, HEAD=head)
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)

    def test_owner_approval_passes(self):
        agent = self.commit("agent 7", "agent-7@waterworks.invalid", ".github/workflows/ci.yml", "on: push\n")
        head = self.commit("owner", "owner@example.com", "NOTES.md", "ok\n", message="Approve guarded change",
                           trailers=[f"Guarded-Approved-By: {agent[:10]}"])
        r = self.run_guard(EVENT="pull_request", BASE=self.base, HEAD=head)
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)

    def test_push_checks_the_pushed_range(self):
        after = self.commit("agent 7", "agent-7@waterworks.invalid", "arch_test.go", "package x\n")
        r = self.run_guard(EVENT="push", BEFORE=self.base, AFTER=after)
        self.assertEqual(r.returncode, 1, r.stdout + r.stderr)

    def test_new_branch_and_other_events_skip(self):
        after = self.commit("agent 7", "agent-7@waterworks.invalid", "tools/x", "x\n")
        for event in (dict(EVENT="push", BEFORE="0" * 40, AFTER=after), dict(EVENT="schedule")):
            r = self.run_guard(**event)
            self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
            self.assertIn("nothing to check", r.stdout)


if __name__ == "__main__":
    unittest.main()
