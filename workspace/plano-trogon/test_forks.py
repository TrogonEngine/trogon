import json
from pathlib import Path
import unittest

import fork_pairs
import forks
import platform_lineage as platform


class ForkChecks(unittest.TestCase):
    def test_historical_result_requires_the_named_test(self):
        def log(name, *actions):
            return b"\n".join(json.dumps(dict(Test=name, Action=a)).encode() for a in actions)
        result = fork_pairs.result
        self.assertEqual(result(log("A", "run", "pass"), "A", 0), "pass")
        self.assertEqual(result(log("A", "run", "fail"), "A", 1), "assertion failed")
        for events in (log("B", "run", "pass"), log("A", "run", "skip"), b"", log("A", "pass")):
            self.assertEqual(result(events, "A", 0), "inconclusive")
        failure = b'{"Action":"build-fail","Output":"undefined: X"}'
        self.assertEqual(result(failure, "A", 1, "undefined: X"), "API absent")
        self.assertEqual(result(failure, "A", 1, "undefined: Y"), "build failed")
        self.assertEqual(result(failure, "A", 1), "build failed")

    def test_build_exclusion_needs_evidence(self):
        for key in ("TestGoFiles", "XTestGoFiles"):
            self.assertEqual(platform.test_status({key: ["a.go"]}, "p/a.go"), "missing")
        self.assertEqual(platform.test_status({"IgnoredGoFiles": ["a.go"]}, "p/a.go"), "excluded by build")
        with self.assertRaises(ValueError):
            platform.test_status({}, "p/a.go")
        for counts in ({}, {"pass": 1, "skip": 1}, {"excluded by build": 1}, {"missing": 1}, {"fail": 1}):
            self.assertFalse(platform.successful(dict(code=0, counts=counts)))
        self.assertTrue(platform.successful(dict(code=0, counts={"pass": 1, "excluded by build": 1})))
        self.assertFalse(platform.successful(dict(code=1, counts={"pass": 1})))

    def test_lineage_requires_exact_path_and_blob(self):
        data = b'package a // github.com/gogpu/gogpu'
        path = "dir/file.go"
        history = {(path, platform.blob(data)): "commit"}
        self.assertEqual(platform.classify(path, data, data, history)[0], "identical")
        self.assertEqual(platform.classify(path, data, b"package a // "+platform.MODULE.encode(),
                                           history)[0], "relocated")
        self.assertEqual(platform.classify(path, data, b"package b", history)[0], "evolved")
        for name, src in (("other/file.go", data), (path, data+b" ")):
            with self.assertRaises(ValueError):
                platform.classify(name, src, src, history)

    def test_paired_coverage(self):
        calendar = Path(__file__).resolve().parents[1] / "integrated/trogon/docs/upstream/README.md"
        rows = [line.split("|") for line in calendar.read_text().splitlines() if line.startswith("| U")]
        self.assertEqual({r[1].strip() for r in rows if r[3].strip() == "carried"}, forks.TESTS.keys())
        tests = {fork_pairs.witness(case) for case in fork_pairs.CASES}
        for key, cases in forks.TESTS.items():
            self.assertTrue(set(cases.values()) <= tests, key)
        self.assertTrue(fork_pairs.MISSING.keys() <= fork_pairs.CASES.keys())
