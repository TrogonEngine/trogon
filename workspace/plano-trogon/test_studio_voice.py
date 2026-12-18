import unittest

from studio_voice import measure, PULSES, RATES


class StudioVoiceTest(unittest.TestCase):
    @staticmethod
    def trace(rate):
        frames = [ms*rate//1000 for ms in PULSES]
        return dict(rate=rate, mesh_frames=frames, sound_frames=frames[:], ticks=300,
                    block_frames=256, pause=True, seek=True, loss=True, fresh_output_on_replay=True)

    def test_signed_drift_and_absolute_percentile(self):
        for rate in RATES:
            trace = self.trace(rate)
            trace["sound_frames"][0] -= 3
            trace["sound_frames"][-1] += 1
            result = measure(trace, rate)
            self.assertAlmostEqual(result["drift_ms"], 4000/rate)
            self.assertAlmostEqual(result["max_abs_ms"], 3000/rate)
            self.assertAlmostEqual(result["p95_abs_ms"], 1000/rate)

    def test_reject_incomplete_transport_or_missed_cues(self):
        rate = 48000
        for field in ("pause", "seek", "loss", "fresh_output_on_replay", "ticks", "block_frames", "rate"):
            with self.subTest(field=field), self.assertRaises(ValueError):
                measure(dict(self.trace(rate), **{field: False}), rate)
        for field in ("sound_frames", "mesh_frames"):
            trace = self.trace(rate)
            trace[field][8] = trace[field][7]
            with self.assertRaises(ValueError):
                measure(trace, rate)
            trace[field].pop(8)
            with self.assertRaises(ValueError):
                measure(trace, rate)
