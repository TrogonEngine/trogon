import json
from pathlib import Path
import tempfile
import unittest

from transform_window import check_regeneration


class RegenerationTest(unittest.TestCase):
    def test_interrupt_and_reopen(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            marker = {"id": "manual", "components": {"world.editor_info": {"locked": True},
                      "world.transform": {"position": [7, 3, -2]}}}
            (root / "manual.scene").write_text(json.dumps(dict(entities=[marker])))
            lines = []
            for name in ("initial", "cancelled", "edited", "restored", "distance", "near",
                         "wide", "saved", "reopened"):
                land = {}
                if name in ("edited", "saved", "reopened"):
                    land["seed"] = 43
                if name in ("distance", "wide", "saved", "reopened"):
                    land["view_distance"] = 288
                terrain = dict(components={"worlds.terrain": land})
                data = json.dumps(dict(entities=[marker, terrain]))
                (root / (name + ".scene")).write_text(data)
                if name == "cancelled":
                    lines.append("B08 43 256 true 2 7")
                seed, view = land.get("seed", 42), land.get("view_distance", 256)
                n = 9 if view == 288 else 7
                lines.append(f"B08 {seed} {view} false {n} {n}")
            lock = "B08 locked manual [7 3 -2]"
            (root / "reopen.log").write_text("\n".join([lock, "B08 play 43 288", lock, lines.pop()]))
            (root / "window.log").write_text("\n".join(lines))
            self.assertEqual(check_regeneration(root)["interrupted_after"], 2)
            for name, before, after in (
                ("cancelled.scene", "true", "false"), ("reopened.scene", "288", "256"),
                ("window.log", "true 2 7", "false 7 7"), ("window.log", "false 7 7", "false 5 5"),
                ("reopen.log", "play 43", "play 42"), ("reopen.log", "locked", "unlocked"),
            ):
                path = root / name
                original = path.read_text()
                path.write_text(original.replace(before, after, 1))
                with self.subTest(name=name, change=after), self.assertRaises(ValueError):
                    check_regeneration(root)
                path.write_text(original)
