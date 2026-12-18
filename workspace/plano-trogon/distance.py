"""Measure the SDK speaker in a 1080p Vulkan pullback with two joint policies."""
import argparse
import hashlib
import json
import os
import re
from pathlib import Path
import shutil
import subprocess
import tempfile

import integrate

STAGE = integrate.ROOT / "integrated"
PROBE = Path(__file__).resolve().parent / "probes/crowd/distance_test.go"
PKG = "trogon/cmd/internal/crowd"
SHOTS = ("default", "all-joints")


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def inputs():
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    return dict(selection=integrate.verify(STAGE, info), probe=sha(PROBE), runner=sha(Path(__file__)))


def insert(text, after, code):
    if text.count(after) != 1:
        raise ValueError("counter location changed: "+after)
    return text.replace(after, after+"\n"+code)


def prepare(tmp, env):
    # Copy the pinned dependency into a private workspace. Do not edit the module cache.
    path = subprocess.check_output(["go", "list", "-m", "-f", "{{.Dir}}",
        "github.com/trogonengine/characters"], cwd=STAGE, env=env, text=True).strip()
    chars = tmp/"characters"
    shutil.copytree(path, chars)
    draw = chars/"presence/draw.go"
    source = draw.read_text()
    source = insert(source, "if every == 1 || !fresh {", """
        if a.id == TraceSubject { TraceUpdated = true; TraceJoints = 0 }""")
    source = insert(source, "a.palette, joints = p.AddPalette(len(c.skin))", """
        if a.id == TraceSubject && TracePose != nil { TraceEvery = every; TracePose(a.palette) }""")
    source = insert(source, "c.skin[i] = mgl32.Ident4() // at rest, for a joint that is gone",
                    "if a.id == TraceSubject { TraceJoints++ }")
    draw.chmod(0o600)
    draw.write_text(source+"""
var TraceSubject uuid.UUID
var TracePose func(uint32)
var TraceUpdated bool
var TraceEvery uint64
var TraceJoints int
""")
    work = tmp/"go.work"
    work.write_text((STAGE/"go.work").read_text().replace("./",str(STAGE)+"/") + "\nuse ./characters\n")
    shutil.copyfile(STAGE/"go.work.sum",tmp/"go.work.sum")
    env["GOWORK"] = str(work)
    src = STAGE/"render/render.go"
    builtin = STAGE/"render/builtin.go"
    (tmp/src.name).write_text(insert(src.read_text(), "r.instLOD[i] = level", """
        if TracePalette != 0 && in.Palette == TracePalette {
            count := m.submeshes[in.Submesh].Count
            if len(m.levels) > 0 { count = m.levels[level].count }
            TraceTriangles += count/3
            TraceParts[int(i)] = true
        }""") + """
var TracePalette, TraceTriangles, TraceCasters uint32
var TraceParts = map[int]bool{}
""")
    base = insert(builtin.read_text(), "planes := casterPlanes(vp)", """
        if n := r.frame.Counts[1]; n != 0 { TraceSplit = r.frame.CascadeSplits[n-1] }""")
    mark = "if gap > limit || len(runs) == 0 {"
    if base.count(mark) != 1:
        raise ValueError("caster loop changed")
    (tmp/builtin.name).write_text(base.replace(mark, """
            if reach == (mgl32.Vec4{}) && TraceParts[int(r.order[b.first+k])] { TraceCasters++ }
            """+mark) + "\nvar TraceSplit float32\n")
    target = STAGE/PKG/"distance_probe_test.go"
    if target.exists():
        raise ValueError("probe would replace a test")
    overlay = tmp/"overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(target): str(PROBE),
        str(src): str(tmp/src.name), str(builtin): str(tmp/builtin.name)}}))
    return overlay


def collect(out):
    before = inputs()
    out.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOWORK=str(STAGE / "go.work"), GOENV="off", CGO_ENABLED="0",
               GOD3_GFX_BACKEND="vulkan", GOPROXY="off", GOFLAGS="-buildvcs=false",
               TROGON_SWEEP=str(out), TROGON_CROWD_OUT=str(out))
    with tempfile.TemporaryDirectory() as tmp, (out/"probe.log").open("xb") as log:
        overlay = prepare(Path(tmp), env)
        subprocess.run(["go","test","-v","-count=1","-overlay",overlay,"-run","^TestDistanceSweep$","./"+PKG],
                       env=env,cwd=STAGE,stdout=log,stderr=subprocess.STDOUT,check=True,timeout=300)
    if inputs() != before:
        raise ValueError("changed inputs during sweep")


