import json
from pathlib import Path
import tempfile
import unittest

import modules
import sdk_pins as pins


class PinTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.sdk = self.root / "sdk"
        self.sdk.mkdir()
        self.out = self.root / "report"
        (self.sdk/"go.mod").write_text("module " + pins.SDK)
        (self.sdk/"go.sum").write_text("test")
        (self.sdk/"VERSION").write_text("v1.0.0\n")
        (self.sdk/"demo.go").write_text("package trogon")
        self.name = modules.ORG + "agents"
        self.data = {"Module": {"Path": pins.SDK}, "Go": "1.27.0", "Toolchain": "go1.27.1",
                     "Require": [{"Path": self.name, "Version": "v1.0.0"}]}
        self.matrix = dict(sdk="v1.0.0", go="1.27.0", toolchain="go1.27.1",
                           modules=[dict(path=self.name, version="v1.0.0")])
        self.graph = f"{pins.SDK}\n{self.name} v1.0.0\nexample.org/dep v0.1.0\n"

    def fixture(self):
        self.out.mkdir()
        signature = pins.snapshot(self.sdk)
        report = dict(source=signature, after=signature, environment=pins.ENV, steps=[],
                      runner=modules.digest(Path(pins.__file__)), passed=True,
                      counts={"required": 1, "selected": 2, "trogon": 1})
        outputs = {"matrix": json.dumps(self.matrix), "requirements": json.dumps(self.data),
                   "graph": self.graph, "verify": "all modules verified\n", "toolchain": "go version go1.27.1 linux/amd64\n"}
        for name, cmd in pins.STEPS.items():
            stdout = self.out / f"{name}.stdout"
            stderr = self.out / f"{name}.stderr"
            stdout.write_text(outputs.get(name, ""))
            stderr.touch()
            report["steps"].append(dict(name=name, command=cmd, exit=0, stdout=modules.digest(stdout),
                                        stderr=modules.digest(stderr)))
        modules.dump(self.out / "report.json", report)
        return report

    def test_valid_and_stale(self):
        self.fixture()
        self.assertEqual(pins.verify(self.sdk, self.out)["selected"], 2)
        (self.sdk/"demo.go").write_text("package changed")
        with self.assertRaisesRegex(ValueError, "stale SDK source"):
            pins.verify(self.sdk, self.out)

    def test_reject_missing_and_failed_offline_tidy(self):
        report = self.fixture()
        step = report["steps"].pop()
        with self.assertRaisesRegex(ValueError, "tidy-offline"):
            pins.inspect(self.sdk, self.out, report)
        step["exit"] = 1
        report["steps"].append(step)
        with self.assertRaisesRegex(ValueError, "tidy-offline"):
            pins.inspect(self.sdk, self.out, report)

    def test_reject_stale_logs_and_source_drift(self):
        report = self.fixture()
        report["after"] = "changed"
        with self.assertRaisesRegex(ValueError, "SDK files changed"):
            pins.inspect(self.sdk, self.out, report)
        (self.out / "graph.stdout").write_text("different")
        with self.assertRaisesRegex(ValueError, "graph: stale"):
            pins.verify(self.sdk, self.out)

    def test_reject_graph_drift(self):
        for graph in (self.graph.replace("v1.0.0", "v1.1.0"), self.graph.rstrip()+" => ../local\n",
                      self.graph + self.name+" v1.0.0\n", self.graph + modules.ORG+"new v1.0.0\n"):
            with self.subTest(graph=graph), self.assertRaises(ValueError):
                pins.compare(self.sdk, self.data, self.matrix, graph)

    def test_reject_replacements_before_download(self):
        self.data["Replace"] = [{"New": {"Path": "../local"}}]
        with self.assertRaisesRegex(ValueError, "replacements"):
            pins.requirements(self.data)

    def test_incomplete_matrix(self):
        self.matrix["modules"].clear()
        with self.assertRaisesRegex(ValueError, "matrix"):
            pins.compare(self.sdk, self.data, self.matrix, self.graph)

    def test_outside_checkout_only(self):
        with self.assertRaisesRegex(ValueError, "outside"):
            pins.run(self.sdk, self.sdk/"output")
