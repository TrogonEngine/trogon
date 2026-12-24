import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

import content


class ContentTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.base = Path(directory.name)
        self.spec = self.base / "content.json"
        for name in ["a/menu.screen", "a/hud/main.screen", "a/hud/debug.screen",
                     "a/debug.screen", "a/hud/layout.tmp", "b/menu.screen"]:
            path = self.base / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(name)

    def plan(self, roots, **fields):
        self.spec.write_text(json.dumps(dict(roots=roots, **fields)))
        return self.spec

    def test_roots_and_patterns(self):
        roots = [{"path": "b", "prefix": "demo/ui"},
                 {"path": "a", "include": ["**/*.screen", "hud/main.screen"],
                  "exclude": ["**/debug.screen"]}]
        selected = content.collect(self.plan(roots, required=["demo/ui/menu.screen", "hud/main.screen"]))
        self.assertEqual(list(selected), ["assets/demo/ui/menu.screen", "assets/hud/main.screen",
                                          "assets/menu.screen"])
        self.assertEqual(selected["assets/demo/ui/menu.screen"], self.base / "b/menu.screen")
        self.assertEqual(list(content.collect(self.plan(roots[::-1]))), list(selected))

    def test_single_star_and_case(self):
        root = {"path": "a", "include": ["*.screen", "HUD/*"], "exclude": ["d?bug.*"]}
        self.assertEqual(list(content.collect(self.plan([root]))), ["assets/menu.screen"])

    def test_literal_brackets(self):
        for name in ["old[1]/a.png", "old1/a.png", "old[!2]/a.png"]:
            path = self.base / "a" / name
            path.parent.mkdir()
            path.write_text(name)
        root = {"path": "a", "include": ["old*/*"], "exclude": ["old[1]/**"]}
        self.assertEqual(list(content.collect(self.plan([root]))), ["assets/old1/a.png", "assets/old[!2]/a.png"])
        root = {"path": "a", "include": ["old[?2]/*.png"]}
        self.assertEqual(list(content.collect(self.plan([root]))), ["assets/old[!2]/a.png"])

    def test_required_after_filtering(self):
        for name in ["menu.screen", "other", "ui/menu.screen", "ui/HUD/main.screen", "../escape"]:
            with self.subTest(name=name), self.assertRaises(ValueError):
                content.collect(self.plan([{"path": "a", "prefix": "ui", "exclude": ["menu.screen"]}],
                                          required=[name]))

    def test_collisions(self):
        for first, second in [("", ""), ("ui", "UI"), ("", "menu.screen")]:
            with self.subTest(first=first, second=second), self.assertRaisesRegex(ValueError, "collision"):
                content.collect(self.plan([{"path": "a", "prefix": first},
                                           {"path": "b", "prefix": second}]))

    def test_combined_limit(self):
        large = Mock()
        large.stat.return_value.st_size = 65 << 30
        with patch("desktop.collect_assets", return_value={"assets/file": large}):
            with self.assertRaisesRegex(ValueError, "128 GiB"):
                content.collect(self.plan([{"path": "a"}, {"path": "b", "prefix": "more"}]))

    def test_invalid_fields(self):
        for entry in [None, {}, {"path": ".."}, {"path": str(self.base / "a")},
                      {"path": "a", "prefix": "../escape"}, {"path": "a", "exclude": ["../tmp"]},
                      {"path": "a", "include": ["**.screen"]}, {"path": "a", "include": ["absent"]},
                      {"path": "a", "exclude": "*"}, {"path": "a", "include": []},
                      {"path": "a", "excludes": ["**"]}]:
            with self.subTest(entry=entry), self.assertRaises(ValueError):
                content.collect(self.plan([entry]))
        for raw in ['{"roots":[]}', '{"roots":[{"path":"a","path":"b"}]}',
                    '{"roots":[{"path":"a"}],"require":[]}']:
            self.spec.write_text(raw)
            with self.assertRaises(ValueError):
                content.collect(self.spec)

    def test_output_and_hidden(self):
        spec = self.plan([{"path": "a", "include": ["*.screen"]}])
        with self.assertRaisesRegex(ValueError, "output"):
            content.collect(spec, self.base / "a/hud/build.zip")
        (self.base / "a/.env").touch()
        with self.assertRaisesRegex(ValueError, "hidden"):
            content.collect(spec)

    @unittest.skipIf(os.name == "nt", "symlinks may require privileges")
    def test_symlinks(self):
        (self.base / "link").symlink_to(self.base / "a")
        for name in ["link/hud", "link"]:
            with self.assertRaisesRegex(ValueError, "symlink"):
                content.collect(self.plan([{"path": name}]))
        (self.base / "b/link").symlink_to(self.base / "a/menu.screen")
        with self.assertRaisesRegex(ValueError, "symlink"):
            content.collect(self.plan([{"path": "b", "exclude": ["link"]}]))
