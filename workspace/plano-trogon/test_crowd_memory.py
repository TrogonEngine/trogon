import json
import unittest

import crowd_memory
import distance


def benchmark():
    rows = []
    for shot in crowd_memory.CASES:
        for _ in range(3):
            rows.append('render: adapter backend=vulkan type=discrete-gpu adapter="RTX" driver=620 window=false')
            rows.append('CROWD_SAMPLE '+json.dumps(dict(device="RTX, 620, 1200, 8192", name=shot,
                end_tick=490, end_state="0123456789abcdef", skipped_draws=0, palettes_last_frame=100,
                frame_ns=[5_000_000]*247+[6_000_000]*3, go_heap_bytes=1<<20, vulkan_heap_bytes=20<<20,
                draws=500, instances=750)))
    return "\n".join(rows)+"\nPASS\n"


def sweep():
    a = [dict(frame=i,tick=100+i,state=str(i),eye=[1,2,i],focus=[0,1,0],joints=21 if i<50 else 7,
              distance_m=i+1,period=1 if i<100 else 2,updated=i<100 or i%2==0,view_z_m=i+1,
              last_split_m=40,triangles=900-i,caster_tests_passed=int(i<70),board_used_mib=500,
              heap_bytes=100,vulkan_bytes=100) for i in range(361)]
    return a, [dict(r,joints=21) for r in a]


class CrowdMemory(unittest.TestCase):
    def test_three_trials(self):
        row = crowd_memory.parse(benchmark())["medians"]["crowd"]
        self.assertEqual((row["p99_ms"],row["go_heap_mib"],row["board_used_mib"]),(6,1,1200))

    def test_change_adapter_or_timing(self):
        for old,new in [('RTX, 620','RTX, 621'),('5000000','-1'),('012345','412345'),
                        ('"skipped_draws": 0','"skipped_draws": 1'),('CROWD_SAMPLE','OMITTED')]:
            with self.subTest(change=old), self.assertRaises(ValueError):
                crowd_memory.parse(benchmark().replace(old,new,1))

    def test_separate_shadow_and_pose(self):
        report = distance.analyze(*sweep())
        self.assertEqual(report["first_beyond_last_split"]["frame"],40)
        self.assertEqual(report["first_reused_pose"]["frame"],101)

    def test_mismatch_in_reference(self):
        for key in ["tick","state","distance_m","eye","joints","heap_bytes"]:
            a,b = sweep()
            b[1][key] = 0
            with self.subTest(change=key), self.assertRaises(ValueError):
                distance.analyze(a,b)

    def test_missing_vram_sample(self):
        a,b = sweep()
        del a[50]["board_used_mib"]
        with self.assertRaisesRegex(ValueError,"VRAM"):
            distance.analyze(a,b)
