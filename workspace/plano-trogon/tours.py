"""Compare streamed regions on every tick of headless, restored and Vulkan SDK tours."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

import integrate

STAGE = integrate.ROOT / "integrated"
PROBES = Path(__file__).resolve().parent / "probes/tours"
SEEDS = (1, 42)
GROUND = ("TestStableGroundInCell", "TestGroundsFollowFoci", "TestGroundsAreKept",
          "TestIdleTickAllocates", "TestGroundHasNoSeams", "TestGroundsAfterRestore")


def identity():
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    return integrate.verify(STAGE, info)


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def overlay(tmp):
    tour = STAGE / "trogon/cmd/internal/tour"
    paths = {}
    for directory, files in ((tour, ["trace.go", "border_test.go"]),
                             (STAGE / "worlds/terrain", ["cells.go", "idle_test.go"])):
        for name in files:
            path = directory / ("probe_" + name)
            if path.exists():
                raise ValueError(f"overlay would replace {path}")
            paths[str(path)] = str(PROBES / name)

    def instrument(path, hooks):
        source = path.read_text()
        for anchor, addition in hooks:
            if source.count(anchor) != 1:
                raise ValueError(f"unrecognized source for {path}: {anchor}")
            source = source.replace(anchor, anchor + "\n" + addition)
        copy = tmp / path.name
        copy.write_text(source)
        paths[str(path)] = str(copy)

    instrument(tour / "tour.go", [
        ("type Plugin struct {", "probe probe"),
        ('Name:   "example.tour.follow",', 'Reads: core.Types(core.T[physics.CharacterBody](), core.T[terrain.Terrain]()),'),
        ("feet := local.Get(body).Position",
         "p.observe(w,ctx.Time().Tick,feet,at.Visited,world.Read[physics.CharacterBody](ctx,s).Get(body).StepHeight)")])
    instrument(STAGE / "trogon/cmd/window/main.go", [
        ("tourTerrain := tour.Terrain()", "tourTerrain.Workers = 2"),
        ("r, ok := trip.Result()", "if ok { trip.PrintProbe() }")])
    config = tmp / "overlay.json"
    config.write_text(json.dumps({"Replace": paths}))
    return str(config)


def run(out, headless):
    out.mkdir(exist_ok=False, parents=True)
    start = identity()
    env = dict(os.environ, GOENV="off", CGO_ENABLED="0", GOPROXY="off", GOMAXPROCS="6",
               GOFLAGS="-buildvcs=false", GOWORK=str(STAGE / "go.work"))
    with tempfile.TemporaryDirectory() as scratch:
        tmp = Path(scratch)
        cfg = overlay(tmp)

        def execute(name, *command, settings=env):
            print("Running", name, flush=True)
            with (out / (name + ".log")).open("xb") as stream:
                subprocess.run(command, env=settings, cwd=STAGE, stdout=stream,
                               stderr=subprocess.STDOUT, timeout=420, check=True)

        execute("ground", "go", "test", "-v", "-count=1", "-overlay", cfg, "-run",
                "^(" + "|".join(GROUND) + ")$", "./physics", "./worlds/terrain")
        execute("headless", "go", "test", "-v", "-count=1", "-overlay", cfg,
                "-run", "^TestBorderReplay$", "./trogon/cmd/internal/tour")
        if not headless:
            window = tmp / "window"
            execute("build", "go", "build", "-overlay", cfg, "-o", window, "./trogon/cmd/window")
            for seed in SEEDS:
                home = tmp / str(seed)
                home.mkdir()
                gpu = dict(env, HOME=str(home), XDG_CACHE_HOME=str(home), XDG_CONFIG_HOME=str(home),
                           XDG_STATE_HOME=str(home), XDG_DATA_HOME=str(home),
                           XDG_SESSION_TYPE="x11", GOD3_GFX_BACKEND="vulkan")
                for var in ("DISPLAY", "WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DBUS_SESSION_BUS_ADDRESS"):
                    gpu.pop(var, None)
                execute(f"window-{seed}", "timeout", "370s", "xvfb-run", "-a", "-s",
                        "-screen 0 1280x800x24 -nolisten tcp", window, "-tour", "-ci", "-seed",
                        str(seed), settings=gpu)
    if identity() != start:
        raise ValueError("integration changed during tour")


def coordinates(cell):
    return cell["Z"], cell["X"]


def validate(trace, workers, ticks, restore):
    if (trace["Ticks"] != ticks or trace["Workers"] != workers or
            not -0.02 <= trace["MinOffset"] <= trace["MaxOffset"] <= 0.35 or
            not 0 <= trace["MaxRise"] <= 0.35):
        raise ValueError("invalid movement or run length")
    last = 0
    player = None
    visits = 0
    crossings = []
    for region in trace["Regions"]:
        tick = region["From"]
        if not last < tick <= ticks or last == 0 and tick != 1:
            raise ValueError(f"invalid region start {tick}")
        if region["Visited"] not in (visits, visits + 1):
            raise ValueError(f"skipped landmark at {tick}")
        visits = region["Visited"]
        held = list(map(coordinates, region["Resident"]))
        ground = list(map(coordinates, region["Ground"]))
        current = coordinates(region["Player"])
        if (held != sorted(set(held)) or ground != sorted(set(ground)) or
                not set(ground) <= set(held) or current not in ground):
            raise ValueError(f"missing or duplicated ground at {tick}")
        if player is not None and current != player:
            crossings.append(tick)
        player, last = current, tick
    if visits != 5 or not crossings or (restore not in crossings if workers == 4 else restore != 0):
        raise ValueError("missing landmarks or boundary restore")
    return crossings


def compare(a, b):
    for x, y in zip(a["Regions"], b["Regions"]):
        if x != y:
            raise ValueError(f'regions diverged at tick {min(x["From"], y["From"])}')
    if {k: v for k, v in a.items() if k != "Workers"} != {k: v for k, v in b.items() if k != "Workers"}:
        raise ValueError("movement or region count differs")


def report(out, headless):
    log = (out / "ground.log").read_text()
    for name in GROUND:
        if log.count(f"--- PASS: {name} ") != 1:
            raise ValueError(f"missing ground test {name}")
    log = (out / "headless.log").read_text()
    runs = re.findall(r"^headless seed (\d+) workers (\d+) restore (\d+) ticks (\d+) hash ([0-9a-f]{16})$", log, re.M)
    traces = re.findall(r"^W40 (.+)$", log, re.M)
    if (len(runs) != len(SEEDS)*2 or len(traces) != len(runs) or
            log.count("--- PASS: TestBorderReplay ") != 1 or "--- FAIL:" in log):
        raise ValueError("missing headless tours")
    rows = {}
    for index, (seed, workers, restore, ticks, state) in enumerate(runs):
        seed, workers, restore, ticks = map(int, [seed, workers, restore, ticks])
        if (seed, workers) != (SEEDS[index//2], (1, 4)[index%2]):
            raise ValueError("wrong seed or worker count")
        trace = json.loads(traces[index])
        crossings = validate(trace, workers, ticks, restore)
        if workers == 1:
            reference = trace
            row = dict(ticks=ticks, hash=state, crossings=crossings, regions=len(trace["Regions"]),
                       max_rise_m=trace["MaxRise"], min_offset_m=trace["MinOffset"],
                       max_offset_m=trace["MaxOffset"], landmarks=5)
            rows[str(seed)] = row
            continue
        compare(reference, trace)
        if state != row["hash"]:
            raise ValueError("restored state differs")
        row["restore_tick"] = restore
        if headless:
            continue
        window = (out / f"window-{seed}.log").read_text()
        expected = f"window: tour of seed {seed}: 5 landmarks in {ticks} ticks, state hash {state}"
        frames = re.findall(r"window: tour drew ([1-9]\d*) frames of (\d+) by (\d+)", window)
        device = re.findall(r'render: adapter backend=vulkan .*adapter="(.+?)" driver=(\S+) window=true', window)
        samples = re.findall(r"^W40 (.+)$", window, re.M)
        if (window.splitlines().count(expected) != 1 or "window-ci: FAIL" in window or
                len(samples) != 1 or len(frames) != 1 or len(device) != 1):
            raise ValueError(f"missing or divergent windowed result for seed {seed}")
        sample = json.loads(samples[0])
        validate(sample, 2, ticks, 0)
        compare(reference, sample)
        row.update(frames=int(frames[0][0]), gpu=device[0][0], driver=device[0][1])
    return dict(selection=identity(), seeds=rows, workers=[1, 4] if headless else [1, 4, 2],
                window=not headless, probes={p.name: sha(p) for p in sorted(PROBES.glob("*.go"))},
                artifacts={p.name: sha(p) for p in sorted(out.glob("*.log"))})


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--headless", action="store_true")
    parser.add_argument("--verify", action="store_true")
    args = parser.parse_args()
    dest = args.out.resolve()
    if not args.verify:
        run(dest, args.headless)
    result = report(dest, args.headless)
    record = dest / "result.json"
    if args.verify:
        if result != json.loads(record.read_text()):
            raise ValueError("changed tour evidence")
    else:
        record.write_text(json.dumps(result, indent=2, sort_keys=True)+"\n")
    print("Matched workers", result["workers"], "seeds", SEEDS)
