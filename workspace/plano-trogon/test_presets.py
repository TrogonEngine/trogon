import copy
import unittest
import uuid

import presets


def actor(tick, index):
    keys = [str(uuid.UUID(int=25*index+k)) for k in range(1, 26)]
    names = ["smile", "blink"] + [f"cue{i}" for i in range(8)]
    weight = (tick-1)/120
    sign = 1 if index == 0 else -1
    return dict(Parts=keys[:4], Joints=keys[4:], Skin=f"{index:064x}", Global=f"{index+2:064x}",
                Body=dict(Position=[-.29*sign, 0, sign*(tick-40)*.0006]), Palette=1+index,
                Face=dict(Weights=[dict(Morph=name, Value=weight if i == index else 0)
                                   for i, name in enumerate(names)]),
                Draw=[dict(Target=(8, 7)[index], Weight=weight)])


class Presets(unittest.TestCase):
    def setUp(self):
        self.rows = [dict(Tick=t, State="0"*16, Actors=[actor(t, i) for i in range(2)])
                     for t in range(41, 121)]
        self.replay = copy.deepcopy(self.rows)

    def test_palette_offsets_are_frame_local(self):
        for frame in self.replay:
            for person in frame["Actors"]:
                person["Palette"] = 3-person["Palette"]
        report = presets.compare(self.rows, self.replay)
        self.assertEqual((report["pieces"], report["palette_reorders"]), (50, 80))

    def test_corrupt_frame(self):
        for path, value in [(("Joints", 5), str(uuid.UUID(int=51))),
                            (("Parts", 1), str(uuid.UUID(int=1))),
                            (("Skin",), f"{1:064x}"), (("Palette",), 2),
                            (("Global",), "a"*64), (("Draw", 0, "Target"), 7),
                            (("Face", "Weights", 0, "Value"), 0), (("Body", "Position", 2), 0)]:
            with self.subTest(path=path):
                person = copy.deepcopy(self.rows[11]["Actors"][0])
                self.replay[11]["Actors"][0] = person
                for key in path[:-1]:
                    person = person[key]
                person[path[-1]] = value
                with self.assertRaises(ValueError):
                    presets.compare(self.rows, self.replay)

    def test_changed_world(self):
        self.replay[-1]["State"] = "1"*16
        with self.assertRaisesRegex(ValueError, "divergent State"):
            presets.compare(self.rows, self.replay)
