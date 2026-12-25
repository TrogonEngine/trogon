import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import debian
import desktop


@unittest.skipUnless(shutil.which("dpkg-deb"), "requires dpkg-deb")
class DebianTests(unittest.TestCase):
    @patch.dict(os.environ, GOWORK="off")
    def test_package(self):
        with tempfile.TemporaryDirectory() as tmp:
            p = Path(tmp)
            (p / "go.mod").write_text("module example.org/demo\n\ngo 1.27.1\n")
            (p / "main.go").write_text("package main\nfunc main() {}\n")
            (p / "data").mkdir()
            (p / "data/sky").write_bytes(b"sky")
            archive = p / "demo.zip"
            desktop.build(p, archive, "Test_Game", "linux-amd64", "release", assets=p / "data")
            args = ("1.1", "Test Game", "Test <test@example.invalid>")
            for target in ("one.deb", "two.deb"):
                debian.build(archive, p / target, *args)
            self.assertEqual((p / "one.deb").read_bytes(), (p / "two.deb").read_bytes())
            root = p / "check"
            subprocess.run(["dpkg-deb", "--extract", p / "one.deb", root], check=True)
            self.assertEqual((root / "usr/lib/test-game/assets/sky").read_bytes(), b"sky")
            self.assertTrue((root / "usr/lib/test-game/Test_Game").stat().st_mode & 0o111)
            self.assertIn('exec ./Test_Game "$@"', (root / "usr/bin/test-game").read_text())
            # A game without external assets starts in the player's folder.
            plain = p / "plain.zip"
            desktop.build(p, plain, "Test_Game", "linux-amd64", "release")
            debian.build(plain, p / "plain.deb", *args)
            bare = p / "bare"
            subprocess.run(["dpkg-deb", "--extract", p / "plain.deb", bare], check=True)
            self.assertEqual((bare / "usr/bin/test-game").read_text(),
                             '#!/bin/sh\nexec /usr/lib/test-game/Test_Game "$@"\n')
            with self.assertRaises(ValueError):
                debian.build(archive, p / "bad.deb", "1\nInvalid", *args[1:])
            with self.assertRaises(FileExistsError):
                debian.build(archive, p / "one.deb", *args)
