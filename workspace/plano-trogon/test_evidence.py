import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import evidence
import validate


class EvidenceTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.folder = Path(folder.name)
        modules = patch.object(validate, "MODULES", ("core",))
        modules.start()
        self.addCleanup(modules.stop)
        self.path = self.folder / "report.json"
        self.report = dict(selection="verified", mode="combined", tags=[], full=False, passed=True,
                           groups=[dict(module="core", steps=[])])
        log = self.folder / "core-test.log"
        log.write_text('{"Package":"core","Test":"TestA","Action":"pass"}\n{"Package":"core","Action":"pass"}\n')
        (self.folder / "core-generate.log").touch()
        for name, args in validate.commands("combined", False).items():
            step = dict(name="core-"+name, command=["go", *args], seconds=1, passed=True, code=0)
            if name == "test":
                step.update(validate.events(log))
            self.report["groups"][0]["steps"].append(step)

    def check(self):
        self.path.write_text(json.dumps(self.report))
        return evidence.inspect(self.folder, "combined", "verified")

    def test_wrong_revision_and_mode(self):
        self.assertTrue(self.check()["passed"])
        self.report["full"] = True
        with self.assertRaisesRegex(ValueError, "configuration"):
            self.check()
        self.report["selection"] = "another"
        with self.assertRaisesRegex(ValueError, "different source"):
            self.check()

    def test_required_runner(self):
        self.assertTrue(self.check()["passed"])
        self.assertFalse(evidence.audit(self.folder, "verified")["passed"])
        self.report["groups"][0]["steps"].pop()
        with self.assertRaisesRegex(ValueError, "incomplete"):
            self.check()
        self.report["groups"].clear()
        with self.assertRaisesRegex(ValueError, "missing"):
            self.check()

    def test_exit_and_event_failure(self):
        self.report["groups"][0]["steps"][1]["code"] = 1
        self.assertEqual(self.check()["failed"], ["core-generate"])
        log = self.folder / "core-test.log"
        log.write_text(log.read_text().replace('"pass"', '"fail"'))
        with self.assertRaisesRegex(ValueError, "differs"):
            self.check()
        self.report["groups"][0]["steps"][0].update(validate.events(log))
        self.assertIn("core-test", self.check()["failed"])
