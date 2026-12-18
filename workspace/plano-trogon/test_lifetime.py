"""Fail closed on incomplete window, queue, adapter and release evidence."""

import json
import unittest

import allocator
import lifetime

TRACE = """VK + Instance 1
VK + Device 2
VK + SurfaceKHR 3
VK + SwapchainKHR 4 2 160 128
VK = QueueSubmit 0
moved 0 0 85 93
VK = QueuePresentKHR -1000001004
VK + SwapchainKHR 5 2 240 156
VK - SwapchainKHR 4
VK = QueueSubmit 0
VK = QueuePresentKHR 0
VK = DeviceWaitIdle 0
VK - SwapchainKHR 5
VK - SurfaceKHR 3
VK - Device 2
VK - Instance 1
"""


class LifetimeTest(unittest.TestCase):
    def test_allocator_requires_every_window_and_final_trim(self):
        log = "--- PASS: TestVulkanWindowReopen (1s)\n"
        stats = "Total (incl. mmap):\nsystem bytes = 2048\nin use bytes = 512\n"
        for i in range(1, 97):
            row = dict(
                index=i, pid=52, caps=dict(Adapter="NVIDIA"), window=dict(Presents=3)
            )
            if i == 1 or i % 16 == 0:
                log += f"SAMPLE {i} closed VmRSS: 3500 kB\n" + stats
            if i == 96:
                log += (
                    "SAMPLE 96 go VmRSS: 3400 kB\nSAMPLE 96 glibc VmRSS: 1100 kB\n"
                    + stats
                )
            log += "released " + json.dumps(row) + "\n"
        values = allocator.parse(log, "nvidia")
        self.assertEqual(values[-1]["glibc_in_use_bytes"], 512)
        self.assertNotIn("glibc_in_use_bytes", values[-2])
        self.assertEqual(values[-1]["rss_kib"], 1100)
        for bad in (
            log.replace(stats, "", 1),
            log.replace("96 glibc", "96 go"),
            log.replace('"pid": 52', '"pid": 23', 1),
            log.replace("NVIDIA", "other", 1),
            log.replace('"Presents": 3', '"Presents": 0', 1),
        ):
            with self.assertRaises(ValueError):
                allocator.parse(bad, "nvidia")

    def test_reused_handles_after_idle(self):
        result = lifetime.objects(TRACE * 2)
        self.assertEqual(2, result["cycles"])
        self.assertEqual(4, result["released"]["SwapchainKHR"])
        self.assertEqual(2, result["calls"]["resize_present_-1000001004"])
        self.assertEqual(0, result["live_at_end"])
        self.assertFalse(result["queue_pending"])

    def test_lost_or_duplicate_handle(self):
        for bad in (
            TRACE.replace("VK - SurfaceKHR 3", ""),
            TRACE.replace("VK + Device 2", "VK + Device 2\nVK + Device 2"),
            TRACE.replace("VK - Device 2", "VK - Device 22"),
            TRACE.replace("VK - Instance 1", ""),
            "",
        ):
            with self.subTest(text=bad), self.assertRaises(ValueError):
                lifetime.objects(bad)

    def test_idle_follows_last_submission(self):
        for bad in (
            TRACE.replace("VK = DeviceWaitIdle 0", ""),
            TRACE.replace("VK = DeviceWaitIdle 0", "VK = DeviceWaitIdle -4"),
            TRACE.replace("VK - Device 2", "VK = QueueSubmit 0\nVK - Device 2"),
        ):
            with self.subTest(text=bad), self.assertRaises(ValueError):
                lifetime.objects(bad)

    def test_resize_requires_replacement_and_presentation(self):
        for bad in (
            TRACE.replace("moved 0 0 85 93", ""),
            TRACE.replace("240 156", "160 128"),
            TRACE.replace("VK = QueuePresentKHR 0", ""),
            TRACE.replace("-1000001004", "-4"),
        ):
            with self.subTest(text=bad), self.assertRaises(ValueError):
                lifetime.objects(bad)

    def test_all_cycles_in_one_process(self):
        log = "--- PASS: TestVulkanReopen (1s)\n"
        for i in range(1, 33):
            row = dict(index=i, pid=52, caps=dict(Backend="vulkan", Adapter="NVIDIA"))
            log += "released " + json.dumps(row) + "\n"
        self.assertEqual(
            32, len(lifetime.assess(log, "headless", "nvidia", 0, False)["cycles"])
        )
        for bad in (
            log.replace("PASS", "SKIP"),
            log.replace('"pid": 52', '"pid": 23', 1),
            log.replace('"index": 19', '"index": 20'),
            log.replace("NVIDIA", "llvmpipe", 1),
            log.replace("vulkan", "software", 1),
            log[: log.rfind("released")],
        ):
            with self.assertRaises(ValueError):
                lifetime.assess(bad, "headless", "nvidia", 0, False)
