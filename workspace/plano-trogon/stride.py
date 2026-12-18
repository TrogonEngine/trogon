"""Measure the SDK walk through stance and swing on three known height profiles."""
import argparse
import collections
import hashlib
import json
import math
import os
from pathlib import Path
import re
import subprocess
import tempfile

import integrate

STAGE = integrate.ROOT / "integrated"
PROBES = Path(__file__).resolve().parent / "probes/stride"
PKG = "trogon/cmd/internal/crowd"


def selection():
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    return integrate.verify(STAGE, info)


def overlay(tmp):
    root = STAGE / PKG
    paths = {}
    def instrument(name, edits):
        path = root / name
        text = path.read_text()
        for anchor, replacement in edits:
            if text.count(anchor) != 1:
                raise ValueError(f"unknown {name} for {anchor}")
            text = text.replace(anchor, replacement)
        copy = tmp / name.replace("/", "_")
        copy.write_text(text)
        paths[str(path)] = str(copy)

    # Only substitute the source of Height in the analytic profile test.
    # The two 100-person runs use the generated Map as usual.
    height = "ground interface { Height(float32,float32)(float32,bool) }, i int"
    instrument("crowd.go", [
        ("type Plugin struct {", "type Plugin struct {\nProbeSkipLegs bool"),
        ("ground *terrain.Map, i int", height)])
    instrument("pose.go", [
        ("p.poser.Pose(p.pose,", "m.ProbeSkipLegs = p.ProbeSkipLegs\np.poser.Pose(p.pose,")])
    instrument("person/pose.go", [
        ("type Moment struct {", "type Moment struct {\nProbeSkipLegs bool"),
        ("b.legs(p, m, walk)", "if !m.ProbeSkipLegs { b.legs(p, m, walk) }")])
    for name in ("placement_test.go", "centre_test.go"):
        target = root / ("probe_" + name)
        if target.exists():
            raise ValueError(f"overlay would replace {target}")
        paths[str(target)] = str(PROBES / name)
    config = tmp / "overlay.json"
    config.write_text(json.dumps({"Replace": paths}))
    return config


def run(out):
    before = selection()
    out.mkdir(exist_ok=False, parents=True)
    env = dict(os.environ, GOENV="off", CGO_ENABLED="0", GOPROXY="off", GOMAXPROCS="6",
               GOFLAGS="-buildvcs=false", GOWORK=str(STAGE / "go.work"), TROGON_STRIDE_OUT=str(out))
    with tempfile.TemporaryDirectory() as tmp, (out / "probe.log").open("xb") as stream:
        cfg = overlay(Path(tmp))
        subprocess.run(["go", "test", "-overlay", cfg, "-count=1", "-v", "-run",
                        "^Test(StridePhases|CentresUnaffected|Feet)$", "./"+PKG],
                       cwd=STAGE, env=env, stdout=stream, stderr=subprocess.STDOUT, check=True, timeout=240)
    if selection() != before:
        raise ValueError("selection changed during probe")


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def phases(rows):
    groups = collections.defaultdict(list)
    sections = ("ramp", "step", "edge")
    if len(rows) != 3*360*2:
        raise ValueError("expected both feet for 360 ticks on three profiles")
    for n, row in enumerate(rows):
        tick = 61 + n//2 % 360
        part = row["Part"]
        phase = "landing" if part < .16*.60 else "support" if part < .52*.60 else "roll" if part < .60 else "swing"
        if (row["Terrain"] != sections[n//720] or row["Tick"] != tick or row["Foot"] != n%2 or
                not 0 <= part < 1 or row["Phase"] != phase):
            raise ValueError(f"invalid phase or sample sequence at {n}")
        z = -4.6 + 1.3*tick/60
        ground = {"ramp": .15*z, "step": .12 if z >= 0 else 0, "edge": min(z,0)*.16}[row["Terrain"]]
        if not math.isclose(row["BodyZ"], z, abs_tol=1e-5) or not math.isclose(row["Ground"], ground, abs_tol=1e-5):
            raise ValueError(f"incorrect terrain at sample {n}")
        if (not .97-.6 <= row["Pelvis"] <= .97+.6 or not math.isfinite(row["FlatPelvis"]) or
                not math.isfinite(row["Slide"]) or row["Slide"] < 0 or not math.isfinite(row["Gap"])):
            raise ValueError(f"invalid pose at sample {n}")
        groups[row["Terrain"], row["Phase"]].append(row)
    result = {}
    for section in sections:
        result[section] = {}
        for phase in ("landing", "support", "roll", "swing"):
            samples = groups[section, phase]
            if {s["Foot"] for s in samples} != {0, 1}:
                raise ValueError("missing phase or foot")
            def measure(metric):
                values = sorted(metric(s)*1000 for s in samples)
                return dict(min=values[0], median=values[len(values)//2], p99=values[int(len(values)*.99)], max=values[-1])
            gap = measure(lambda s: s["Gap"])
            travel = measure(lambda s: s["Slide"])
            # The swing foot is deliberately off the ground. Gate only
            # the contact portions. TestFeet also checks the full game.
            if phase != "swing" and (max(abs(gap["min"]), gap["max"]) > 1 or travel["max"] > 1):
                raise ValueError(f"{section} {phase} exceeds 1 mm: gap {gap} travel {travel}")
            result[section][phase] = dict(samples=len(samples), gap_mm=gap, travel_mm=travel,
                pelvis_mm=measure(lambda s:s["Pelvis"]), correction_mm=measure(lambda s:abs(s["Pelvis"]-s["FlatPelvis"])))
        if max(stats["correction_mm"]["max"] for stats in result[section].values()) < 1:
            raise ValueError("pelvis never responded to the terrain")
    return result


def centres(lines):
    if len(lines) != 600:
        raise ValueError("missing body hash")
    hashes = set()
    for tick, line in enumerate(lines, 1):
        n, a, b, world = line.split()
        if (int(n) != tick or a != b or
                any(not re.fullmatch("[0-9a-f]{16}", v) for v in (a, world))):
            raise ValueError(f"centre hash mismatch on tick {tick}")
        hashes.add(a)
    if len(hashes) < 500:
        raise ValueError("missing motion in the crowd")
    return len(lines)


def report(out):
    log = (out / "probe.log").read_text()
    for test in ("TestStridePhases", "TestCentresUnaffected", "TestFeet"):
        if log.count("--- PASS: "+test+" ") != 1:
            raise ValueError(f"missing test {test}")
    changed, = re.findall(r"left foot changed on (\d+) ticks", log)
    if int(changed) < 500 or "--- FAIL:" in log:
        raise ValueError("invalid leg correction control")
    files = ["probe.log", "steps.jsonl", "centres.txt"]
    return dict(selection=selection(), centre_ticks=centres((out/files[2]).read_text().splitlines()),
                visual_changes=int(changed), people=100, contact_limit_mm=1,
                measurements=phases([json.loads(s) for s in (out/files[1]).read_text().splitlines()]),
                probes={p.name:sha(p) for p in sorted(PROBES.glob("*.go"))},
                artifacts={f:sha(out/f) for f in files})


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--verify", action="store_true")
    args = parser.parse_args()
    path = args.out.resolve()
    if not args.verify:
        run(path)
    result = report(path)
    if args.verify:
        if result != json.loads((path/"result.json").read_text()):
            raise ValueError("changed stride evidence")
    else:
        (path/"result.json").write_text(json.dumps(result, indent=2, sort_keys=True)+"\n")
    print(result["centre_ticks"], "ticks matched for", result["people"], "walkers")
