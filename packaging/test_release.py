import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import release


class ReleaseTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name) / "build"
        self.root.mkdir()
        (self.root / "game.zip").write_bytes(b"package")
        release.publish(self.root / release.LIST, release.checksums(self.root, ["game.zip"]))

    def test_missing_key_and_untrusted_paths(self):
        for names in [["../key"], ["game.zip", "GAME.ZIP"], [release.LIST], ["game.zip\n"]]:
            with self.assertRaises(ValueError):
                release.checksums(self.root, names)
        with patch.dict(os.environ, {release.KEY_ENV: "/unreadable/example.pem"}):
            report = release.status(self.root)
            self.assertFalse(report["signing_key_available"])
            self.assertNotIn("example.pem", json.dumps(report))
            with self.assertRaises(ValueError):
                release.sign(self.root, self.root / "unused")
        self.assertFalse((self.root / release.SIGNATURE).exists())

    @unittest.skipUnless(shutil.which("openssl"), "requires OpenSSL")
    def test_detached_signature(self):
        key = self.root.parent / "test.pem"
        public = self.root.parent / "public.pem"
        subprocess.run(["openssl", "genpkey", "-algorithm", "EC", "-pkeyopt",
                        "ec_paramgen_curve:P-256", "-out", key], check=True)
        subprocess.run(["openssl", "pkey", "-in", key, "-pubout", "-out", public], check=True)
        with patch.dict(os.environ, {release.KEY_ENV: str(key)}):
            release.sign(self.root, public)
        data = release.validate(self.root)
        signature = self.root / release.SIGNATURE
        release.check_signature(data, signature, public)
        with self.assertRaises(ValueError):
            release.check_signature(data + b" ", signature, public)
        (self.root / "game.zip").write_bytes(b"modified")
        with self.assertRaises(ValueError):
            release.validate(self.root)
