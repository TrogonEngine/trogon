"""Exercise the checkout worker against a disposable, local Git remote."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import checkout


class CheckoutTest(unittest.TestCase):
    def test_export_preserves_callers_index(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            source = root / "source"
            source.mkdir()
            run = subprocess.check_output
            local = run(["git", "rev-parse", "--local-env-vars"], text=True).splitlines()
            clean = {k: v for k, v in os.environ.items() if k not in local}

            def git(*args):
                return run(["git", *args], cwd=source, env=clean, text=True).strip()

            git("init", "--quiet")
            (source / "file").write_text("committed")
            git("add", "file")
            git("-c", "user.email=test@example.org", "-c", "user.name=Test",
                "commit", "--quiet", "--no-gpg-sign", "-m", "fixture")
            (source / "file").write_text("staged")
            git("add", "file")
            index = source / ".git/index"
            before = index.read_bytes()
            module = dict(repository="fixture", commit=git("rev-parse", "HEAD"),
                          path="fixture", exclude=[], modes={})

            def offline(args, **kwargs):
                if args[:2] == ["git", "fetch"]:
                    args = [*args[:-2], str(source), args[-1]]
                return run(args, **kwargs)

            with patch.dict(os.environ, GIT_INDEX_FILE=str(index), GIT_DIR=str(source / ".git")), \
                    patch.object(subprocess, "check_output", offline):
                checkout.export(module, root, root / "destination")
            self.assertEqual(before, index.read_bytes())
            self.assertEqual("committed", (root / "destination/fixture/file").read_text())


if __name__ == "__main__":
    unittest.main()
