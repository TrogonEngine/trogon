import unittest

import voice


def recording():
    markers = []
    for kind, n in [("lip", 47), ("phrase", 4), ("stress", 8)]:
        markers.extend(dict(Kind=kind, US=(i+1)*100_000) for i in range(n))
    rows = [dict(Cursor=1+i*60//1000, AudioUS=(i+1)*1000, Frame=True, Paused=False,
                 MouthMM=21 if i%2 else 5) for i in range(6620)]
    return dict(Samples=rows, Markers=markers), bytes([1])*voice.BYTES_PER_MS*len(rows)


class VoiceTest(unittest.TestCase):
    def test_first_crossing(self):
        trace, pcm = recording()
        stats = voice.measure(trace, pcm)
        self.assertEqual(len(stats["events"]), 59)
        self.assertEqual(stats["events"][0]["audio_ms"], 100)
        self.assertEqual(stats["events"][0]["face_ms"], 84)
        self.assertEqual(stats["p95_ms"], 16)
        voice.check("regular", stats)
        with self.assertRaisesRegex(ValueError, "pause"):
            voice.check("paused", stats)

    def test_incomplete_capture(self):
        trace, pcm = recording()
        with self.assertRaisesRegex(ValueError, "recording"):
            voice.measure(trace, pcm[:-1])
        with self.assertRaisesRegex(ValueError, "silent"):
            voice.measure(trace, bytes(len(pcm)))
        trace["Markers"].pop()
        with self.assertRaisesRegex(ValueError, "marker"):
            voice.measure(trace, pcm)

    def test_transition_between_frames(self):
        trace, pcm = recording()
        for row in trace["Samples"]:
            row["Cursor"] = min(row["Cursor"], 397)
        trace.update(SpeechTicks=398, FinalAdvance=2)
        voice.check("uneven", voice.measure(trace, pcm))
        trace.update(FinalAdvance=1)
        with self.assertRaisesRegex(ValueError, "incomplete speech"):
            voice.measure(trace, pcm)
        trace.update(SpeechTicks=397, FinalAdvance=2)
        with self.assertRaisesRegex(ValueError, "incomplete speech"):
            voice.measure(trace, pcm)

    def test_pauses_with_active_mixer(self):
        trace, pcm = recording()
        rows = trace["Samples"]
        for i in (5000, 3000, 1000):
            rows[i:i] = [dict(rows[i-1], Paused=True)]*300
            pos = i*voice.BYTES_PER_MS
            pcm = pcm[:pos]+bytes(300*voice.BYTES_PER_MS)+pcm[pos:]
        voice.check("paused", voice.measure(trace, pcm))
        pos = 1125*voice.BYTES_PER_MS
        with self.assertRaisesRegex(ValueError, "silence"):
            voice.check("paused", voice.measure(trace, pcm[:pos]+b"X"+pcm[pos+1:]))
        rows[1125] = dict(rows[1125], AudioUS=rows[1125]["AudioUS"]-1)
        with self.assertRaisesRegex(ValueError, "silence"):
            voice.check("paused", voice.measure(trace, pcm))

    def test_schedule_limit(self):
        trace, pcm = recording()
        for row in trace["Samples"][:300]:
            row["AudioUS"] += 65_000
        stats = voice.measure(trace, pcm)
        voice.check("uneven", stats)
        with self.assertRaisesRegex(ValueError, "tolerance"):
            voice.check("regular", stats)
