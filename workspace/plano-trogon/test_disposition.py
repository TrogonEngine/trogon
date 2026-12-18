from pathlib import Path
import tempfile
import unittest

import disposition
import inventory
import platform_lineage as platform


class DispositionTests(unittest.TestCase):
    def test_ledger_completeness(self):
        info = {"modules": {"sdk": {"files": {"a": {"state": " M"}, "b": {"state": "  "}}}}}
        row = dict(source="sdk/a", status="merged", destination="sdk/c", output="hash", reason="moved")
        self.assertEqual(disposition.unresolved(info, [row]), [])
        self.assertEqual(disposition.unresolved(info, [dict(row, status="deleted", destination=None)]), [])
        for rows in ([], [row, row], [dict(row, status="pending")], [dict(row, status="unknown")],
                     [dict(row, output=None)], [dict(row, status="superseded", reason="")]):
            with self.subTest(rows=rows):
                self.assertEqual(disposition.unresolved(info, rows), ["sdk/a"])

    def test_platform_snapshot(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            repo = root / "gogpu"
            repo.mkdir()
            def commit():
                platform.git(repo, "add", ".")
                platform.git(repo, "-c", "user.name=Test", "-c", "user.email=test@example.invalid",
                             "-c", "commit.gpgsign=false", "commit", "-qm", "fixture")
                return platform.git(repo, "rev-parse", "HEAD").decode().strip()
            platform.git(repo, "init", "-q")
            (repo / "untouched").write_bytes(b"source")
            base = commit()
            path = repo / "file name"
            path.write_bytes(b"working copy")
            local = inventory.module_files(root, Path("gogpu"), set())
            snapshot = commit()
            path.write_bytes(b"newer work")
            self.assertEqual(platform.original_files(repo, snapshot, local), {"file name": b"working copy"})
            self.assertEqual(path.read_bytes(), b"newer work")
            with self.assertRaisesRegex(ValueError, "snapshot parent"):
                platform.original_files(repo, base, local)
            local["files"]["untouched"]["sha256"] = "different"
            with self.assertRaisesRegex(ValueError, "snapshot differs"):
                platform.original_files(repo, snapshot, local)
