import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import evidence
import modules
import validate


class EvidenceTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.folder = Path(folder.name)
        members = patch.object(validate, "MODULES", ("core",))
        members.start()
        self.addCleanup(members.stop)
        self.path = self.folder / "report.json"
        self.report = dict(runners=validate.runner_hashes(), selection="verified", mode="combined",
                           environment={"GOWORK": "go.work"}, tags=[], full=False, passed=True,
                           groups=[dict(module="core", steps=[])])
        log = self.folder / "core-test.log"
        log.write_text('{"Package":"core","Test":"TestA","Action":"pass"}\n{"Package":"core","Action":"pass"}\n')
        (self.folder / "core-generate.log").touch()
        for name, args in validate.commands("combined", False).items():
            step = dict(name="core-"+name, command=["go", *args], seconds=1, passed=True, code=0)
            step["sha256"] = modules.digest(self.folder / (step["name"] + ".log"))
            if name == "test":
                step.update(validate.events(log))
            self.report["groups"][0]["steps"].append(step)

    def test_reject_warm_gpu_cache(self):
        self.report["groups"][0]["module"] = "gpu"
        with patch.object(validate, "MODULES", ("gpu",)):
            for env in ({}, {"__GL_SHADER_DISK_CACHE": "1"}):
                self.report["groups"][0]["environment"] = env
                with self.assertRaisesRegex(ValueError, "shader disk cache"):
                    self.check()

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
        self.report["groups"][0]["steps"][0].update(validate.events(log), sha256=modules.digest(log))
        self.assertIn("core-test", self.check()["failed"])

    def test_missing_mode_and_runner_change(self):
        result = evidence.audit(self.folder, "verified")
        self.assertEqual(result["modes"]["standalone"]["status"], "missing")
        self.report["runners"] = {}
        with self.assertRaisesRegex(ValueError, "runner"):
            self.check()

    def test_replaced_generator_log(self):
        (self.folder / "core-generate.log").write_text("unexpected output")
        with self.assertRaisesRegex(ValueError, "core-generate: log differs"):
            self.check()

    def test_partial_stream_is_not_a_pass(self):
        log = self.folder / "core-test.log"
        with log.open("a") as stream:
            stream.write('{"Package":"other","Action":"start"}\n')
            stream.write('{"Package":"other","Action":"run","Test":"TestPending"}\n')
        self.report["groups"][0]["steps"][0].update(validate.events(log), sha256=modules.digest(log))
        checked = self.check()
        self.assertFalse(checked["passed"])
        self.assertEqual(checked["failed"], ["core-test"])
        self.assertEqual(checked["results"]["core"]["core-test"]["incomplete"],
                         ["other/", "other/TestPending"])

    def test_workspace_cannot_substitute_for_standalone(self):
        self.report["environment"]["GOWORK"] = "off"
        with self.assertRaisesRegex(ValueError, "GOWORK"):
            self.check()
