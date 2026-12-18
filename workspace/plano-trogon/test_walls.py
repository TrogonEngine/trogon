import unittest

import walls


class WallReportTest(unittest.TestCase):
    def setUp(self):
        self.data = dict(Lanes=64, Ticks=8, Hz=60, Results=[
            dict(Shape=shape, Thickness=width, Speed=speed, Ratio=speed / 60 / width,
                 Contacts=64, Crossed=0, Missed=0, Replay=True, Trace="ab" * 32, NSPerBodyTick=1000)
            for shape in ("sphere", "capsule", "box")
            for speed in (1, 2, 4, 8, 16, 32, 64, 100, 200, 400, 600, 800, 1000)
            for width in (.001, .01, .1)])

    def test_first_bad_speed(self):
        self.assertIsNone(walls.summarize(self.data)["box"]["first_bad_mps"])
        self.data["Results"][4]["Crossed"] = 1
        self.data["Results"][7]["Missed"] = 1
        self.data["Results"][-1]["Replay"] = False
        shapes = walls.summarize(self.data)
        self.assertEqual(shapes["sphere"]["first_bad_mps"], 2)
        self.assertEqual(shapes["sphere"]["missed"], 1)
        self.assertEqual(shapes["box"]["first_bad_mps"], 1000)
        self.assertIsNone(shapes["capsule"]["first_bad_mps"])

    def test_incomplete_or_invalid_trial(self):
        self.data["Results"][-1]["Trace"] = ""
        with self.assertRaises(ValueError):
            walls.summarize(self.data)
        self.data["Results"].pop()
        with self.assertRaises(ValueError):
            walls.summarize(self.data)
