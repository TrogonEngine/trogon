import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock
import zipfile

import desktop
import patch


class PatchTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        tmp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(tmp.cleanup)
        root = cls.root = Path(tmp.name)
        cls.base, cls.target, cls.update = root / "base.zip", root / "target.zip", root / "patch.zip"
        cls.empty = root / "empty.zip"
        (root / "go.mod").write_text("module example.org/game\n\ngo 1.27.1\n")
        (root / "main.go").write_text("package main\nfunc main() {}\n")
        data = root / "data"
        data.mkdir()
        (data / "keep").write_bytes(b"unchanged")
        (data / "edit").write_bytes(b"original")
        (data / "remove").write_bytes(b"removed")
        with mock.patch.dict(os.environ, GOWORK="off", GOPROXY="off"):
            desktop.build(root, cls.empty, "game", "linux-amd64", "release")
            desktop.build(root, cls.base, "game", "linux-amd64", "release", data)
            (data / "edit").write_bytes(b"changed")
            (data / "remove").unlink()
            (data / "level").mkdir()
            (data / "level/new").write_bytes(b"added")
            desktop.build(root, cls.target, "game", "linux-amd64", "release", data)
        patch.create(cls.base, cls.target, cls.update)

    def test_reproducible_patch(self):
        with zipfile.ZipFile(self.update) as z:
            self.assertEqual(z.namelist(), ["patch.json", "assets/edit", "assets/level/new", "build.json"])
            self.assertEqual(json.loads(z.read("patch.json"))["removed"], ["assets/remove"])
        repeat, result = self.root / "repeat.zip", self.root / "result.zip"
        patch.create(self.base, self.target, repeat)
        self.assertEqual(self.update.read_bytes(), repeat.read_bytes())
        patch.apply(self.base, self.update, result)
        self.assertEqual(self.target.read_bytes(), result.read_bytes())
        with self.assertRaises(FileExistsError):
            patch.create(self.base, self.target, repeat)
        with self.assertRaises(FileExistsError):
            patch.apply(self.base, self.update, result)

    def test_first_assets_without_executable_change(self):
        delta, result = self.root / "add.zip", self.root / "populated.zip"
        patch.create(self.empty, self.target, delta)
        with zipfile.ZipFile(delta) as z:
            self.assertEqual(z.namelist(), ["patch.json", "assets/edit", "assets/keep",
                                            "assets/level/new", "build.json"])
            self.assertEqual(json.loads(z.read("patch.json"))["removed"], [])
        patch.apply(self.empty, delta, result)
        self.assertEqual(result.read_bytes(), self.target.read_bytes())

    def test_rejects_incompatible_builds(self):
        before = desktop.verify(self.base)
        for field, value in [("name", "other"), ("package", "example.org/other"),
                             ("target", "windows-amd64"), ("profile", "debug")]:
            with self.subTest(field=field), self.assertRaisesRegex(ValueError, "matching"):
                patch.changes(before, {**before, field: value})

    def test_rejects_nonreproducible_target(self):
        other = self.root / "other.zip"
        other.write_bytes(self.target.read_bytes() + b"extra")
        output = self.root / "invalid.zip"
        with self.assertRaisesRegex(ValueError, "target archive checksum"):
            patch.create(self.base, other, output)
        self.assertFalse(output.exists())

    def test_wrong_base_and_tampering(self):
        result = self.root / "rejected.zip"
        other = self.root / "repacked.zip"
        other.write_bytes(self.base.read_bytes() + b"extra")
        with self.assertRaisesRegex(ValueError, "wrong base"):
            patch.apply(other, self.update, result)
        for name, bad in [("assets/edit", b"broken"), ("patch.json", b"../unsafe"), ("build.json", b"assets/../bad")]:
            with self.subTest(name=name):
                damaged = self.root / "damaged.zip"
                with zipfile.ZipFile(self.update) as src, zipfile.ZipFile(damaged, "w") as dest:
                    for info in src.infolist():
                        data = src.read(info)
                        if info.filename == name:
                            if name == "patch.json":
                                data = data.replace(b"assets/remove", bad)
                            elif name == "build.json":
                                data = data.replace(b"assets/edit", bad)
                            else:
                                data = bad
                        dest.writestr(info, data)
                with self.assertRaises(ValueError):
                    patch.apply(self.base, damaged, result)
                self.assertFalse(result.exists())

    @mock.patch.dict(os.environ, GOWORK="off", GOPROXY="off")
    def test_executable_change_and_removing_all_assets(self):
        target, delta, result = (self.root / name for name in ["binary.zip", "delta.zip", "updated.zip"])
        (self.root / "main.go").write_text('package main\nfunc main() { println("new") }\n')
        desktop.build(self.root, target, "game", "linux-amd64", "release")
        patch.create(self.base, target, delta)
        with zipfile.ZipFile(delta) as z:
            self.assertEqual(z.namelist(), ["patch.json", "game", "build.json"])
            self.assertEqual(json.loads(z.read("patch.json"))["removed"],
                             ["assets/edit", "assets/keep", "assets/remove"])
            self.assertEqual(z.getinfo("game").external_attr >> 16, 0o100755)
        patch.apply(self.base, delta, result)
        self.assertEqual(target.read_bytes(), result.read_bytes())
