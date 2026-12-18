import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import modules
import sdk_check


class SDKCheckTest(unittest.TestCase):
    def setUp(self):
        self.lines = []
        for name in sdk_check.STEPS:
            self.lines.append("== "+name)
            if name in ("test-agentapi", "race"):
                for p in sdk_check.AGENT_PACKAGES:
                    self.lines.append("ok  \t"+modules.ORG+p+"\t1.23s")
                    if name == "race" and p.startswith("trogon/"):
                        self.lines.append(self.lines[-1])
        self.lines.append("all checks passed")

    def test_missing_step_or_variant(self):
        self.assertTrue(sdk_check.assess(self.lines, 0, [])["passed"])
        self.assertFalse(sdk_check.assess(self.lines, 1, [])["passed"])
        self.assertFalse(sdk_check.assess(self.lines, 0, ["M go.mod"])["passed"])
        for i in range(len(self.lines)):
            with self.subTest(removed=self.lines[i]):
                self.assertFalse(sdk_check.assess(self.lines[:i]+self.lines[i+1:], 0, [])["passed"])
        for error in ("--- FAIL: TestLicences", "FAILED: race", "WARNING: DATA RACE"):
            self.assertFalse(sdk_check.assess([error, *self.lines], 0, [])["passed"])

    @patch.object(modules, "verify")
    def test_stale_sdk_or_changed_log(self, _verify):
        with tempfile.TemporaryDirectory() as tmp:
            stage = Path(tmp)
            log, source = stage/"check.log", stage/"source.json"
            source.write_text("sdk1")
            log.write_text("\n".join(self.lines)+"\n")
            report = dict(selection=modules.digest(source), log=modules.digest(log),
                          command=sdk_check.COMMAND, workspace="off", exit=0, drift=[],
                          **sdk_check.assess(self.lines, 0, []))
            (stage/"result.json").write_text(json.dumps(report))
            self.assertTrue(sdk_check.verify(stage, stage))
            source.write_text("sdk2")
            with self.assertRaisesRegex(ValueError, "stale"):
                sdk_check.verify(stage, stage)
            source.write_text("sdk1")
            log.write_text("all checks passed\n")
            with self.assertRaisesRegex(ValueError, "stale"):
                sdk_check.verify(stage, stage)
