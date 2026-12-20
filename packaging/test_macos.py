import hashlib
import json
import os
from pathlib import Path
import plistlib
import struct
import tempfile
import unittest
from unittest.mock import patch
import zipfile

import desktop
import macos


ICON = Path(__file__).resolve().parents[1] / "docs/brand/trogon-icon.png"
TITLE = "Trogon Demo"
BUNDLE_ID = "org.trogonengine.demo"
VERSION = "0.1.0"


class MacOSPackages(unittest.TestCase):
    def test_bundle_input(self):
        for title, identifier, version in [
            ("../bad", BUNDLE_ID, VERSION),
            (TITLE, "org..demo", VERSION),
            (TITLE, "org.trogon/demo", VERSION),
            (TITLE, BUNDLE_ID, "dev"),
        ]:
            with self.assertRaises(ValueError):
                macos.bundle_info(title, identifier, version, "game")
        with tempfile.TemporaryDirectory() as tmp:
            icon = Path(tmp) / "icon.png"
            icon.write_bytes(ICON.read_bytes()[:-10])
            with self.assertRaises(ValueError):
                macos.icns(icon)

    def test_requires_native_signer(self):
        with patch.object(macos.sys, "platform", "linux"):
            for app, installer in [(None, "Installer"), ("", None), ("-", None), ("Developer", None)]:
                with self.assertRaises(ValueError):
                    macos.check_signing(app, installer)

    @patch.dict(os.environ, GOWORK="off")
    def test_darwin_bundle(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "go.mod").write_text("module example.org/game\n\ngo 1.27.1\n")
            (root / "main.go").write_text("package main\nfunc main() {}\n")
            data = root / "content"
            data.mkdir()
            (data / "level.json").write_bytes(b"{}")
            archive = root / "game.zip"
            desktop.build(root, archive, "game", "darwin-arm64", "release", assets=data)
            for filename in ("one.zip", "two.zip"):
                output = root / filename
                macos.build(archive, output, TITLE, BUNDLE_ID, VERSION, ICON)
                with self.assertRaises(FileExistsError):
                    macos.build(archive, output, TITLE, BUNDLE_ID, VERSION, ICON)
            self.assertEqual((root / "one.zip").read_bytes(), (root / "two.zip").read_bytes())
            with zipfile.ZipFile(output) as z:
                prefix = TITLE + ".app/Contents/"
                info = plistlib.loads(z.read(prefix + "Info.plist"))
                self.assertEqual(info["CFBundleIdentifier"], BUNDLE_ID)
                self.assertEqual(info["CFBundleShortVersionString"], VERSION)
                exe = prefix + "MacOS/" + info["CFBundleExecutable"]
                self.assertEqual(z.getinfo(exe).external_attr >> 16, 0o100755)
                resources = prefix + "Resources/"
                source = json.loads(z.read(resources + "source-build.json"))
                self.assertEqual(hashlib.sha256(z.read(exe)).hexdigest(), source["sha256"])
                self.assertEqual(z.read(resources + "assets/level.json"), b"{}")
                icon = z.read(resources + info["CFBundleIconFile"])
                self.assertEqual(struct.unpack_from(">4sI4sI", icon), (b"icns", len(icon), b"ic10", len(icon)-8))
                self.assertEqual(icon[16:], ICON.read_bytes())
            with patch.object(desktop, "verify", return_value={"target": "linux-amd64"}):
                with self.assertRaisesRegex(ValueError, "Darwin"):
                    macos.build(archive, root / "bad.zip", TITLE, BUNDLE_ID, VERSION, ICON)
            self.assertFalse((root / "bad.zip").exists())
