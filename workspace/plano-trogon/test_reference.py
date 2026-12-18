import json
from pathlib import Path
import shutil
import tempfile
import unittest

import reference as ref


def valid_sample():
    return dict(ref.CONFIG, driver="test-1", gpu="test", governor="performance", power="mains",
                hash="630d8ddfc4e0bb8c", run={"images": 600, "draws_p99": 100, "period_p99_ns": 30000000,
                "draw_cpu_p99_ns": 4000000, "tagged_vram_bytes": 1000000, "hitches_over_33ms": 0,
                "scene_samples": ref.SAMPLES, "internal_width": 1920, "internal_height": 1080})


class ReferenceTest(unittest.TestCase):
    def test_comparison_rejects_incomplete_or_changed_records(self):
        # Exercise the same offline path as "verify" with short synthetic logs.
        graph = dict(modules=["example"], edges=["edge"], toolchain="go",
                     graph_sha256=ref.audit.digest([["example"], ["edge"]]))
        variant = dict(target="linux", route_passed=True, graph=graph,
                       route_sha256="a"*64, workspace_sha256="b"*64,
                       sums_sha256="c"*64, binary_sha256="d"*64)
        build = dict(sdk=ref.SDK, waterworks=ref.WATERWORKS, archive_sha256=ref.ARCHIVE,
                     render_base=ref.RENDER, endpoint_sha256=ref.sha(ref.ENDPOINT),
                     config=ref.CONFIG, scene_samples=ref.SAMPLES, build=ref.BUILD, cgo=0,
                     inventory="e"*64, variants={
                         v: dict(variant, sources=dict(trogon="sdk", waterworks="game", render=v))
                         for v in ref.VARIANTS})
        build["sha256"] = ref.audit.digest(build)
        host = dict(upower="b false", tuned="Current active profile: performance",
                    gpu_limit="test, test-1, 290.00", monitors="Monitors: 1\n 0: +screen 1920x1080 screen",
                    mode="1920x1080 0.00*", connected=[], cpu="cpu", ram="MemTotal: 32000000 kB")
        sample = dict(valid_sample(), session_ticks=1727, shutdown_ticks=1727, shutdown_hash=ref.ROUTE_HASH)
        test = "TestBenchTraversal/" + ref.ROUTE
        route = json.dumps(dict(Action="output", Test=test, Output=f"replay 1727 ticks, hash {ref.ROUTE_HASH}"))
        route += "\n" + json.dumps(dict(Action="pass", Test=test))
        with tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp)
            for name in ("a", "b"):
                ref.save(dest / (name + ".json"), build)
            for i, (name, label) in enumerate(ref.ORDER):
                key = name + "-" + label
                here = dest / key
                here.mkdir()
                (dest / (key + ".jsonl")).write_text(route)
                (here / "stdout.log").write_text(json.dumps(sample))
                (here / "stderr.log").write_text("")
                ref.save(here / "observation.json", dict(
                    variant=label, build_sha256=build["sha256"], args=ref.ARGS, vsync_requested=True,
                    cache=ref.CACHE, audio="no physical output", start_ns=i*2+1, end_ns=i*2+2,
                    logs={log: ref.sha(here / log) for log in ("stdout.log", "stderr.log")},
                    display="xvfb", before=host, after=host, observation=sample, exit=0,
                    builders=[], errors=[], valid=True))
            expected = ref.compare(dest)
            self.assertTrue(expected["reproduced"])
            for path, change in [
                (dest / "a.json", lambda _: "{}"),
                (dest / "b-candidate.jsonl", lambda s: s.replace("1727", "1728")),
                (here / "observation.json", lambda s: s.replace('"mode"', '"missing"')),
                (here / "observation.json", lambda s: s.replace('"start_ns": 7', '"start_ns": 5')),
                (here / "stderr.log", lambda s: s + "extra"),
                (here / "stdout.log", lambda s: s.replace(ref.ROUTE_HASH, "invalid")),
            ]:
                with self.subTest(path=path):
                    original = path.read_text()
                    changed = change(original)
                    path.write_text(changed)
                    with self.assertRaises(ValueError):
                        ref.compare(dest)
                    self.assertEqual(path.read_text(), changed)
                    path.write_text(original)
            self.assertEqual(ref.compare(dest), expected)

            # Each session finished only one complete pair. Preserve the
            # original chronology and refuse a second clean pair for either.
            sessions = [dest / "one", dest / "two"]
            for key, folder in zip(("a", "b"), sessions):
                folder.mkdir()
                for file in dest.iterdir():
                    if file.is_file():
                        shutil.copyfile(file, folder / file.name)
                    elif file.name.startswith(key + "-"):
                        shutil.copytree(file, folder / file.name)
            ref.collect(sessions[::-1], dest / "combined")
            self.assertEqual(ref.compare(dest / "combined"), expected)
            with self.assertRaises(FileExistsError):
                ref.collect(sessions + sessions, dest / "duplicate")
            (sessions[1] / "a-baseline.jsonl").write_text(route + "\n")
            with self.assertRaisesRegex(ValueError, "mixed installations"):
                ref.collect(sessions, dest / "mixed")

    def test_replay(self):
        test = "TestBenchTraversal/" + ref.ROUTE
        replay = json.dumps(dict(Action="output", Test=test,
                                 Output=f"replay 1727 ticks, hash {ref.ROUTE_HASH}"))
        passed = json.dumps(dict(Action="pass", Test=test))
        ok = replay + "\n" + passed
        ref.verify_replay(ok)
        for invalid in (passed, replay, ok.replace("1727", "1728"), ok.replace(ref.ROUTE_HASH, "0"),
                        ok.replace("pass", "skip"), ok + "\n" + passed):
            with self.assertRaises(ValueError):
                ref.verify_replay(invalid)

    def test_required(self):
        sample = valid_sample()
        self.assertFalse(ref.validate_sample(sample))
        for key in sample:
            with self.subTest(key=key):
                self.assertTrue(ref.validate_sample({k: v for k, v in sample.items() if k != key}))
        for key in sample["run"]:
            with self.subTest(metric=key):
                metrics = sample["run"].copy()
                del metrics[key]
                self.assertTrue(ref.validate_sample(dict(sample, run=metrics)))

    def test_settings(self):
        for field, wrong in (("power", "unknown"), ("test", "refgame.slice"), ("width", 800),
                             ("preset", "Low"), ("driver", ""), ("warmup_seconds", 0), ("hash", "bad")):
            sample = valid_sample()
            sample[field] = wrong
            self.assertTrue(ref.validate_sample(sample))
        sample = valid_sample()
        sample["run"]["scene_samples"] = 1
        self.assertTrue(ref.validate_sample(sample))

    def test_external_power_provenance(self):
        host = dict(upower="b false", tuned="Current active profile: throughput-performance",
                    gpu_limit="test, test-1, 290.00", monitors="Monitors: 1\n 0: +screen 1920x1080 screen",
                    mode="1920x1080 0.00*", connected=[], cpu="cpu", ram="MemTotal: 32000000 kB")
        sample = dict(valid_sample(), power="unknown", session_ticks=1727,
                      shutdown_ticks=1728, shutdown_hash="7f0ba2052ea29e6a")
        record = dict(display="xvfb", before=host, after=host, observation=sample, exit=0, builders=[])
        self.assertEqual(ref.observation_errors(record), [])
        self.assertEqual(sample["power"], "unknown")
        self.assertTrue(ref.validate_sample(sample))
        for key in host:
            with self.subTest(missing=key):
                incomplete = {k: v for k, v in host.items() if k != key}
                self.assertTrue(ref.observation_errors(dict(record, before=incomplete, after=incomplete)))
        for key in ("power", "shutdown_hash", "shutdown_ticks", "session_ticks", "hash"):
            with self.subTest(missing=key):
                bad = {k: v for k, v in sample.items() if k != key}
                self.assertTrue(ref.observation_errors(dict(record, observation=bad)))
        for changes in (dict(display="physical"), dict(exit=1), dict(builders=["compile"]),
                        dict(after=dict(host, upower="b true")),
                        dict(observation=dict(sample, shutdown_ticks=1727)),
                        dict(observation=dict(sample, session_ticks=1728)),
                        dict(observation=dict(sample, hash=sample["shutdown_hash"]))):
            with self.subTest(changes=changes):
                self.assertTrue(ref.observation_errors(dict(record, **changes)))
