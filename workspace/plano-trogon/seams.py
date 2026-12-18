"""Validate the integrated terrain on a Vulkan GPU and keep a slow-motion capture."""
import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import re
import subprocess
import tempfile

import integrate

ROOT = integrate.ROOT
STAGE = ROOT / "integrated"
PROBE = Path(__file__).resolve().parent / "probes/seams/seams_test.go"
N = 257


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def summarize(rows):
    if len(rows) != N:
        raise ValueError("incomplete camera traversal")
    measurements = ["SubmitNS", "ReadbackNS", "Draws", "Instances", "Patches", "Shared", "Corners",
                    "HeapBytes", "TaggedBytes"]
    for i, row in enumerate(rows):
        x = 32 - abs(i - 128) / 2
        if (row["Frame"], row["X"], row["Z"], row["View"]) != (i, x, x, 64 + 32 * ((i // 32) % 2)):
            raise ValueError(f"wrong route at frame {i}")
        if (row["Holes"] != 0 or not 0 <= row["Uploads"] <= 5 or
                not 0 <= row["Mixed"] <= row["Shared"] or
                any(type(row[k]) is not int or row[k] <= 0 for k in measurements)):
            raise ValueError(f"invalid metrics at frame {i}")
    for leg in (rows[:128], rows[128:]):
        if not any(r["Mixed"] for r in leg) or not any(r["Uploads"] for r in leg):
            raise ValueError("missing detail transitions")
    stats = {}
    for key in measurements:
        values = sorted(r[key] for r in rows)
        stats[key] = dict(min=values[0], median=values[N//2], p99=values[math.ceil(.99*N)-1], max=values[-1])
    return dict(frames=N, edges=sum(r["Shared"] for r in rows), corners=sum(r["Corners"] for r in rows),
                holes=0, uploads=sum(r["Uploads"] for r in rows), statistics=stats)


def report(out, selection):
    log = (out / "probe.log").read_text()
    adapter = re.findall(r"adapter (.+) backend vulkan driver (.+)", log)
    control = re.findall(r"missing-patch control exposed ([0-9]+) pixels", log)
    samples = re.findall(r"target 960x540 samples ([1-9][0-9]*)", log)
    if (len(adapter) != 1 or len(control) != 1 or int(control[0]) < 1000 or len(samples) != 1 or
            log.count("--- PASS: TestDiagonalSeams ") != 1 or "--- FAIL:" in log):
        raise ValueError("missing Vulkan, pass or negative control evidence")
    result = summarize([json.loads(s) for s in (out / "frames.jsonl").read_text().splitlines()])
    frames = sorted((out / "frames").glob("*.png"))
    if [p.name for p in frames] != [f"{i:03}.png" for i in range(N)]:
        raise ValueError("incomplete image sequence")
    files = [out / name for name in ("probe.log", "control.png", "frames.jsonl", "diagonal.mp4")]
    return dict(result, selection=selection, probe=sha(PROBE), gpu=adapter[0][0], driver=adapter[0][1],
                control_pixels=int(control[0]), msaa=int(samples[0]), fps=15,
                artifacts={str(p.relative_to(out)): sha(p) for p in files + frames})


def run(out, selection):
    out.mkdir(exist_ok=False, parents=True)
    target = STAGE / "worlds/terrain/diagonal_probe_test.go"
    if target.exists():
        raise ValueError("overlay would replace an existing test")
    env = dict(os.environ, CGO_ENABLED="0", GOWORK=str(STAGE / "go.work"), GOD3_GFX_BACKEND="vulkan",
               GOFLAGS="-buildvcs=false", GOENV="off", GOPROXY="off", TROGON_SEAM_OUTPUT=str(out))
    before = sha(PROBE)
    with tempfile.TemporaryDirectory() as tmp:
        overlay = Path(tmp) / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(target): str(PROBE)}}))
        with (out / "probe.log").open("x") as log:
            subprocess.run(["go", "test", "-count=1", "-v", "-overlay", overlay, "-run",
                            "^TestDiagonalSeams$", "./worlds/terrain"], cwd=STAGE, env=env,
                           stdout=log, stderr=subprocess.STDOUT, check=True)
    subprocess.run(["ffmpeg", "-loglevel", "error", "-nostdin", "-framerate", "15", "-i",
                    str(out / "frames/%03d.png"), "-c:v", "libx264", "-crf", "15", "-pix_fmt",
                    "yuv420p", "-movflags", "+faststart", str(out / "diagonal.mp4")], check=True)
    if before != sha(PROBE) or selection != verify():
        raise ValueError("input drift during traversal")
    data = report(out, selection)
    (out / "result.json").write_text(json.dumps(data, indent=2, sort_keys=True)+"\n")


def verify():
    info = json.loads((ROOT / "output/integration/E02/air.json").read_text())
    return integrate.verify(STAGE, info)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--verify", action="store_true")
    args = parser.parse_args()
    path = args.out.resolve()
    identity = verify()
    if not args.verify:
        run(path, identity)
    result = report(path, identity)
    if result != json.loads((path / "result.json").read_text()):
        raise ValueError("changed seam evidence")
    print(result["gpu"], result["frames"], "frames", result["edges"], "seams", result["holes"], "holes")
