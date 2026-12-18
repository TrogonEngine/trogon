import unittest

import seams


def traversal():
    result = []
    for i in range(257):
        x = 32 - abs(i - 128) / 2
        result.append(dict(Frame=i, X=x, Z=x, View=64 + 32 * ((i // 32) % 2),
                           Uploads=2, Holes=0, Shared=98, Mixed=8, Corners=46,
                           Patches=69, Draws=73, Instances=79, HeapBytes=1024,
                           TaggedBytes=950, ReadbackNS=1+i, SubmitNS=2+i))
    return result


class SeamsTest(unittest.TestCase):
    def test_route(self):
        rows = traversal()
        result = seams.summarize(rows)
        self.assertEqual(result["statistics"]["SubmitNS"]["p99"], 256)
        self.assertEqual(result["corners"], 257 * 46)
        for missing in [rows[:-1], rows[1:] + rows[:1], list(reversed(rows))]:
            with self.assertRaises(ValueError):
                seams.summarize(missing)

    def test_missing_ground_or_detail_changes(self):
        for key, value in [("X", 3), ("Z", 1), ("View", 96), ("Holes", 1), ("Uploads", 6),
                           ("HeapBytes", 0), ("SubmitNS", -1), ("Corners", 0), ("Draws", 0)]:
            rows = traversal()
            rows[128][key] = value
            with self.subTest(key=key), self.assertRaises(ValueError):
                seams.summarize(rows)
        rows = traversal()
        for row in rows[128:]:
            row["Mixed"] = 0
        with self.assertRaises(ValueError):
            seams.summarize(rows)