def analyze(a, b):
    if len(a) != 361 or len(b) != len(a):
        raise ValueError("missing frames")
    keys = ("frame", "tick", "state", "distance_m", "eye", "focus", "period", "updated",
            "view_z_m", "last_split_m")
    for i, (base, full) in enumerate(zip(a,b)):
        if (any(base[k] != full[k] for k in keys) or base["frame"] != i
                or base["tick"] != a[0]["tick"]+i or full["joints"] != 21
                or (i and base["distance_m"] <= a[i-1]["distance_m"])):
            raise ValueError(f"changed route or control at {i}")
        for row in (base,full):
            if (not 0 < row["joints"] <= 21 or row["triangles"] <= 0
                    or row["period"] not in (1,2,3,4) or row["caster_tests_passed"] < 0
                    or min(row["heap_bytes"],row["vulkan_bytes"],row["last_split_m"]) <= 0
                    or (row["period"] == 1 and not row["updated"])):
                raise ValueError(f"invalid counters at {i}")
            if i == 0 or i == 360 or (row is base and row["joints"] != a[i-1]["joints"]):
                if row.get("board_used_mib",0) <= 0:
                    raise ValueError("missing VRAM reading")
    if (a[-1]["triangles"] >= a[0]["triangles"] or a[-1]["joints"] >= a[0]["joints"]
            or not any(not row["updated"] for row in a) or a[-1]["caster_tests_passed"]):
        raise ValueError("no distance response")
    cut = next(i for i, r in enumerate(a) if r["view_z_m"] > r["last_split_m"])
    return dict(frames=len(a), first_beyond_last_split=a[cut],
                first_reused_pose=next(r for r in a if not r["updated"]),
                pose_updates=sum(r["updated"] for r in a),
                changes=[r for i,r in enumerate(a) if not i or any(
                    r[k] != a[i-1][k] for k in ("period","joints","triangles","caster_tests_passed"))],
                samples=[r for r in a if "board_used_mib" in r])


def report(out):
    log = (out/"probe.log").read_text()
    adapters = re.findall(r'render: adapter backend=vulkan .*adapter="(.+?)" driver=(\S+) window=false',log)
    if (len(adapters)!=2 or adapters[0]!=adapters[1] or "FAIL" in log or "SKIP" in log
            or log.count("--- PASS: TestDistanceSweep ")!=1):
        raise ValueError("incomplete Vulkan playback")
    summary = analyze(*[[json.loads(line) for line in (out/(s+".jsonl")).read_text().splitlines()] for s in SHOTS])
    files = ["probe.log"]
    for s in SHOTS:
        frames = subprocess.check_output(["ffprobe","-v","error","-select_streams","v:0",
            "-count_frames","-show_entries","stream=width,height,r_frame_rate,nb_read_frames",
            "-of","json",out/(s+".mp4")],text=True)
        if json.loads(frames)["streams"] != [dict(width=1920,height=1080,r_frame_rate="24/1",nb_read_frames="361")]:
            raise ValueError("incomplete video")
        files.extend([s+".mp4",s+".jsonl"])
        files.extend(f"{s}-{i:03}.png" for i in [0,60,145,summary["first_beyond_last_split"]["frame"],200,270,360])
    return dict(**inputs(),**summary,gpu=adapters[0][0],driver=adapters[0][1],
                artifacts={f:sha(out/f) for f in files})


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--verify", action="store_true")
    args = parser.parse_args()
    out = args.out.resolve()
    if not args.verify:
        collect(out)
        (out/"result.json").write_text(json.dumps(report(out),indent=2,sort_keys=True)+"\n")
    actual = report(out)
    if actual != json.loads((out/"result.json").read_text()):
        raise ValueError("changed distance evidence")
    print(actual["gpu"],actual["frames"],"paired frames,",actual["pose_updates"],"pose updates")
