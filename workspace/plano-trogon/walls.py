"""Compare thin-wall impacts using Studio's dependency and the integrated engine."""
import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import shutil
import statistics
import subprocess
import tempfile

import integrate

ROOT = integrate.ROOT
PROBE = ROOT / "plano-trogon/probes/walls/main.go"
PHYSICS = "github.com/trogonengine/physics"
SHAPES = ("sphere", "capsule", "box")


def summarize(data):
    rows = data["Results"]
    if (data["Lanes"], data["Ticks"], data["Hz"]) != (64, 8, 60):
        raise ValueError("wrong sample setup")
    speeds = (1, 2, 4, 8, 16, 32, 64, 100, 200, 400, 600, 800, 1000)
    expected = [(shape, speed, width) for shape in SHAPES for speed in speeds for width in (.001, .01, .1)]
    if [(r["Shape"], r["Speed"], r["Thickness"]) for r in rows] != expected:
        raise ValueError("incomplete sweep")
    for r in rows:
        if (not math.isclose(r["Ratio"], r["Speed"] / data["Hz"] / r["Thickness"]) or
                len(bytes.fromhex(r["Trace"])) != 32 or r["NSPerBodyTick"] <= 0):
            raise ValueError("invalid impact trace, ratio or timing")
    result = {}
    for kind in SHAPES:
        trials = [r for r in rows if r["Shape"] == kind]
        failed = [r["Speed"] for r in trials if r["Crossed"] or r["Missed"] or
                  r["Contacts"] < data["Lanes"] or not r["Replay"]]
        result[kind] = dict(first_bad_mps=min(failed, default=None),
                            median_ns_per_body_tick=statistics.median(r["NSPerBodyTick"] for r in trials),
                            crossed=sum(r["Crossed"] for r in trials), missed=sum(r["Missed"] for r in trials),
                            stable_order=all(r["Replay"] for r in trials))
    return result


def run(out):
    stage = ROOT / "integrated"
    info = json.loads((ROOT / "output/integration/E02/air.json").read_text())
    signature = integrate.verify(stage, info)
    out.mkdir(parents=True, exist_ok=False)
    report = dict(selection=signature, probe_sha256=hashlib.sha256(PROBE.read_bytes()).hexdigest())
    traces = []
    with tempfile.TemporaryDirectory() as tmp:
        editor = Path(tmp)
        for name in ("go.mod", "go.sum"):
            shutil.copyfile(stage / "editor-src" / name, editor / name)
        for key, cwd, work in [("pinned", editor, "off"), ("integrated", stage, str(stage / "go.work"))]:
            env = dict(os.environ, GOWORK=work, GOMAXPROCS="1", GOPROXY="off", GONOPROXY="none",
                       GOTOOLCHAIN="go1.27.1", GOENV="off", CGO_ENABLED="0", GOFLAGS="-buildvcs=false -mod=readonly")

            def go(*args):
                return subprocess.check_output(["go", *args], cwd=cwd, env=env, text=True).strip()

            module = json.loads(go("list", "-json=Module", PHYSICS))["Module"]
            if module.get("Replace") or module["Path"] != PHYSICS:
                raise ValueError("unexpected physics replacement")
            if key == "pinned":
                if module["Version"] != "v0.1.0-alpha.5" or not module["Sum"]:
                    raise ValueError("Studio pin changed, review comparison")
            elif Path(module["Dir"]) != stage / "physics":
                raise ValueError("missing workspace physics")
            exe = editor / key
            go("build", "-o", str(exe), str(PROBE))
            with (out / (key + ".json")).open("wb") as f:
                p = subprocess.run([exe], env=env, cwd=editor, stdout=f)
            data = json.loads((out / (key + ".json")).read_text())
            traces.append([row["Trace"] for row in data["Results"]])
            report[key] = dict(go=go("version"), version=module.get("Version", "workspace"),
                               checksum=module.get("Sum", signature), status=p.returncode,
                               cases=len(data["Results"]), shapes=summarize(data))
    if integrate.verify(stage, info) != signature:
        raise ValueError("workspace changed during comparison")
    report["same_order"] = traces[0] == traces[1]
    (out / "comparison.json").write_text(json.dumps(report, indent=2) + "\n")
    if not report["same_order"] or any(report[k]["status"] or any(
            r["first_bad_mps"] is not None for r in report[k]["shapes"].values()) for k in ("pinned", "integrated")):
        raise ValueError("missed contact, crossing or unstable replay, inspect comparison.json")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    run(parser.parse_args().out.resolve())
