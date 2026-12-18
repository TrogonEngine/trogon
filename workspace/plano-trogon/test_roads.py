import unittest

import roads


def events():
    def event(name, action="pass", output=""):
        return dict(Package=roads.PACKAGE, Test=name, Action=action, Output=output)

    for i in range(100):
        name = f"{roads.SWEEP}/seed_{i:02d}"
        yield event(name, "output", roads.BODY)
        yield event(name, "output", f"visits=5 ticks=100 hash={i:016x}")
        yield event(name)
    yield event(roads.CONTROL, "output", "seed 3: " + roads.BLOCKED)
    yield event(roads.CONTROL)
    yield event(roads.SWEEP)
    yield event("")


class TestRoadSweep(unittest.TestCase):
    def test_complete(self):
        report = roads.summarize(events())
        self.assertTrue(report["passed"])
        self.assertEqual([row["seed"] for row in report["seeds"]], list(range(100)))

    def test_missing_evidence(self):
        for index in [0, 1, 2, 299, 300, 301, 302, 303]:
            data = list(events())
            del data[index]
            with self.subTest(index=index):
                self.assertFalse(roads.summarize(data)["passed"])

    def test_reject_fail_skip_duplicate_and_wrong_control(self):
        for index, key, value in [(1, "Output", "visits=5 ticks=123 hash=bad"),
                                  (2, "Action", "fail"), (5, "Action", "skip"),
                                  (300, "Output", "seed 3: blocked by water"),
                                  (301, "Action", "fail"), (303, "Action", "fail")]:
            data = list(events())
            data[index][key] = value
            with self.subTest(index=index):
                self.assertFalse(roads.summarize(data)["passed"])
        data = list(events())
        self.assertFalse(roads.summarize(data + data[:3])["passed"])
