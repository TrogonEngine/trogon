import copy
import json
import unittest

import experiment as lab


class ExperimentTest(unittest.TestCase):
    def setUp(self):
        secret = self.secret = "/home/test/private prompt reply token=fixture"
        self.versions = dict(baseline_sha256="a" * 64, variant_sha256="b" * 64)
        self.failure = dict(
            baseline=dict(scenario_hash="a"*64, seed=42, hash="1"*16, action=secret),
            variant=dict(scenario_hash="b"*64, seed=42, hash="2"*16, step=32, tick=729,
                         predicate="pumps", failure=secret, previous_actions=secret),
            first_changed_tick=529, matched_ticks=528, checkpoint_tick=209,
            replayed_variant=True, incomplete_capture=False,
            window=[dict(tick=529, expected_hash="3"*16, actual_hash="4"*16, prompt=secret,
                         changes=[dict(field=k, expected=True, actual=False)
                                  for k in ("input.interact", "hall.carrying")])],
            control=dict(matches_baseline_every_tick=True, replaced_input_tick=529,
                         final_hash="1"*16, restored_predicate="pumps", debug=secret))
        self.result = dict(parameter="step_height_cm", seed=42, runs=216, min_cm=20, max_cm=55,
                           summary=secret, routes=[
                               dict(name=name, goal=goal, start_tick=10, start_hash="5"*16, path=secret,
                                    samples=[dict(value=n, hash=f"{n:016x}", steps=32,
                                                  observed=dict(action=goal, reply=secret))
                                             for n in range(20, 56)])
                               for name, goal in lab.APPROACHES])

    def test_only_typed_evidence(self):
        failure = lab.diagnosis(self.failure, self.versions)
        sweep = lab.sweep(self.result)
        self.assertEqual((failure["first_changed_tick"], failure["failed_tick"]), (529, 729))
        self.assertNotIn(self.secret, json.dumps([failure, sweep]))
        self.assertEqual(sweep["order"], [list(range(20, 56)), list(range(55, 19, -1))])
        self.result["routes"][2]["samples"][10]["hash"] = self.secret
        with self.assertRaises(ValueError):
            lab.sweep(self.result)

    def test_missing_reordered_and_tampered(self):
        sweep = lab.sweep(self.result)
        changed = copy.deepcopy(sweep)
        changed["approaches"][1]["samples"][9]["hash"] = "a"*16
        with self.assertRaises(ValueError):
            lab.verify_report(sweep, changed)
        items = self.result["routes"][0]["samples"]
        items.reverse()
        with self.assertRaises(ValueError):
            lab.sweep(self.result)
        items.reverse()
        items.pop()
        with self.assertRaises(ValueError):
            lab.sweep(self.result)

    def test_changed_input_or_missing_control(self):
        with self.assertRaises(ValueError):
            lab.diagnosis(self.failure, dict(self.versions, variant_sha256="c"*64))
        self.failure["control"]["matches_baseline_every_tick"] = False
        with self.assertRaises(ValueError):
            lab.diagnosis(self.failure, self.versions)
        self.failure["incomplete_capture"] = True
        with self.assertRaises(ValueError):
            lab.diagnosis(self.failure, self.versions)
