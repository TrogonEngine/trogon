import unittest
from unittest.mock import patch

import release


class Versions(unittest.TestCase):
    def check(self, old, new, event="pull_request", ref="refs/pull/1/merge", log=None):
        base = "a" * 40
        files = {"HEAD:VERSION": new, base + ":VERSION": old,
                 "HEAD:CHANGELOG.md": log or f"# Changelog\n\n## {new} - today"}
        with patch.object(release, "git", side_effect=lambda command, path: files[path]):
            release.check_version(event, base, ref)

    def test_transitions(self):
        ordered = ["v0.0.99", "v0.1.0-alpha.9", "v0.1.0-alpha.10", "v0.1.0-beta.1",
                   "v0.1.0-rc.1", "v0.1.0", "v0.1.1", "v0.1.10", "v0.2.0", "v1.0.0"]
        for old, new in zip(ordered, ordered[1:]):
            self.check(old, new)
            self.check(old, old)
            with self.assertRaisesRegex(ValueError, "downgrade"):
                self.check(new, old)
        for suffix in ("alpha.5", "alpha.6"):
            with self.assertRaisesRegex(ValueError, "downgrade"):
                self.check("v0.1.0", "v0.1.0-" + suffix, "push", "refs/heads/main")

    def test_invalid_versions_and_metadata(self):
        for bad in ["0.1.0", "v0.01.0", "v0.1.0-rc.0", "v0.1.0\nv0.2.0"]:
            with self.assertRaisesRegex(ValueError, "unsupported"):
                self.check("v0.1.0", bad)
        with self.assertRaisesRegex(ValueError, "CHANGELOG"):
            self.check("v0.1.0", "v0.1.1", log="# Changelog\n\n## v0.1.0 - today")
        with self.assertRaisesRegex(ValueError, "missing base"), patch.object(release, "git", return_value="v0.1.0"):
            release.check_version("pull_request", "", "refs/pull/1/merge")

    def test_tag(self):
        self.check(None, "v0.1.1", "push", "refs/tags/v0.1.1")
        with self.assertRaisesRegex(ValueError, "tag"):
            self.check(None, "v0.1.1", "push", "refs/tags/v0.1.0")
