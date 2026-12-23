import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import zipfile

import desktop


class DesktopTests(unittest.TestCase):
    def test_large_asset_budget(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            path = root / "terrain"
            with path.open("wb") as out:
                out.truncate(5 << 30)
            self.assertEqual(desktop.collect_assets(root), {"assets/terrain": path})
            with patch.object(desktop, "MAX_ASSET_BYTES", (5 << 30) - 1):
                with self.assertRaisesRegex(ValueError, "GiB"):
                    desktop.collect_assets(root)

    @patch.dict(os.environ, GOWORK="off")
    def test_zip64_repack_and_patch(self):
        import patch as updates
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "go.mod").write_text("module sample.org/zip64\n\ngo 1.27.1\n")
            (root / "main.go").write_text("package main\nfunc main() {}\n")
            assets = root / "content"
            assets.mkdir()
            base, new, delta, final = (root / f"{n}.zip" for n in ("base", "new", "delta", "final"))
            desktop.build(root, base, "game", "linux-amd64", "release")
            # Exercise large-entry headers without allocating a multi-GiB payload.
            with patch.object(zipfile, "ZIP64_LIMIT", 4 << 20):
                (assets / "terrain").write_bytes(b"x" * (5 << 20))
                desktop.repack(base, new, assets=assets)
                with zipfile.ZipFile(new) as archive:
                    self.assertGreaterEqual(archive.getinfo("assets/terrain").extract_version, 45)
                updates.create(base, new, delta)
                updates.apply(base, delta, final)
                self.assertEqual(updates.digest(new), updates.digest(final))
                with patch.object(desktop, "MAX_ASSET_BYTES", 1 << 20):
                    with self.assertRaises(ValueError):
                        desktop.verify(new)
                    with self.assertRaisesRegex(ValueError, "oversized"):
                        updates.apply(base, delta, root / "rejected.zip")

    def test_names(self):
        self.assertEqual(desktop.executable("Race", "windows-amd64"), "Race.exe")
        for name in ["", "../run", "C:\\run", "nul", "con", "aux", "COM2", "-o", "a/b"]:
            with self.assertRaises(ValueError):
                desktop.executable(name, "windows-amd64")

    @patch.dict(os.environ, GOWORK="off")
    def test_reproducible_build_and_validation(self):
        with tempfile.TemporaryDirectory() as tmp:
            p = Path(tmp)
            archives = []
            for path in ("first", "other"):
                source = p / path
                source.mkdir()
                (source / "go.mod").write_text("module example.org/game\n\ngo 1.27.1\n")
                (source / "main.go").write_text("package main\nfunc main() {}\n")
                archive = source / "game.zip"
                desktop.build(source, archive, "demo", "linux-amd64", "release")
                archives.append(archive.read_bytes())
                with self.assertRaises(FileExistsError):
                    desktop.build(source, archive, "demo", "linux-amd64", "release")
            self.assertEqual(*archives)
            with zipfile.ZipFile(archive) as z:
                binary = z.read("demo")
                fields = json.loads(z.read("build.json"))
            self.assertEqual(fields["package"], "example.org/game")
            for payload, changed in [(binary + b"x", fields), (binary, dict(fields, profile="debug")),
                                     (binary, dict(fields, target="darwin-arm64"))]:
                bad = p / "bad.zip"
                with zipfile.ZipFile(bad, "w") as z:
                    z.writestr(desktop.entry("demo", 0o100755), payload)
                    z.writestr(desktop.entry("build.json"), json.dumps(changed))
                with self.assertRaises(ValueError):
                    desktop.verify(bad)

    def test_portable_paths(self):
        for bad in ["assets/../x", "/assets/x", "assets/a:b", "assets/a/b.", "assets/AUX.txt",
                    "assets/a//b", "assets/.env", "assets/LPT1", "assets/x\\win", "data/font"]:
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                desktop.asset_names([bad])
        for other in ["assets/café", "assets/Café/menu", "assets/Cafe\u0301"]:
            with self.assertRaises(ValueError):
                desktop.asset_names(["assets/Café", other])

    @patch.dict(os.environ, GOWORK="off")
    def test_external_assets(self):
        with tempfile.TemporaryDirectory() as tmp:
            p = Path(tmp)
            (p / "go.mod").write_text("module example.org/assets\n\ngo 1.27.1\n")
            (p / "main.go").write_text("package main\nfunc main() {}\n")
            data = p / "content"
            (data / "levels").mkdir(parents=True)
            (data / "levels/menu").write_bytes(b"start")
            (data / "sky").write_bytes(b"sky")
            archive = p / "game.zip"
            desktop.build(p, archive, "game", "linux-amd64", "debug", assets=data)
            info = desktop.verify(archive, p / "stage")
            self.assertEqual((p / "stage/assets/levels/menu").read_bytes(), b"start")
            self.assertEqual(sorted(info["assets"]), ["assets/levels/menu", "assets/sky"])
            spec = p / "content.json"
            spec.write_text(json.dumps({"roots": [{"path": "content", "exclude": ["sky"]}],
                                        "required": ["levels/menu"]}))
            selected = p / "selected.zip"
            with self.assertRaisesRegex(ValueError, "either"):
                desktop.build(p, selected, "game", "linux-amd64", "debug", assets=data, content=spec)
            desktop.build(p, selected, "game", "linux-amd64", "debug", content=spec)
            self.assertEqual(desktop.verify(selected)["assets"],
                             {"assets/levels/menu": info["assets"]["assets/levels/menu"]})
            refreshed = p / "refreshed.zip"
            with self.assertRaises(ValueError):
                desktop.repack(archive, refreshed)
            with patch("desktop.subprocess.run", wraps=desktop.subprocess.run) as run:
                desktop.repack(archive, refreshed, content=spec)
                self.assertTrue(all(c.args[0][:2] == ["go", "version"] for c in run.call_args_list))
            self.assertEqual(selected.read_bytes(), refreshed.read_bytes())
            with self.assertRaises(FileExistsError):
                desktop.repack(archive, refreshed, content=spec)
            desktop.repack(selected, p / "restored.zip", assets=data)
            self.assertEqual(archive.read_bytes(), (p / "restored.zip").read_bytes())
            with zipfile.ZipFile(archive) as src, zipfile.ZipFile(p / "bad.zip", "x") as out:
                for member in src.infolist():
                    out.writestr(member, b"wrong" if member.filename == "assets/sky" else src.read(member))
            with self.assertRaisesRegex(ValueError, "asset checksum"):
                desktop.verify(p / "bad.zip")
            with self.assertRaisesRegex(ValueError, "asset checksum"):
                desktop.repack(p / "bad.zip", p / "invalid.zip", content=spec)
            self.assertFalse((p / "invalid.zip").exists())
            with self.assertRaises(ValueError):
                desktop.build(p, data / "self.zip", "game", "linux-amd64", "debug", assets=data)
            if os.name != "nt":
                (data / "link").symlink_to(p / "go.mod")
                with self.assertRaises(ValueError):
                    desktop.collect_assets(data)
