"""Walk the SDK character across seeds 0..99 on the verified integrated build."""
import argparse
from collections import defaultdict
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

import integrate

PACKAGE = "github.com/trogonengine/trogon/cmd/internal/tour"
PROBE = Path(__file__).resolve().parent / "probes/roads/route_test.go"
SWEEP = "TestRoadSweep"
CONTROL = "TestRoadSlopeControl"
BODY = "character radius 0.30 m, step 0.35 m"
BLOCKED = "blocked at cell -37,16 from -38,16 by rule slope (47 cm step, limit 10 cm)"


def summarize(events):
    terminal = defaultdict(list)
    output = defaultdict(list)
    for event in events:
        if event.get("Package") != PACKAGE:
            raise ValueError("unexpected test package")
        name = event.get("Test", "")
        if event["Action"] in ("pass", "fail", "skip"):
            terminal[name].append(event["Action"])
        if event["Action"] == "output":
            output[name].append(event["Output"].strip())
    errors = []
    for name in ("", SWEEP, CONTROL):
        if terminal[name] != ["pass"]:
            errors.append(f"{name or PACKAGE}: {terminal[name]}")
    control = [s for s in output[CONTROL] if "seed 3:" in s and s.endswith(BLOCKED)]
    if len(control) != 1:
        errors.append("missing or duplicate slope control")
    rows = []
    for seed in range(100):
        name = f"{SWEEP}/seed_{seed:02d}"
        lines = output[name]
        ends = [m for line in lines if (m := re.search(
            r"visits=5 ticks=([1-9][0-9]*) hash=([a-f0-9]{16})$", line))]
        if (terminal[name] != ["pass"] or len(ends) != 1 or
                sum(line.endswith(BODY) for line in lines) != 1):
            errors.append(f"{name}: {terminal[name]} {lines[-4:]}")
            continue
        rows.append(dict(seed=seed, visits=5, ticks=int(ends[0][1]), hash=ends[0][2]))
    return dict(passed=not errors, character=BODY, control=control, seeds=rows, errors=errors)


def run(out):
    stage = integrate.ROOT / "integrated"
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    selection = integrate.verify(stage, info)
    probe = PROBE.read_bytes()
    out.mkdir(parents=True, exist_ok=False)
    log = out / "sweep.log"
    target = stage / "trogon/cmd/internal/tour/road_sweep_test.go"
    if target.exists():
        raise ValueError("overlay would replace a checked-in test")
    env = dict(os.environ, GOENV="off", CGO_ENABLED="0", GOPROXY="off",
               GOFLAGS="-buildvcs=false", GOWORK=str(stage / "go.work"), GOMAXPROCS="8")
    with tempfile.TemporaryDirectory() as tmp:
        overlay = Path(tmp) / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(target): str(PROBE)}}))
        with log.open("xb") as stream:
            result = subprocess.run(["go", "test", "-overlay", overlay, "-count=1",
                                     "-parallel=6", "-timeout=15m", "-run",
                                     "^TestRoad(SlopeControl|Sweep)$", "-json", "./cmd/internal/tour"],
                                    cwd=stage / "trogon", env=env, stdout=stream, timeout=960)
    if integrate.verify(stage, info) != selection or PROBE.read_bytes() != probe:
        raise ValueError("inputs changed during road sweep")
    with log.open() as stream:
        report = summarize(map(json.loads, stream))
    report.update(selection=selection, probe=hashlib.sha256(probe).hexdigest(),
                  log=hashlib.sha256(log.read_bytes()).hexdigest())
    if result.returncode:
        report["passed"] = False
        report["errors"].append(f"go test exited {result.returncode}")
    (out / "roads.json").write_text(json.dumps(report, indent=2) + "\n")
    print(len(report["seeds"]), "completed seeds", *report["errors"], sep="\n")
    return report["passed"]


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path, help="new directory for the log and report")
    raise SystemExit(0 if run(parser.parse_args().out) else 1)
