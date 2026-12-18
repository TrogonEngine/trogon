import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import inventory
import modules


class ModuleTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)

    def test_dependency_order(self):
        requires = {"sdk": {"core", "render"}, "render": {"core"}, "core": {"outside"}}
        self.assertEqual(modules.order(requires), ["core", "render", "sdk"])
        requires["core"].add("sdk")
        with self.assertRaisesRegex(ValueError, "cycle"):
            modules.order(requires)

    def test_local_release_line(self):
        digest = "d"*64
        for base, expected in [(None, "v0.1.0"), ("v0.1.0-alpha.4", "v0.1.0"),
                               ("v0.0.0-20261216190710-169006460ea6", "v0.1.0"),
                               ("v0.56.1-0.20261216115945-fbe4ac4a9646", "v0.56.1")]:
            self.assertEqual(modules.local_version(base, digest), expected+"-alpha.local.h"+"d"*24)

    def test_untrusted_sums(self):
        known = {"example.org/game v1.0.0 h1:first"}
        path = self.root / "go.sum"
        path.write_text("example.org/game v1.0.0 h1:first\n")
        modules.check_sums(self.root, known)
        path.write_text("example.org/game v1.0.0 h1:second\n")
        with self.assertRaisesRegex(ValueError, "unchecked sums"):
            modules.check_sums(self.root, known)

    def test_graph_rejects_local_paths(self):
        with patch.object(modules, "run", return_value="sdk\nrender v1.0.0 => ../render\n"):
            with self.assertRaisesRegex(ValueError, "replacements"):
                modules.graph(self.root, {})

    @patch.object(modules, "NAMES", ("core",))
    def test_stale_selection_archive_or_source(self):
        folder = self.root/"modules/core"
        folder.mkdir(parents=True)
        proxy = self.root/"proxy"
        proxy.mkdir()
        for p in (folder/"core.go", proxy/"core.zip", self.root/"versions.json"):
            p.write_bytes(b"original")
        source = dict(selection="engine", packaging=modules.digest(modules.PACKAGING),
                      archive_tool=modules.digest(modules.ZIP), versions=modules.digest(self.root/"versions.json"),
                      proxy=modules.files(proxy), modules={"core": dict(directory="core",
                      source=inventory.digest(modules.files(folder)))})
        modules.check_stage(self.root, source, "engine")
        with self.assertRaisesRegex(ValueError, "selection"):
            modules.check_stage(self.root, source, "previous")
        for path, message in ((folder/"core.go", "source drift"), (proxy/"core.zip", "proxy"),
                              (self.root/"versions.json", "matrix")):
            path.write_bytes(b"changed")
            with self.assertRaisesRegex(ValueError, message):
                modules.check_stage(self.root, source, "engine")
            path.write_bytes(b"original")
