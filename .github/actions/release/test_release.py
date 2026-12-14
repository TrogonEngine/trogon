"""Use real local remotes for the publish transaction. Only GitHub is mocked;
the fake merges release PRs inside the local bare remote like GitHub does."""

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

    def test_release_pr_is_not_a_change(self):
        prs = [pull("m", "chore(release): v0.1.0-alpha.3", number=8), pull("f", "fix: x", number=9)]
        result = r.collect(SDK, [("f", "Merge pull request #9"), ("m", "Merge pull request #8")], prs)
        self.assertEqual(list(result), ["Fixed"])
        self.assertEqual(r.collect(SDK, [("m", "Merge pull request #8")], prs[:1]), {})

    def test_titles_are_data(self):
        title = r.safe_title("A\n## B <img> [link](https://example.org) @team")
        self.assertIn(r"\[link\]", title)
        for forbidden in ["\n", "<", "@team"]:
            self.assertNotIn(forbidden, title)


class FakeGitHub:
    """Pull requests on top of the local bare remote."""

    def __init__(self, case):
        self.case = case
        self.prs = {}
        self.refuse_create = self.refuse_merge = None
        self.on_poll = self.on_merge = None

    def git(self, *args):
        return r.git("--git-dir=../remote", "-c", "user.name=GitHub",
                     "-c", "user.email=noreply@github.invalid", *args)

    def add(self, branch, login=r.BOT):
        number = 100 + len(self.prs)
        self.prs[number] = dict(number=number, user={"login": login}, head=branch,
                                state="open", merged=False)
        return self.prs[number]

    def open(self, branch):
        return [pr for pr in self.prs.values() if pr["state"] == "open" and pr["head"] == branch]

    def __call__(self, repo, method, endpoint, **fields):
        if method == "GET" and endpoint.startswith("pulls?"):
            branch = endpoint.split("head=", 1)[1].split(":", 1)[1]
            return self.open(branch)
        if method == "POST":
            self.case.assertEqual(fields["base"], "main")
            if self.refuse_create:
                raise r.GitHubError(self.refuse_create)
            pr = self.add(fields["head"])
            pr["title"] = fields["title"]
            return pr
        number = int(endpoint.split("/")[1])
        pr = self.prs[number]
        if method == "GET":
            if self.on_poll:
                self.on_poll()
            return {"mergeable": True}
        if method == "PATCH":
            pr["state"] = fields["state"]
            return pr
        self.case.assertEqual((method, fields["merge_method"]), ("PUT", "merge"))
        if self.refuse_merge:
            raise r.GitHubError(self.refuse_merge)
        tip = self.git("rev-parse", "refs/heads/" + pr["head"])
        self.case.assertEqual(fields["sha"], tip)
        if self.on_merge:
            self.on_merge()
        main = self.git("rev-parse", "refs/heads/main")
        tree = self.git("merge-tree", "--write-tree", main, tip)
        merge = self.git("commit-tree", tree, "-p", main, "-p", tip,
                         "-m", f"Merge pull request #{number} from TrogonEngine/{pr['head']}")
        self.git("update-ref", "refs/heads/main", merge)
        pr.update(state="closed", merged=True, merge_commit_sha=merge)
        return {"sha": merge, "merged": True}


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
        self.hub = FakeGitHub(self)
        patch.object(r, "github", self.hub).start()
        patch.object(r, "wait_mergeable", side_effect=lambda repo, n: self.hub(repo, "GET", f"pulls/{n}")).start()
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

    def remote_refs(self, pattern):
        return r.git("--git-dir=../remote", "for-each-ref", "--format=%(refname)", pattern)

    def fresh(self):
        # Every CI run starts from a new checkout of main.
        r.git("fetch", "-q", "origin", "main")
        r.git("checkout", "-q", "--detach", "FETCH_HEAD")

    def push_main(self, message):
        clone = self.hub.git("commit-tree", self.remote("main") + "^{tree}", "-p",
                             self.remote("main"), "-m", message)
        self.hub.git("update-ref", "refs/heads/main", clone)
        return clone

    def assert_untouched(self, main=None):
        self.assertEqual(self.remote("main"), main or self.head)
        self.assertFalse(self.remote_refs("refs/tags/" + NEW))
        self.assertFalse(self.remote_refs("refs/tags/tools"))
        self.assertFalse(self.remote_refs("refs/heads/release"))
        self.assertTrue(all(pr["state"] == "closed" and not pr["merged"] for pr in self.hub.prs.values()))
        self.publish.assert_not_called()

    def test_preview_publish_retry(self):
        r.release(SDK, False)
        self.assertEqual(r.git("rev-parse", "HEAD"), self.head)
        self.assertFalse(self.hub.prs)
        self.publish.side_effect = OSError("offline")
        with self.assertRaises(OSError):
            r.release(SDK, True)
        body = self.publish.call_args.args[-1]
        self.assertIn("### Performance", body)
        self.assertIn("/pull/7", body)
        (pr,) = self.hub.prs.values()
        self.assertEqual((pr["title"], pr["head"], pr["merged"]),
                         ("chore(release): " + NEW, "release/" + NEW, True))
        merge = self.remote("main")
        release = r.git("rev-parse", "HEAD")
        self.assertEqual(r.parents(merge), [self.head, release])
        self.assertEqual(self.remote(NEW), merge)
        self.assertEqual(self.remote("tools/lint/" + NEW), merge)
        self.assertEqual(r.git("cat-file", "-t", "refs/tags/" + NEW), "tag")
        self.assertFalse(self.remote_refs("refs/heads/release"))
        self.fresh()
        self.assertIn(body, Path("CHANGELOG.md").read_text())
        self.assertEqual(Path("VERSION").read_text().strip(), NEW)
        self.publish.reset_mock(side_effect=True)
        r.release(SDK, True)
        self.publish.assert_called_once_with(SDK, NEW, body)
        self.published.append({"tag_name": NEW})
        r.release(SDK, True)
        self.assertEqual(self.publish.call_count, 1)
        self.assertEqual(self.remote("main"), merge)
        self.assertEqual(len(self.hub.prs), 1)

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
        self.assertFalse(self.hub.prs)
        self.assertEqual(r.git("rev-parse", "HEAD"), self.head)

    def test_conflicting_nested_tag(self):
        r.git("--git-dir=../remote", "update-ref", "refs/tags/tools/lint/" + NEW, OLD)
        with self.assertRaisesRegex(ValueError, "already exists"):
            r.release(SDK, True)
        self.assertEqual(self.remote("main"), self.head)
        self.assertFalse(self.remote_refs("refs/tags/" + NEW))
        self.assertFalse(self.hub.prs)
        self.publish.assert_not_called()

    def test_merge_refused(self):
        self.hub.refuse_merge = "Repository rule violations found"
        with self.assertRaisesRegex(ValueError, "not merged.*rule violations.*closed it"):
            r.release(SDK, True)
        self.assert_untouched()
        self.hub.refuse_merge = None
        self.fresh()
        r.release(SDK, True)
        self.assertEqual(self.remote(NEW), self.remote("main"))
        self.publish.assert_called_once()

    def test_create_refused(self):
        self.hub.refuse_create = "GitHub Actions is not permitted to create or approve pull requests."
        with self.assertRaisesRegex(ValueError, "could not open the release PR.*not permitted"):
            r.release(SDK, True)
        self.assert_untouched()

    def test_stale_bot_branch_and_pr(self):
        r.git("switch", "-q", "-c", "old")
        Path("VERSION").write_text(NEW + "\n")
        r.git("-c", "user.name=" + r.BOT, "-c", "user.email=" + r.BOT_EMAIL,
              "commit", "-qam", "chore(release): " + NEW)
        r.git("push", "-q", "origin", "HEAD:refs/heads/release/" + NEW)
        r.git("checkout", "-q", "--detach", self.head)
        stale = self.hub.add("release/" + NEW)
        r.release(SDK, True)
        self.assertEqual(stale["state"], "closed")
        self.assertFalse(stale["merged"])
        self.assertEqual(self.remote(NEW), self.remote("main"))
        self.assertEqual(r.parents(self.remote("main"))[0], self.head)
        self.assertFalse(self.remote_refs("refs/heads/release"))

    def test_foreign_branch_or_pr(self):
        r.git("push", "-q", "origin", "HEAD:refs/heads/release/" + NEW)
        with self.assertRaisesRegex(ValueError, "not made by the release job"):
            r.release(SDK, True)
        r.git("push", "-q", "origin", "--delete", "release/" + NEW)
        r.git("checkout", "-q", "--detach", self.head)
        self.hub.add("release/" + NEW, login="someone")
        with self.assertRaisesRegex(ValueError, "by someone is open"):
            r.release(SDK, True)
        self.assertEqual(self.remote("main"), self.head)

    def test_main_moves_before_merge(self):
        moved = []
        self.hub.on_poll = lambda: moved or moved.append(self.push_main("Merge pull request #9"))
        r.release(SDK, True)
        self.assert_untouched(moved[0])

    def test_main_moves_during_merge(self):
        self.hub.on_merge = lambda: self.push_main("Merge pull request #9")
        with self.assertRaisesRegex(ValueError, "not the release PR merged onto"):
            r.release(SDK, True)
        self.assertFalse(self.remote_refs("refs/tags/" + NEW))
        self.fresh()
        with self.assertRaisesRegex(ValueError, "tag it by hand"):
            r.release(SDK, True)
        self.assertFalse(self.remote_refs("refs/tags/" + NEW))
        self.publish.assert_not_called()

    def test_finish_interrupted_tagging(self):
        with patch.object(r, "push_tags", side_effect=OSError("killed")):
            with self.assertRaises(OSError):
                r.release(SDK, True)
        merge = self.remote("main")
        self.assertFalse(self.remote_refs("refs/tags/" + NEW))
        self.fresh()
        r.release(SDK, True)
        self.assertEqual(self.remote(NEW), merge)
        self.assertEqual(self.remote("tools/lint/" + NEW), merge)
        self.publish.assert_called_once()
        self.assertEqual(self.publish.call_args.args[1], NEW)
        self.assertIn("/pull/7", self.publish.call_args.args[2])
        self.assertEqual(len(self.hub.prs), 1)
