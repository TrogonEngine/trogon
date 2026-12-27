import json
import os
from pathlib import Path
import shutil
import struct
import subprocess
import tempfile
import unittest
from unittest.mock import patch
import zipfile

import desktop
import game
import release

GAME = {"name": "demo", "title": "Demo", "maintainer": "Local Build <build@example.invalid>",
        "check": ["-version"]}
MAIN = """package main

import "os"

func main() {
\tif len(os.Args) != 2 || os.Args[1] != "-version" {
\t\tos.Exit(3)
\t}
}
"""


class GameTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.game = self.root / "game"
        self.game.mkdir()
        (self.game / "go.mod").write_text("module example.org/demo\n\ngo 1.27.1\n")
        (self.game / "main.go").write_text(MAIN)
        self.write(GAME)
        self.git("init", "-q")
        self.commit()

    def write(self, config):
        (self.game / game.CONFIG).write_text(json.dumps(config))

    def git(self, *args):
        subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.invalid",
                        "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false", *args],
                       cwd=self.game, check=True)

    def commit(self):
        self.git("add", ".")
        self.git("commit", "-qm", "game")

    def test_release(self):
        self.git("tag", "v1.2.0-beta.1")
        out = self.root / "dist"
        game.build(self.game, out)
        stem = "demo-v1.2.0-beta.1-"
        self.assertEqual({p.name for p in out.iterdir()}, {release.LIST, *(stem + n for n in (
            "linux-amd64.zip", "linux-amd64.deb", "windows-amd64.zip", "windows-amd64-setup.exe"))})
        manifest = desktop.verify(out / (stem + "windows-amd64.zip"))
        self.assertFalse(manifest["modified"])
        self.assertEqual(len(manifest["revision"]), 40)
        with zipfile.ZipFile(out / (stem + "windows-amd64.zip")) as z:
            exe = z.read("demo.exe")
        self.assertIn(b"PerMonitorV2", exe)
        self.assertIn((game.SDK / "packaging/icon.png").read_bytes(), exe)
        fields = subprocess.check_output(["dpkg-deb", "-f", out / (stem + "linux-amd64.deb"), "Version"], text=True)
        self.assertEqual(fields.strip(), "1.2.0~beta.1")
        self.assertEqual(game.check(self.game, out), stem + "linux-amd64.zip")
        self.assertEqual(subprocess.check_output(["git", "status", "--porcelain"], cwd=self.game), b"")
        with self.assertRaises(FileExistsError):
            game.build(self.game, out)
        self.write(GAME | {"check": ["-broken"]})
        with self.assertRaises(subprocess.CalledProcessError):
            game.check(self.game, out)

    def test_uncommitted_changes(self):
        (self.game / "extra.go").write_text("package main\n")
        with self.assertRaisesRegex(ValueError, "extra.go"):
            game.build(self.game, self.root / "dist")
        self.assertFalse((self.root / "dist").exists())
        game.snapshot(self.game, self.root / "copy", True)
        self.assertTrue((self.root / "copy/extra.go").is_file())

    def test_trial_zip_with_moved_level(self):
        # The compiler sees the snapshot, but external assets come from the working tree.
        # Check that the game and its archive agree on the level after a move and removal.
        self.write(GAME | {"content": "content.json", "check": ["-check"]})
        (self.game / "content.json").write_text(json.dumps({"roots": [{
            "path": "art", "include": ["levels/**", "tile[1].txt", "old*/**"],
            "exclude": ["old[1]/**"],
        }]}))
        for name, data in {"levels/first.txt": "S..G", "levels/unused.txt": "S.G",
                           "tile[1].txt": "aqua", "tile1.txt": "coral",
                           "old1/note.txt": "garden", "old[1]/note.txt": "archive"}.items():
            path = self.game / "art" / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(data)
        (self.game / "main.go").write_text("""package main

import (
    "embed"
    "os"
    "path/filepath"
)

//go:embed art/levels
var levels embed.FS

func main() {
    files, err := levels.ReadDir("art/levels")
    if err != nil || len(files) != 1 || files[0].Name() != "garden[2].txt" {
        panic("unexpected trial levels")
    }
    name := files[0].Name()
    level, err := levels.ReadFile("art/levels/" + name)
    if err != nil || string(level) != "S..G" {
        panic("wrong embedded level")
    }
    exe, err := os.Executable()
    if err != nil {
        panic(err)
    }
    data, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "assets", "levels", name))
    if err != nil || string(data) != string(level) {
        panic("wrong external level")
    }
}
""")
        self.commit()
        self.git("mv", "art/levels/first.txt", "art/levels/garden[2].txt")
        self.git("rm", "-q", "art/levels/unused.txt")

        out = self.root / "dist"
        game.build(self.game, out, version="v1.0.0", allow_modified=True)
        archive = "demo-v1.0.0-linux-amd64.zip"
        assets = {"assets/levels/garden[2].txt": b"S..G", "assets/tile[1].txt": b"aqua",
                  "assets/old1/note.txt": b"garden"}
        with zipfile.ZipFile(out / archive) as z:
            self.assertCountEqual(z.namelist(), ["demo", "build.json", *assets])
            for name, data in assets.items():
                self.assertEqual(z.read(name), data)
        self.assertEqual(game.check(self.game, out), archive)

    def test_removed_files(self):
        for name in ("old.go", "gone.go", "data/level.txt"):
            (self.game / name).parent.mkdir(exist_ok=True)
            (self.game / name).write_text("package main\n\nfunc init() { missing() }\n")
        self.commit()
        self.git("mv", "old.go", "new.go")
        self.git("rm", "-q", "gone.go")
        self.git("rm", "-q", "data/level.txt")
        (self.game / "new.go").write_text("package main\n")
        (self.game / "data").write_text("now a file")
        copy = self.root / "copy"
        game.snapshot(self.game, copy, True)
        self.assertEqual({p.name for p in copy.iterdir()},
                         {".git", "go.mod", "main.go", "new.go", "data", game.CONFIG})
        self.assertEqual((copy / "data").read_text(), "now a file")

    def test_lfs_pointer(self):
        pointer = game.LFS_POINTER + b"v1\noid sha256:" + b"0" * 64 + b"\nsize 5\n"
        (self.game / ".gitattributes").write_text("*.png filter=lfs diff=lfs merge=lfs -text\n")
        (self.game / "art").mkdir()
        (self.game / "art/sky.png").write_bytes(pointer)
        (self.game / "notes.txt").write_bytes(pointer)  # not in LFS
        # As on a computer without Git LFS.
        off = ["-c", "filter.lfs.process=", "-c", "filter.lfs.clean=cat", "-c", "filter.lfs.smudge=cat",
               "-c", "filter.lfs.required=false"]
        self.git(*off, "add", ".")
        self.git(*off, "commit", "-qm", "art")
        with self.assertRaisesRegex(ValueError, "LFS pointers") as caught:
            game.build(self.game, self.root / "dist")
        self.assertEqual(str(caught.exception).splitlines()[1:], ["art/sky.png"])
        self.assertFalse((self.root / "dist").exists())

    @unittest.skipUnless(shutil.which("git-lfs"), "requires git-lfs")
    def test_lfs_file(self):
        with patch.dict(os.environ, HOME=str(self.root), GIT_CONFIG_NOSYSTEM="1"):
            subprocess.run(["git", "lfs", "install", "--skip-repo"], check=True, stdout=subprocess.DEVNULL)
            self.git("lfs", "track", "*.png")
            (self.game / "sky.png").write_bytes(b"sky")
            self.commit()
            pointer = subprocess.check_output(["git", "show", "HEAD:sky.png"], cwd=self.game)
            self.assertTrue(pointer.startswith(game.LFS_POINTER))
            game.snapshot(self.game, self.root / "copy", False)
        self.assertEqual((self.root / "copy/sky.png").read_bytes(), b"sky")

    def test_local_modules(self):
        lib = self.game / "lib"
        lib.mkdir()
        (lib / "go.mod").write_text("module example.org/lib\n\ngo 1.27.1\n")
        (lib / "lib.go").write_text("package lib\n")
        (self.game / "go.mod").write_text("module example.org/demo\n\ngo 1.27.1\n\n"
                                          "require example.org/lib v0.0.0\n\nreplace example.org/lib => ./lib\n")
        (self.game / "main.go").write_text(MAIN.replace('import "os"', 'import (\n\t"os"\n\n\t_ "example.org/lib"\n)'))
        self.commit()
        with self.assertRaisesRegex(ValueError, "example.org/lib"):
            game.build(self.game, self.root / "dist")

    def test_config(self):
        for bad in ({"name": "demo"}, GAME | {"extra": 1}, GAME | {"icon": "../icon.png"},
                    GAME | {"check": "-version"}, GAME | {"name": "con"}, GAME | {"package": "missing"},
                    GAME | {"title": "Demo: Part 2"}):
            self.write(bad)
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                game.load(self.game)

    def test_versions(self):
        for version, want in {"v0.1.0": "0.1.0", "v0.1.0-rc.2": "0.1.0~rc.2",
                              "v0.1.0-3-gabc123": "0.1.0+3.gabc123"}.items():
            self.assertEqual(game.debian_version(version), want)
        for bad in ("0.1.0", "v1", "main", "v1.2.3-x"):
            with self.assertRaises(ValueError):
                game.debian_version(bad)
        self.assertRegex(game.describe(self.game), r"^v0\.0\.0-1-g[0-9a-f]+$")

    def test_icon_size(self):
        png = b"\x89PNG\r\n\x1a\n\0\0\0\rIHDR" + struct.pack(">II", 256, 256)
        self.assertTrue(game.ico(png).endswith(png))
        with self.assertRaises(ValueError):
            game.ico(png[:16] + struct.pack(">II", 128, 256))


if __name__ == "__main__":
    unittest.main()
