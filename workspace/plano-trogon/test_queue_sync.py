import unittest

import queue_sync as sync


class SubmissionTests(unittest.TestCase):
    def setUp(self):
        self.acquired = [[12, 0, 20]]
        self.presented = [[[12], [0], [30, 31]]]
        self.queue = [
            dict(
                ops=["upload", "read", "thumbnail", "read"],
                surface=False,
                waits=[],
                signals=[81],
            ),
            dict(ops=["resolve"], surface=True, waits=[20, 81], signals=[30]),
            dict(ops=["direct"], surface=True, waits=[], signals=[31]),
        ]

    def check(self):
        sync.verify_frame(3, self.acquired, self.presented, self.queue)

    def test_queue_relay_and_two_surface_passes(self):
        self.check()
        for index in (0, 2):
            self.queue[index]["waits"].append(20)
            with self.assertRaisesRegex(ValueError, "acquire"):
                self.check()
            self.queue[1]["waits"].remove(20)
            with self.assertRaisesRegex(ValueError, "acquire"):
                self.check()
            self.setUp()

    def test_each_present_wait_has_one_surface_producer(self):
        for signals in ([], [30], [31, 31]):
            self.queue[2]["signals"] = signals
            with self.assertRaisesRegex(ValueError, "signal"):
                self.check()
        self.queue[2]["signals"] = []
        self.queue[0]["signals"].append(31)
        with self.assertRaisesRegex(ValueError, "signal"):
            self.check()

    def test_present_wrong_index_twice_or_null(self):
        for presented in (
            self.presented * 2,
            [[[12], [1], [30, 31]]],
            [[[12], [0], [30, 30]]],
            [[[12], [0], [30, 0]]],
        ):
            with self.assertRaises(ValueError):
                sync.verify_frame(3, self.acquired, presented, self.queue)

    def test_resolve_uses_current_image_and_four_samples(self):
        def resolve(dst, samples):
            return sync.classify(
                [["pass", [41, dst]], ["draw", 3]], {1, 2}, {41: samples}, 2
            )

        self.assertEqual(resolve(2, 4), (["resolve"], True))
        for dst, count in [(1, 4), (2, 1)]:
            with self.assertRaises(ValueError):
                resolve(dst, count)
        with self.assertRaises(ValueError):
            sync.classify([["read", 1]], {1, 2}, {}, 1)

    def test_stale_extent_is_rejected_at_acquire(self):
        with self.assertRaisesRegex(ValueError, "surface size"):
            sync.audit(
                'MIX begin 0 0\nQTRACE ["extent",1,240,156]\nQTRACE ["images",1,[42]]\n'
                'QTRACE ["acquire",1,0,20,0]',
                True,
                {},
            )


def markers(delay):
    lines = ["--- PASS: TestMixedQueue (1s)", "MIX adapter NVIDIA"]
    for i in range(18):
        lines.append(f"MIX begin {i} {i % 6}")
        if i % 6 != 5:
            lines.append(
                "MIX size " + ("240 156" if 6 + delay <= i < 12 + delay else "160 128")
            )
        for name in sync.expected(i):
            lines.append("MIX " + name)
            if name == "read":
                lines.append("MIX pixels 468")
        if i in (5, 11):
            lines.append("MIX resize " + ("240 156" if i == 5 else "160 128"))
        lines.append(f"MIX end {i}")
    return "\n".join(lines)


class ValidationTests(unittest.TestCase):
    def test_idle_resize_settles(self):
        self.assertEqual(
            sync.workload(markers(2), True)["transitions"],
            {8: "240 156", 14: "160 128"},
        )
        with self.assertRaisesRegex(ValueError, "settle"):
            sync.workload(markers(3), True)
        with self.assertRaises(ValueError):
            sync.workload(markers(0).replace("pixels 468", "pixels 0", 1), True)

    def test_missing_validation_or_hazard(self):
        text = markers(0)
        with self.assertRaisesRegex(ValueError, "synchronization validation"):
            sync.assess(text, "nvidia", False, True)
        text += "\nKhronos Validation Layer Active:\nCurrent Enables: VK_VALIDATION_FEATURE_ENABLE_SYNCHRONIZATION_VALIDATION_EXT.\nCurrent Disables: None."
        self.assertEqual(
            sync.assess(text, "nvidia", False, True)["checked_readbacks"], 35
        )
        for message in ("SYNC-HAZARD", "Validation Warning", "VUID-1234", "SKIP"):
            with self.assertRaises(ValueError):
                sync.assess(text + "\n" + message, "nvidia", False, True)
