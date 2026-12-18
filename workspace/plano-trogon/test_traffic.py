import unittest

import traffic


def recording():
    sequence = " ".join(map(str, range(100)))
    lines = [f"--- PASS: Test{name} (0.01s)" for name in traffic.TESTS]
    for seed in (1, 7, 42):
        lines.extend([f"    seed={seed} arrivals=100 ticks=200 min=0.61 collisions=0 wall=0 opposing=0 returns=0 max_wait_s=1.0",
                      f"    seed={seed} through=[{sequence}] order=[{sequence}]"])
    times = " ".join(map(str, range(1, 101)))
    for seed in (1, 7, 42, 9):
        for workers in (1, 4):
            prefix = f"    seed={seed} workers={workers} "
            lines.extend([prefix + "arrived=100 trips=150 ticks=100 retries=5 min=0.61 max_wait_s=0.0 max_goal_m=0.045 hash=1234567890abcdef",
                          prefix + f"first=[{sequence}] ticks=[{times}]"])
    return "\n".join(lines)


class TrafficTest(unittest.TestCase):
    def test_all_seeds(self):
        parsed = traffic.parse(recording())
        self.assertEqual(parsed["passage"]["42"]["order"], list(range(100)))
        self.assertEqual(parsed["roads"]["9"]["first_ticks"], list(range(1, 101)))

    def test_divergent_workers(self):
        for old, new in [("first=[0 1", "first=[1 0"), ("hash=1", "hash=2"),
                         ("ticks=[1 2", "ticks=[1 1")]:
            with self.assertRaisesRegex(ValueError, "worker"):
                traffic.parse(recording().replace(old, new, 1))

    def test_reject_incomplete_or_unsafe(self):
        for old, new in [("seed=1 ", "seed=7 "), ("TestSingleFile", "TestOther"),
                         ("through=[0 1", "through=[1 1"), ("order=[0 1", "order=[1"),
                         ("wall=0", "wall=1"), ("collisions=0", "collisions=4"),
                         ("min=0.61", "min=0.59"), ("ticks=[1 2", "ticks=[3 2"),
                         ("max_goal_m=0.045", "max_goal_m=0.051")]:
            with self.subTest(change=old), self.assertRaises(ValueError):
                traffic.parse(recording().replace(old, new, 1))
