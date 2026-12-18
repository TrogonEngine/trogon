import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import integrate
import inventory
import refresh
import validate


class IntegrationTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = root = Path(tmp.name)
        (root / "core").mkdir()
        (root / "core/src.go").write_text("package core\n")
        self.info = {"sha256": inventory.digest({})}
        data = dict(inventory=self.info["sha256"], sources=integrate.sources(root), workspace={},
                    patches={p.name: inventory.describe(p, "source")["sha256"] for p in integrate.PATCHES})
        for name in ("go.work", "go.work.sum"):
            (root / name).touch()
            data["workspace"][name] = inventory.describe(root / name, "workspace")["sha256"]
        self.signature = inventory.digest(data)
        (root / "selection.json").write_text(json.dumps(dict(data, sha256=self.signature)))

    def test_studio_example_replay(self):
        source = self.root / "modified"
        target = self.root / "replay"
        for base in (source, target):
            (base / "editor-src").mkdir(parents=True)
        data = b"\x89PNG\r\n\x1a\n\x00\xff"
        image = Path("editor-src/expedition preview.png")
        code = Path("editor-src/main.go")
        (source / image).write_bytes(data)
        (source / code).write_text("package main\n")
        delta = self.root / "studio.patch"
        delta.write_text("".join(refresh.delta(target, source, ["editor-src"])))
        integrate.apply_delta(target, delta)
        self.assertEqual((target / image).read_bytes(), data)
        self.assertEqual((target / code).read_bytes(), (source / code).read_bytes())

    def test_drift(self):
        self.assertEqual(integrate.verify(self.root, self.info), self.signature)
        with patch.object(integrate, "PATCHES", []), self.assertRaisesRegex(ValueError, "patch changed"):
            integrate.verify(self.root, self.info)
        for name, expected in (("core/src.go", "core"), ("go.work", "workspace input"),
                               ("go.work.sum", "workspace input")):
            with self.subTest(file=name):
                path = self.root / name
                before = path.read_bytes()
                path.write_bytes(before + b"modified")
                with self.assertRaisesRegex(ValueError, expected):
                    integrate.verify(self.root, self.info)
                path.write_bytes(before)
        (self.root / "core/extra.go").touch()
        with self.assertRaisesRegex(ValueError, "core"):
            integrate.verify(self.root, self.info)

    def test_graph(self):
        base = dict(modules={"foo": {"local": "m11-m12/render"}}, edges=["foo bar"], toolchain="go1.27.0")
        info = {"workspaces": {"m13-m16": {"workspace": base}}}
        staged = dict(base, modules={"foo": {"local": "render"}})
        integrate.verify_graph(staged, info)
        for key, value in (("modules", {}), ("edges", []), ("toolchain", "go1.28.0")):
            with self.assertRaisesRegex(ValueError, "graph"):
                integrate.verify_graph(dict(staged, **{key: value}), info)

    def test_report_distinguishes_skips_from_success(self):
        sample = self.root / "test.log"
        events = [dict(Package="demo", Test="Audio", Action="output", Output="no device"),
                  dict(Package="demo", Test="Audio", Action="skip"),
                  dict(Package="demo", Test="Read", Action="pass"),
                  dict(Package="demo", Test="Write", Action="fail"),
                  dict(Package="demo", Action="fail")]
        sample.write_text("diagnostic\n" + "\n".join(map(json.dumps, events)))
        data = validate.events(sample)
        self.assertEqual(data["skipped"], [{"test": "demo/Audio", "reason": "no device"}])
        self.assertEqual(data["passed_count"], 1)
        self.assertEqual(data["failed"], ["demo/Write", "demo/"])

    def test_packaged_gpu_references(self):
        validate.verify_gpu_references(integrate.ROOT)
        data = self.root / "no-replace/gpu" / validate.GPU_DATA
        data.mkdir(parents=True)
        with self.assertRaisesRegex(ValueError, "api_rust.txt"):
            validate.verify_gpu_references(self.root)
        (data / "api_rust.txt").write_bytes(b"truncated")
        with self.assertRaisesRegex(ValueError, "api_rust.txt"):
            validate.verify_gpu_references(self.root)

    def test_gpu_graph_reads_disposable_worktree(self):
        work = self.root / "work"
        gpu = work / "gpu"
        gpu.mkdir(parents=True)
        (gpu / ".gitignore").write_text("*.go\n")
        (gpu / "driver.go").write_text("package first\n")
        outer = dict(os.environ, GIT_INDEX_FILE=str(self.root / "external-index"))
        env = validate.gpu_environment(work, outer)
        (gpu / "driver.go").write_text("package second\n")
        result = subprocess.check_output(["git", "grep", "package", "--", "*.go"],
                                         cwd=gpu, env=env, text=True)
        self.assertEqual(result, "driver.go:package second\n")
        self.assertFalse((gpu / ".git").exists())
        self.assertFalse((self.root / "external-index").exists())

    def test_gpu_graph_rejects_changed_reference(self):
        (self.root / "gpu").mkdir()
        with patch.dict(validate.GPU_GOLDENS, {"api_wasm.txt": "changed"}):
            with self.assertRaisesRegex(ValueError, "GPU API references changed"):
                validate.gpu_environment(self.root, os.environ)
