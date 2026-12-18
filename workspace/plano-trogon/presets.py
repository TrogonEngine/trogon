"""Compare two actors from one SDK preset before and after a world restore."""
import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import re
import subprocess
import tempfile
import uuid

import integrate

STAGE = integrate.ROOT / "integrated"
PROBE = Path(__file__).resolve().parent / "probes/presets/preset_test.go"
PKG = "trogon/cmd/internal/crowd/person"


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def selection():
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    return integrate.verify(STAGE, info)


def check_pose(actor, index, tick):
    if (len(actor["Parts"]) != 4 or len(actor["Joints"]) != 21 or
            not all(re.fullmatch("[a-f0-9]{64}", actor[k]) for k in ("Skin", "Global"))):
        raise ValueError(f"incomplete parts or pose at {tick}")
    weights = actor["Face"]["Weights"]
    control, target = (("smile", 8), ("blink", 7))[index]
    expected = (tick-1)/120
    draw, = actor["Draw"]
    if (len(weights) != 10 or len(set(w["Morph"] for w in weights)) != 10 or
            control not in {w["Morph"] for w in weights} or
            not all(math.isclose(w["Value"], expected if w["Morph"] == control else 0,
                                 abs_tol=1e-7) for w in weights) or
            draw["Target"] != target or not math.isclose(draw["Weight"], expected, abs_tol=1e-6)):
        raise ValueError(f"wrong expression for actor {index} at {tick}")
    x, y, z = actor["Body"]["Position"]
    sign = 1 if index == 0 else -1
    if x != -sign*.29 or y != 0 or not math.isclose(z, sign*(tick-40)*.0006, abs_tol=1e-6):
        raise ValueError(f"unexpected body position at {tick}")


def compare(first, restored):
    if len(first) != 80 or len(restored) != 80:
        raise ValueError("expected 80 frames per run")
    ids = None
    moved = 0
    for tick, (a, b) in enumerate(zip(first, restored), 41):
        for row in (a, b):
            if (row["Tick"] != tick or not re.fullmatch("[0-9a-f]{16}", row["State"]) or
                    len(row["Actors"]) != 2 or {p["Palette"] for p in row["Actors"]} != {1, 2}):
                raise ValueError(f"missing frame or aliased palette at {tick}")
            keys = [uuid.UUID(k) for p in row["Actors"] for k in p["Parts"] + p["Joints"]]
            if len(set(keys)) != 50 or (ids is not None and keys != ids):
                raise ValueError(f"piece identity changed at {tick}")
            ids = keys
            left, right = row["Actors"]
            if left["Skin"] == right["Skin"] or left["Global"] == right["Global"]:
                raise ValueError(f"poses are shared at {tick}")
            for i, actor in enumerate(row["Actors"]):
                check_pose(actor, i, tick)
        # Palette numbers index this packet only. The probe has checked
        # the referenced matrices against the bind and world transforms.
        moved += a["Actors"][0]["Palette"] != b["Actors"][0]["Palette"]
        for k in ("Tick", "State"):
            if a[k] != b[k]:
                raise ValueError(f"divergent {k} at {tick}")
        for x, y in zip(a["Actors"], b["Actors"]):
            if x != dict(y, Palette=x["Palette"]):
                raise ValueError(f"divergent pose at {tick}")
    return dict(ticks=len(first), pieces=len(ids), palette_reorders=moved, hash=first[-1]["State"])


def report(out):
    log = (out / "probe.log").read_text()
    adapter, = re.findall(r'render: adapter backend=vulkan .*adapter="(.+?)" driver=(\S+) window=false', log)
    if ('preset "missing-head": missing part for slot "head"' not in log or
            log.count("--- PASS: TestPresetCheckpoint ") != 1 or "--- FAIL" in log or
            not (out/"first.png").stat().st_size or sha(out/"first.png") != sha(out/"restored.png")):
        raise ValueError("missing preflight rejection, failed test or changed pixels")
    files = ["probe.log", "first.png", "restored.png", "first.jsonl", "restored.jsonl"]
    pair = [[json.loads(s) for s in (out/file).read_text().splitlines()] for file in files[-2:]]
    return dict(compare(*pair), selection=selection(), probe=sha(PROBE),
                gpu=adapter[0], driver=adapter[1], artifacts={f: sha(out/f) for f in files})


def run(out):
    before = selection(), sha(PROBE)
    out.mkdir(parents=True, exist_ok=False)
    target = STAGE / PKG / "preset_probe_test.go"
    if target.exists():
        raise ValueError("probe would override a checked-in file")
    env = dict(os.environ, GOWORK=str(STAGE / "go.work"), CGO_ENABLED="0", GOFLAGS="-buildvcs=false",
               GOENV="off", GOPROXY="off", GOD3_GFX_BACKEND="vulkan", TROGON_PRESET_OUT=str(out))
    with tempfile.TemporaryDirectory() as tmp, (out/"probe.log").open("xb") as stream:
        overlay = Path(tmp)/"overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(target): str(PROBE)}}))
        subprocess.run(["go", "test", "-count=1", "-v", "-overlay", overlay, "-run",
                        "^TestPresetCheckpoint$", "./"+PKG], cwd=STAGE, env=env, check=True,
                       stdout=stream, stderr=subprocess.STDOUT, timeout=180)
    if before != (selection(), sha(PROBE)):
        raise ValueError("input drift during capture")
    (out/"result.json").write_text(json.dumps(report(out), indent=2, sort_keys=True)+"\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--verify", action="store_true")
    args = parser.parse_args()
    path = args.out.resolve()
    if not args.verify:
        run(path)
    result = report(path)
    if result != json.loads((path/"result.json").read_text()):
        raise ValueError("changed pose evidence")
    print(result["ticks"], "matched ticks", result["pieces"], "stable pieces", result["gpu"])
