"""Repeat the 1080p crowd frame benchmark with post-shot memory samples."""
import argparse
import csv
import hashlib
import json
import os
from pathlib import Path
import re
import statistics
import subprocess
import tempfile

import integrate

STAGE = integrate.ROOT / "integrated"
PROBE = Path(__file__).resolve().parent / "probes/crowd/memory_test.go"
PKG = "trogon/cmd/internal/crowd"
CASES = ("crowd", "crowd in full", "close-up", "close-up in full")


def inputs():
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    return dict(selection=integrate.verify(STAGE, info), probe=hashlib.sha256(PROBE.read_bytes()).hexdigest())


def collect(out):
    initial = inputs()
    out.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOWORK=str(STAGE / "go.work"), GOENV="off", CGO_ENABLED="0",
               GOD3_GFX_BACKEND="vulkan", GOPROXY="off", GOFLAGS="-buildvcs=false")
    with tempfile.TemporaryDirectory() as temp, (out / "bench.log").open("xb") as log:
        src = STAGE / PKG / "bench_test.go"
        target = src.with_name("profile_crowd_test.go")
        bench = Path(temp) / src.name
        statement = "to := r.Stats()"
        if src.read_text().count(statement) != 1 or target.exists():
            raise ValueError("benchmark source changed")
        bench.write_text(src.read_text().replace(statement, statement + "\n\t\t\trecordCrowd(b,c.name,g,from,to,times)"))
        overlay = Path(temp) / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(src): str(bench), str(target): str(PROBE)}}))
        subprocess.run(["go", "test", "-v", "-overlay", overlay, "-run", "^$", "-bench",
                        "^BenchmarkCrowdFrame$", "-benchtime=250x", "-count=3", "./"+PKG],
                       env=env, cwd=STAGE, stdout=log, stderr=subprocess.STDOUT, timeout=480, check=True)
    if initial != inputs():
        raise ValueError("benchmark inputs changed")


def parse(log):
    adapters = re.findall(r'render: adapter backend=vulkan .*adapter="(.+?)" driver=(\S+) window=false', log)
    records = [json.loads(s) for s in re.findall(r"CROWD_SAMPLE (.+)", log)]
    if ("FAIL" in log or "SKIP" in log or "\nPASS\n" not in log or len(records) != 12
            or len(adapters) != len(records) or len(set(adapters)) != 1):
        raise ValueError("incomplete crowd benchmark or inconsistent adapter")
    samples = {case: [] for case in CASES}
    ends = {}
    for record in records:
        case = record["name"]
        shot = case.removesuffix(" in full")
        end = record["end_tick"], record["end_state"]
        if (case not in samples or not re.fullmatch("[0-9a-f]{16}", end[1])
                or ends.setdefault(shot, end) != end or record["skipped_draws"]
                or record["palettes_last_frame"] != 100):
            raise ValueError("changed simulation or missing draws")
        boards = list(csv.reader(record["device"].splitlines(), skipinitialspace=True))
        if len(boards) != 1 or tuple(boards[0][:2]) != adapters[0]:
            raise ValueError("expected a single matching NVIDIA adapter")
        used, capacity = map(int, boards[0][2:])
        times = record["frame_ns"]
        if (not 0 < used <= capacity or not 0 < record["vulkan_heap_bytes"] <= capacity * 2**20
                or record["go_heap_bytes"] <= 0 or len(times) != 250
                or any(type(t) is not int or t <= 0 for t in times)):
            raise ValueError("invalid counter or frame time")
        samples[case].append(dict(mean_ms=statistics.mean(times)/1e6,
            p99_ms=sorted(times)[len(times)*99//100]/1e6, go_heap_mib=record["go_heap_bytes"]/2**20,
            vulkan_heap_mib=record["vulkan_heap_bytes"]/2**20, board_used_mib=used, board_total_mib=capacity,
            draws_per_frame=record["draws"]/250, instances_per_frame=record["instances"]/250))
    if any(len(rows) != 3 for rows in samples.values()):
        raise ValueError("missing repeat")
    return dict(adapter=adapters[0][0], driver=adapters[0][1], runs=samples,
                ends={key: list(pair) for key, pair in ends.items()},
                medians={key: {k: statistics.median(r[k] for r in rows) for k in rows[0]}
                         for key, rows in samples.items()})


def report(out):
    data = (out / "bench.log").read_bytes()
    return dict(**inputs(), log=hashlib.sha256(data).hexdigest(), **parse(data.decode()))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--verify", action="store_true")
    args = parser.parse_args()
    path = args.out / "result.json"
    if not args.verify:
        collect(args.out)
        path.write_text(json.dumps(report(args.out), indent=2, sort_keys=True)+"\n")
    actual = report(args.out)
    if actual != json.loads(path.read_text()):
        raise ValueError("changed benchmark evidence")
    print(actual["adapter"], actual["driver"])
    for key, row in actual["medians"].items():
        print(key, {k: round(v, 2) for k, v in row.items()})
