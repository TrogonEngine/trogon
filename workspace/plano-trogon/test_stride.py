import unittest

import stride


def samples():
    for terrain in ("ramp", "step", "edge"):
        for tick in range(61, 421):
            z = -4.6 + 1.3*tick/60
            ground = {"ramp": .15*z, "step": .12 if z >= 0 else 0, "edge": min(z, 0)*.16}[terrain]
            phase, part = [("landing", .01), ("support", .2), ("roll", .5), ("swing", .8)][(tick-61)%4]
            for foot in range(2):
                yield dict(Terrain=terrain, Tick=tick, Foot=foot, Phase=phase, Part=part,
                           BodyZ=z, Ground=ground, Pelvis=.91, FlatPelvis=.94,
                           Slide=0, Gap=.05 if phase == "swing" else .001)


class Stride(unittest.TestCase):
    def test_contact_limit_excludes_swing(self):
        report = stride.phases(list(samples()))
        self.assertEqual(report["step"]["support"]["gap_mm"]["max"], 1)
        self.assertEqual(report["edge"]["swing"]["gap_mm"]["max"], 50)

    def test_bad_stance(self):
        for key, value in [("Gap", -.0011), ("Slide", .0011), ("Gap", float("nan")),
                           ("Pelvis", 2), ("Phase", "swing"), ("Ground", .4), ("Foot", 1)]:
            with self.subTest(key=key):
                rows = list(samples())
                rows[720][key] = value
                with self.assertRaises(ValueError):
                    stride.phases(rows)
        with self.assertRaisesRegex(ValueError, "pelvis never"):
            stride.phases([dict(r, Pelvis=r["FlatPelvis"]) for r in samples()])

    def test_moving_centres(self):
        lines = [f"{t} {t:016x} {t:016x} {t:016x}" for t in range(1, 601)]
        self.assertEqual(stride.centres(lines), 600)
        lines[44] = f"45 {45:016x} {46:016x} {45:016x}"
        with self.assertRaisesRegex(ValueError, "tick 45"):
            stride.centres(lines)
        with self.assertRaisesRegex(ValueError, "missing motion"):
            stride.centres([f"{t} {0:016x} {0:016x} {0:016x}" for t in range(1, 601)])
