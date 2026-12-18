"""Reject incomplete edits and unexpected asset writes in Studio window captures."""
import json
from pathlib import Path
import tempfile
import unittest

from transform_window import check_rig, check_reimport


class CharacterWindowTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.out = Path(tmp.name)
        self.example = self.out / "example"
        (self.example / "mesh").mkdir(parents=True)
        self.model = b'["Helmet","viseme.aa"]'
        (self.example / "mesh/guide.gltf").write_bytes(self.model)
        self.original = json.dumps(dict(
            rig=dict(slots=[dict(attach="head"), dict(attach="head")]),
            parts=["guide.gltf#Helmet"], speech="viseme.aa",
            lines=[dict(body=[dict(joint="head")]) for _ in range(2)]))
        (self.example / "mesh.character").write_text(self.original)

    def test_skeleton_references_on_every_line(self):
        preset = json.loads(self.original.replace('"head"', '"crown"'))
        preset["skeleton"] = [
            dict(joint="head", parent="", keep_world=True),
            dict(joint="head", rest=dict(translation=[.01, 0, 0], yaw=0, pitch=0, roll=0)),
            dict(joint="head", rename="crown")]
        preset["lines"][0]["clip"] = dict(
            source="animations/gestures.gltf", name="Look around",
            channels=[dict(joint=j, path="rotation") for j in ("crown", "hips")])
        (self.out / "undo.character").write_text(self.original)
        for phase in ("saved", "undo"):
            (self.out / (phase + ".gltf")).write_bytes(self.model)
        saved = self.out / "saved.character"
        saved.write_text(json.dumps(preset))
        check_rig(self.out, self.example)
        preset["lines"][1]["body"][0]["joint"] = "head"
        saved.write_text(json.dumps(preset))
        with self.assertRaisesRegex(RuntimeError, "missed a reference"):
            check_rig(self.out, self.example)

    def test_reimport_cancel_save_and_reopen(self):
        renamed = self.original.replace("Helmet", "Cap").replace("viseme.aa", "mouth.a")
        for phase in ("cancelled", "saved", "reopened"):
            (self.out / (phase + ".gltf")).write_bytes(b'["Cap","mouth.a"]')
            (self.out / (phase + ".character")).write_text(
                self.original if phase == "cancelled" else renamed)
        check_reimport(self.out, self.example)
        for file, corruption, message in [
            ("cancelled.character", renamed, "cancelling"),
            ("saved.gltf", "[]", "source bytes"),
            ("reopened.character", self.original, "after reopened"),
        ]:
            with self.subTest(file=file):
                path = self.out / file
                data = path.read_bytes()
                path.write_text(corruption)
                with self.assertRaisesRegex(RuntimeError, message):
                    check_reimport(self.out, self.example)
                path.write_bytes(data)
