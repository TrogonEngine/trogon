"""Replay the two-way passage and 100-person road simulations twice."""
import argparse
from collections import Counter
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess

import integrate

STAGE = integrate.ROOT / "integrated"
TESTS = ("SingleFile", "PassagePriority", "PassageValidation", "PassageAllocs",
         "VerticalPassages", "RetryDestination", "LandmarkTraffic")
RUNS = ("first.log", "repeat.log")


def selection():
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    return integrate.verify(STAGE, info)


def ids(value):
    values = list(map(int, value.split()))
    if sorted(values) != list(range(100)):
        raise ValueError("missing or repeated pedestrian")
    return values


def unique(log, pattern):
    rows = re.findall(pattern + "$", log, re.MULTILINE)
    if len(rows) != 1:
        raise ValueError(f"expected one result for {pattern}")
    return rows[0]


def parse(log):
    passed = Counter(re.findall(r"^--- PASS: Test(\w+) ", log, re.MULTILINE))
    if passed != Counter(TESTS) or "FAIL" in log or "SKIP" in log:
        raise ValueError("missing or failed test")
    passage, roads = {}, {}
    for seed in ("1", "7", "42"):
        prefix = f" seed={seed} "
        ticks, gap, wait = unique(log, prefix + r"arrivals=100 ticks=(\d+) min=([\d.]+) "
                                 r"collisions=0 wall=0 opposing=0 returns=0 max_wait_s=([\d.]+)")
        crossing, order = unique(log, prefix + r"through=\[([\d ]+)\] order=\[([\d ]+)\]")
        if not (0 < int(ticks) <= 36000 and float(gap) >= .6 and 0 < float(wait) <= int(ticks)/60):
            raise ValueError("unsafe or incomplete passage")
        passage[seed] = dict(ticks=int(ticks), min_m=float(gap), max_wait_s=float(wait),
                             through=ids(crossing), order=ids(order), collisions=0, wall=0,
                             opposing=0, returns=0)
    for seed in ("1", "7", "42", "9"):
        for workers in (1, 4):
            prefix = f" seed={seed} workers={workers} "
            trips, ticks, retries, gap, wait, miss, digest = unique(log, prefix +
                r"arrived=100 trips=(\d+) ticks=(\d+) retries=(\d+) min=([\d.]+) "
                r"max_wait_s=([\d.]+) max_goal_m=([\d.]+) hash=([0-9a-f]{16})")
            order, times = unique(log, prefix + r"first=\[([\d ]+)\] ticks=\[([\d ]+)\]")
            times = list(map(int, times.split()))
            if not (len(times) == 100 and times == sorted(times) and 0 < times[0]
                    and times[-1] == int(ticks) <= 36000 and int(trips) >= 100
                    and float(gap) >= .6 and 0 <= float(wait) <= int(ticks)/60 and float(miss) <= .05):
                raise ValueError("unsafe or incomplete road trip")
            result = dict(trips=int(trips), ticks=int(ticks), retries=int(retries), min_m=float(gap),
                          max_wait_s=float(wait), max_goal_m=float(miss), hash=digest,
                          first=ids(order), first_ticks=times)
            if roads.setdefault(seed, result) != result:
                raise ValueError("different arrivals across worker counts")
    return dict(passage=passage, roads=roads)


def report(out, revision):
    runs = [(out / name).read_bytes() for name in RUNS]
    first, repeat = [parse(data.decode()) for data in runs]
    if first != repeat:
        raise ValueError("simulation changed on replay")
    return dict(selection=revision, workers=[1, 4], **first,
                logs={name: hashlib.sha256(data).hexdigest() for name, data in zip(RUNS, runs)})


def run(out):
    before = selection()
    out.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOENV="off", CGO_ENABLED="0", GOPROXY="off", GOMAXPROCS="5",
               GOFLAGS="-buildvcs=false", GOWORK=str(STAGE / "go.work"))
    for name in RUNS:
        with (out / name).open("xb") as log:
            subprocess.run(["go", "test", "-count=1", "-v", "-run", "^Test("+"|".join(TESTS)+")$",
                            "./navigation", "./trogon/cmd/internal/crowd"], cwd=STAGE, env=env,
                           stdout=log, stderr=subprocess.STDOUT, check=True, timeout=300)
    result = report(out, before)
    if before != selection():
        raise ValueError("simulation inputs changed")
    (out / "result.json").write_text(json.dumps(result, sort_keys=True, indent=2)+"\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--verify", action="store_true")
    args = parser.parse_args()
    if not args.verify:
        run(args.out)
    actual = report(args.out, selection())
    if actual != json.loads((args.out / "result.json").read_text()):
        raise ValueError("changed traffic evidence")
    for key in ("passage", "roads"):
        for seed, row in actual[key].items():
            print(key, seed, "100 arrivals in", row["ticks"], "ticks, max wait", row["max_wait_s"], "s")
