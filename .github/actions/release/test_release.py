"""Use real local remotes for the publish transaction. Only GitHub is mocked."""

import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import release as r

SDK = "TrogonEngine/trogon"
OLD = "v0.1.0-alpha.1"
NEW = "v0.1.0-alpha.2"


def pull(sha="a", title="Feature", labels=(), number=1):
    return dict(merge_commit_sha=sha, merged_at="today", base={"ref": "main"},
                number=number, title=title, labels=[{"name": label} for label in labels])


class Rules(unittest.TestCase):
    def test_channels_and_stable(self):
        for channel in ["alpha", "beta", "rc"]:
            self.assertEqual(r.advance("v0.2.0-" + channel + ".9", ["Breaking changes"]),
                             "v0.2.0-" + channel + ".10")
        self.assertEqual(r.advance("v0.3.5", ["Breaking changes"]), "v0.4.0")
        self.assertEqual(r.advance("v1.3.5", ["Added", "Fixed"]), "v1.4.0")
        self.assertEqual(r.advance("v1.3.5", ["Fixed"]), "v1.3.6")
        for bad in ["v1.0.0", "v0.1.01", "v0.1.0-alpha.0", "trunk"]:
            with self.assertRaises(ValueError):
                r.advance(bad, ["Breaking changes"])

    def test_pr_selection(self):
        prs = [pull("a", "Fix a race", ["Bug"]), pull("a", "Fix a race"),
               pull("b", labels=["skip-release"]), pull("c", number=3, labels=["feature"]),
               pull("d", number=4), pull("e", number=5), pull("old", number=6)]
        prs[4]["merged_at"] = None
        prs[5]["base"]["ref"] = "other"
        changes = r.collect(SDK, [("a", "fix: squash"), ("b", "feat: skipped"),
                                  ("c", "Merge pull request #3"), ("d", ""), ("e", "")], prs)
        self.assertEqual(list(changes), ["Fixed", "Added"])
        self.assertEqual(len(changes["Fixed"]), 1)
        self.assertIn("/pull/1", changes["Fixed"][0])
        self.assertIn("/pull/3", changes["Added"][0])

    def test_preview_unpushed_commit(self):
        with patch.object(r, "api_pages") as api:
            result = r.collect(SDK, [("new", "fix: local change"), ("a", "merge")], [pull()])
        api.assert_not_called()
        self.assertIn("Fixed", result)

    def test_rebase_and_direct(self):
        with patch.object(r, "api_pages", side_effect=[[pull()], [], []]):
            result = r.collect(SDK, [("a", "feat: last"), ("b", "fix: part of PR"),
                                     ("c", "chore(deps): bump pins"), ("d", "ci: hidden"),
                                     ("e", "feat(api)!: new API")], [pull()])
        self.assertEqual(list(result), ["Changed", "Dependencies", "Breaking changes"])

    def test_titles_are_data(self):
        title = r.safe_title("A\n## B <img> [link](https://example.org) @team")
        self.assertIn(r"\[link\]", title)
        for forbidden in ["\n", "<", "@team"]:
            self.assertNotIn(forbidden, title)


class Transaction(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.addCleanup(os.chdir, os.getcwd())
        os.chdir(tmp.name)
        r.git("init", "--quiet", "--bare", "remote")
        os.mkdir("repo")
        os.chdir("repo")
        r.git("init", "--quiet", "-b", "main")
        r.git("config", "user.name", "Test")
        r.git("config", "user.email", "test@example.invalid")
        r.git("remote", "add", "origin", "../remote")
        Path("VERSION").write_text(OLD + "\n")
        Path("CHANGELOG.md").write_text(r.CHANGELOG + "## " + OLD + " - 2026-01-01\n\nInitial\n")
        r.git("add", ".")
        r.git("commit", "-m", "initial")
        r.git("tag", OLD)
        r.git("commit", "--allow-empty", "-m", "Merge pull request #7")
        r.git("push", "-q", "origin", "main", "--tags")
        self.head = r.git("rev-parse", "HEAD")
        self.pr = pull(self.head, "Speed up loading", ["performance"], 7)
        self.published = []
        self.pages = patch.object(r, "api_pages", side_effect=self.api).start()
        self.publish = patch.object(r, "publish_notes").start()
        self.addCleanup(patch.stopall)

    def api(self, repo, endpoint):
        if endpoint.startswith("releases?"):
            return self.published
        self.assertTrue(endpoint.startswith("pulls?"))
        return [self.pr]

    def remote(self, ref):
        return r.git("--git-dir=../remote", "rev-parse", ref + "^{commit}")

    def test_preview_publish_retry(self):
        r.release(SDK, False)
        self.assertEqual(r.git("rev-parse", "HEAD"), self.head)
        self.publish.side_effect = OSError("offline")
        with self.assertRaises(OSError):
            r.release(SDK, True)
        body = self.publish.call_args.args[-1]
        self.assertIn("### Performance", body)
        self.assertIn("/pull/7", body)
        self.assertIn(body, Path("CHANGELOG.md").read_text())
        self.assertEqual(Path("VERSION").read_text().strip(), NEW)
        head = self.remote("main")
        self.assertEqual(self.remote(NEW), head)
        self.assertEqual(self.remote("tools/lint/" + NEW), head)
        self.publish.reset_mock(side_effect=True)
        r.release(SDK, True)
        self.publish.assert_called_once_with(SDK, NEW, body)
        self.published.append({"tag_name": NEW})
        r.release(SDK, True)
        self.assertEqual(self.publish.call_count, 1)
        self.assertEqual(self.remote("main"), head)

    def test_plugin(self):
        r.release("TrogonEngine/text", True)
        self.assertEqual(self.remote(NEW), self.remote("main"))
        self.assertFalse(r.git("tag", "-l", "tools/lint/*"))

    def test_skip_and_stale(self):
        self.pr["labels"] = [{"name": "skip-changelog"}]
        r.release(SDK, True)
        self.pr["labels"] = []
        r.git("--git-dir=../remote", "update-ref", "refs/heads/main", OLD)
        r.release(SDK, True)
        self.publish.assert_not_called()
        self.assertEqual(r.git("rev-parse", "HEAD"), self.head)

    def test_conflicting_nested_tag(self):
        r.git("--git-dir=../remote", "update-ref", "refs/tags/tools/lint/" + NEW, OLD)
        with self.assertRaises(subprocess.CalledProcessError):
            r.release(SDK, True)
        self.assertEqual(self.remote("main"), self.head)
        self.assertFalse(r.git("--git-dir=../remote", "tag", "-l", NEW))
        self.publish.assert_not_called()
