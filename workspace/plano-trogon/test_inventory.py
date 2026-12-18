import json
from pathlib import Path
import tempfile
import unittest

import inventory as audit


class InventoryTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        for wd in audit.WORKSPACES:
            path = self.root / wd
            (path / "engine").mkdir(parents=True)
            (path / "go.work").write_text("go 1.25.0\nuse ./engine\n")
            (path / "engine/go.mod").write_text("module example.test/engine\ngo 1.25.0\n")
            (path / "engine/source.go").write_text("package engine\n")

    def test_snapshot(self):
        repo = self.root / "engine"
        audit.run(repo, "git", "init", "-q")
        (repo / ".gitignore").write_text("generated\n")
        audit.run(repo, "git", "add", ".")
        audit.run(repo, "git", "-c", "user.name=Test", "-c", "user.email=test@example.test",
                  "-c", "commit.gpgsign=false", "commit", "-qm", "baseline")
        (repo / ".gitignore").unlink()
        (repo / "source.go").write_text("package engine\n// working copy\n")
        (repo / "untracked.go").write_text("package engine\n")
        (repo / "game").write_bytes(b"\x7fELF")
        copy = self.root / "isolated"
        report = audit.inspect(self.root, copy)
        files = report["modules"]["engine"]["files"]
        self.assertEqual(files[".gitignore"]["kind"], "deleted")
        self.assertEqual(files["source.go"]["state"], " M")
        self.assertEqual(files["untracked.go"]["state"], "??")
        self.assertEqual(files["game"]["kind"], "executable")
        self.assertFalse((copy / "engine/game").exists())
        self.assertTrue((copy / "engine/untracked.go").is_file())
        self.assertEqual(report["divergences"]["example.test/engine"]["differences"]["source.go"], "local")
        audit.compare(report, audit.inspect(self.root))
        (repo / "untracked.go").write_text("package engine\n// stale\n")
        with self.assertRaisesRegex(ValueError, "engine/untracked.go"):
            audit.inspect(self.root, self.root / "bad-copy", report)
        self.assertFalse((self.root / "bad-copy").exists())

    def test_nested_members(self):
        nested = self.root / "engine/sub"
        nested.mkdir()
        (nested / "go.mod").write_text("module example.test/sub\ngo 1.25.0\n")
        (self.root / "go.work").write_text("go 1.25.0\nuse (\n ./engine\n ./engine/sub\n)\n")
        report = audit.inspect(self.root)
        self.assertNotIn("sub/go.mod", report["modules"]["engine"]["files"])
        self.assertIn("go.mod", report["modules"]["engine/sub"]["files"])
        self.assertEqual(len(report["workspaces"]["."]["workspace"]["modules"]), 2)
        self.assertEqual(len(report["modules"]["engine"]["standalone"]["modules"]), 1)
        report["modules"]["engine"]["go"] = "altered"
        with self.assertRaisesRegex(ValueError, "checksum"):
            audit.compare(report, report)

    def test_escape(self):
        (self.root / "go.work").write_text("go 1.25.0\nuse ../elsewhere\n")
        with self.assertRaises(ValueError):
            audit.layout(self.root)

    def test_external_replacement(self):
        (self.root / "engine/go.mod").write_text(
            "module example.test/engine\ngo 1.25.0\nreplace example.test/dep => ../external\n")
        with self.assertRaisesRegex(ValueError, "local dependency"):
            audit.inspect(self.root)

    def test_module_cache_independence(self):
        node = {"Path": "example.test/lib", "Version": "v1.2.3",
                "Replace": {"Path": "example.test/fork", "Version": "v1.3.4", "Dir": "/host/cache"}}
        result = audit.selected(json.dumps(node), self.root)
        self.assertEqual(result["example.test/lib"]["replace"], "example.test/fork@v1.3.4")
        self.assertNotIn("cache", str(result))
