from copy import deepcopy
import unittest

import tours


def sample():
    a, b = dict(X=0, Z=0), dict(X=1, Z=0)
    return dict(Workers=4, Ticks=42, MinOffset=-0.01, MaxOffset=0.02, MaxRise=0.1,
                Regions=[dict(From=1+5*i, Visited=i, Player=a if i < 2 else b,
                              Resident=[a, b], Ground=[a, b]) for i in range(6)])


class TourTest(unittest.TestCase):
    def test_boundary_and_coverage(self):
        row = sample()
        self.assertEqual(tours.validate(row, 4, 42, 11), [11])
        for key, value in [("From", 6), ("Visited", 4), ("Player", dict(X=3, Z=3)),
                           ("Resident", []), ("Ground", [dict(X=0, Z=0)]),
                           ("Resident", [dict(X=1, Z=0)]*2)]:
            changed = sample()
            changed["Regions"][2][key] = value
            with self.subTest(key=key), self.assertRaises(ValueError):
                tours.validate(changed, 4, 42, 11)
        for bad in (dict(MaxRise=0.4), dict(MinOffset=-0.03), dict(MaxOffset=0.36),
                    dict(Workers=2), dict(Ticks=40)):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                tours.validate(dict(row, **bad), 4, 42, 11)
        with self.assertRaises(ValueError):
            tours.validate(row, 4, 42, 12)

    def test_temporary_stream_difference(self):
        row = sample()
        other = deepcopy(row)
        other["Workers"] = 2
        tours.compare(row, other)
        # The same final region and same counts can hide a different cell.
        middle = other["Regions"][3]
        middle["Resident"] = middle["Ground"] = [dict(X=-1, Z=0), dict(X=1, Z=0)]
        tours.validate(other, 2, 42, 0)
        with self.assertRaisesRegex(ValueError, "tick 16"):
            tours.compare(row, other)
