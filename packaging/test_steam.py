import os
from pathlib import Path
import struct
import tempfile
import unittest
from unittest.mock import patch

import desktop
import steam

ELF = b"\x7fELF\x02" + bytes(13) + b"\x3e\x00" + bytes(44)
DLL = b"MZ" + bytes(58) + struct.pack("<I", 64) + b"PE\0\0\x64\x86" + bytes(20)


@patch.dict(os.environ, GOWORK="off")
class SteamTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        # A stand-in for the developer's SDK, without any file of Valve's.
        self.sdk = self.root / "sdk"
        for target, data in (("linux-amd64", ELF), ("windows-amd64", DLL)):
            path = self.sdk / steam.LIBRARIES[target]
            path.parent.mkdir(parents=True)
            path.write_bytes(data)
        self.project = self.root / "game"
        self.project.mkdir()
        (self.project / "go.mod").write_text("module sample.org/steam\n\ngo 1.27.1\n")
        (self.project / "main.go").write_text("package main\nfunc main() {}\n")
        self.depots = {"linux-amd64": 1001, "windows-amd64": 1002}

    def archive(self, target, name="game", asset="map.pak"):
        assets = self.root / f"assets-{target}-{name}-{asset}"
        assets.mkdir()
        (assets / asset).write_text("x")
        output = self.root / f"{assets.name}.zip"
        desktop.build(self.project, output, name, target, "release", assets)
        return output

    def test_stage(self):
        archives = [self.archive(t) for t in self.depots]
        output = self.root / "upload"
        steam.stage(archives, output, self.sdk, 1000, self.depots, "v1.2.0")
        files = {p.relative_to(output).as_posix() for p in output.rglob("*") if p.is_file()}
        self.assertEqual(files, {
            "app_build.vdf",
            "content/linux-amd64/game", "content/linux-amd64/libsteam_api.so",
            "content/linux-amd64/build.json", "content/linux-amd64/assets/map.pak",
            "content/windows-amd64/game.exe", "content/windows-amd64/steam_api64.dll",
            "content/windows-amd64/build.json", "content/windows-amd64/assets/map.pak"})
        self.assertTrue(os.access(output / "content/linux-amd64/game", os.X_OK))
        self.assertEqual((output / "content/windows-amd64/steam_api64.dll").read_bytes(), DLL)
        script = (output / "app_build.vdf").read_text()
        for line in ('"AppID" "1000"', '"Desc" "v1.2.0"', '"1001"', '"1002"',
                     '"LocalPath" "linux-amd64/*"', '"LocalPath" "windows-amd64/*"'):
            self.assertIn(line, script)
        self.assertEqual(script.count("{"), script.count("}"))
        with self.assertRaisesRegex(ValueError, "already there"):
            steam.stage(archives, output, self.sdk, 1000, self.depots)

    def test_steam_profile_with_external_packs(self):
        # Only the Steam variant compiles without the embedded game.
        (self.project / "main.go").write_text("//go:build trogon_build_steam\n\npackage main\nfunc main() {}\n")
        assets = self.root / "packs"
        assets.mkdir()
        files = {"quay.pak": b"quay" * 1024, "market.pak": b"market" * 1024}
        for name, data in files.items():
            (assets / name).write_bytes(data)
        archive = self.root / "game.zip"
        desktop.build(self.project, archive, "game", "linux-amd64", "steam", assets)
        self.assertEqual(desktop.verify(archive)["profile"], "steam")
        output = self.root / "upload"
        steam.stage([archive], output, None, 1000, {"linux-amd64": 1001})
        installed = output / "content/linux-amd64"
        self.assertEqual({p.name for p in installed.iterdir()}, {"game", "build.json", "assets"})
        self.assertEqual({p.name: p.read_bytes() for p in (installed / "assets").iterdir()}, files)

    def refuse(self, why, archives, depots=None, app=1000, description=""):
        output = self.root / "refused"
        with self.assertRaisesRegex(ValueError, why):
            steam.stage(archives, output, self.sdk, app, depots or self.depots, description)
        self.assertFalse(output.exists())

    def test_refusals(self):
        linux, windows = (self.archive(t) for t in self.depots)
        self.refuse("each depot", [linux])
        self.refuse("each depot", [linux, linux])
        self.refuse("same game", [linux, self.archive("windows-amd64", "other")])
        self.refuse("depot ID", [linux, windows], {"linux-amd64": 1, "windows-amd64": 1})
        self.refuse("app ID", [linux, windows], app=0)
        self.refuse("quotes", [linux, windows], description='" "SetLive" "default')
        only = {"linux-amd64": 1001}
        self.refuse("development only", [self.archive("linux-amd64", asset="Steam_AppID.txt")], only)
        library = self.sdk / steam.LIBRARIES["linux-amd64"]
        library.write_bytes(ELF.replace(b"\x3e", b"\x03"))
        self.refuse("64-bit", [linux], only)
        library.write_bytes(b"")
        self.refuse("64-bit", [linux], only)
        (self.sdk / steam.LIBRARIES["windows-amd64"]).write_bytes(b"MZ")
        self.refuse("64-bit", [windows], {"windows-amd64": 1002})


if __name__ == "__main__":
    unittest.main()
