"""Rebuild and validate the Linux Waterworks A/B graphics reference offline."""
import argparse
import io
import json
import os
import re
import shutil
import time
from pathlib import Path
import subprocess
import sys
import tarfile

import inventory as audit

ROOT = Path(__file__).resolve().parents[1]
EVIDENCE = ROOT / "output/integration"
WATERWORKS = "d790fa81d2bb450fabe982ee9e81009c5e123b46"
ARCHIVE = "5c13c9cd55b3582f94baee009d011ffa573b132fdec5b547de1594d11eb5dd98"
SDK = "b263ee3dc69e7e8cbf221ae9e3023a492b17bd8c"
RENDER = "139ff36c0e8b6edc59381e1ee89631848d232e60"
SCENE = "testdata/scenarios/refgame/store.json"
ROUTE = "refgame.r5.find"
ROUTE_HASH = "630d8ddfc4e0bb8c"
CONFIG = {"test": ROUTE, "preset": "Default", "width": 1920, "height": 1080,
          "backend": "vulkan", "warmup_seconds": 10}
SAMPLES = 4
VARIANTS = ("baseline", "candidate")
ENDPOINT = Path(__file__).with_name("route-end.patch")
BUILD = ["build", "-trimpath", "-buildvcs=false", "-tags", "dev", "-o", "../game", "./cmd/game"]


def sha(path):
    return audit.describe(path, "source")["sha256"]


def save(path, data):
    with path.open("x") as stream:
        json.dump(data, stream, sort_keys=True, indent=2)
        stream.write("\n")


def export(repo, revision, dest):
    data = subprocess.check_output(["git", "archive", "--format=tar", revision], cwd=repo)
    with tarfile.open(fileobj=io.BytesIO(data)) as archive:
        archive.extractall(dest, filter="data")


def source_hashes(stage):
    return {d: audit.module_files(stage, Path(d), set())["source_sha256"]
            for d in ("render", "trogon", "waterworks")}


def go(stage, *args):
    cmd = ["go", *args]
    p = subprocess.run(cmd, cwd=stage / "waterworks", capture_output=True, text=True,
                       env=dict(os.environ, CGO_ENABLED="0", GOPROXY="off", GONOPROXY="none",
                                GOENV="off", GOFLAGS="", GOWORK=str(stage / "go.work")))
    if p.returncode:
        raise ValueError(f"{stage}: {' '.join(cmd)} failed\n{p.stdout[-2500:]}\n{p.stderr[-2500:]}")
    return p.stdout


def verify_replay(events):
    test = "TestBenchTraversal/" + ROUTE
    rows = [e for e in map(json.loads, events.splitlines()) if e.get("Test") == test]
    outcomes = [e["Action"] for e in rows if e["Action"] in ("pass", "skip", "fail")]
    replays = [e["Output"].strip().split("replay ", 1)[1] for e in rows
               if e["Action"] == "output" and "replay " in e.get("Output", "")]
    if outcomes != ["pass"] or replays != [f"1727 ticks, hash {ROUTE_HASH}"]:
        raise ValueError(f"{ROUTE}: expected a single successful pinned replay")


def prepare(out, manifest, game):
    info = json.loads(manifest.read_text())
    audit.compare(info, info)
    if sha(game) != ARCHIVE:
        raise ValueError("Waterworks archive mismatch")
    module = info["modules"]["m11-m12/render"]
    current = audit.module_files(ROOT, Path("m11-m12/render"), set())
    if module["head"] != RENDER or any(module[k] != v for k, v in current.items()):
        raise ValueError("renderer no longer matches E01")
    out.mkdir(parents=True, exist_ok=False)
    data = {"inventory": info["sha256"], "sdk": SDK, "waterworks": WATERWORKS,
            "archive_sha256": ARCHIVE, "render_base": RENDER, "config": CONFIG,
            "endpoint_sha256": sha(ENDPOINT), "scene_samples": SAMPLES, "build": BUILD, "cgo": 0, "variants": {}}
    for name in VARIANTS:
        print(f"Building {name}", flush=True)
        stage = out / name
        stage.mkdir()
        with tarfile.open(game) as archive:
            archive.extractall(stage / "waterworks", filter="data")
        # Both renderers measure the same endpoint in the pinned game.
        subprocess.run(["patch", "-s", "--batch", "--forward", "--fuzz=0", "-p1", "-i", ENDPOINT],
                       cwd=stage / "waterworks", check=True)
        export(ROOT / "m13-m16/trogon", SDK, stage / "trogon")
        if name == "baseline":
            export(ROOT / "m11-m12/render", RENDER, stage / "render")
        else:
            subset = {"workspaces": {}, "modules": {"m11-m12/render": module}}
            audit.copy_inputs(ROOT, stage, subset, False)
            (stage / "m11-m12/render").rename(stage / "render")
            (stage / "m11-m12").rmdir()
        work = stage / "go.work"
        work.write_text("go 1.27.0\n\nuse (\n\t./render\n\t./trogon\n\t./waterworks\n)\n")
        graph = audit.resolve(stage, ".", True)
        go(stage, *BUILD)
        record = {"graph": graph, "binary_sha256": sha(stage / "game"),
                  "sources": source_hashes(stage), "route_sha256": sha(stage / "waterworks" / SCENE),
                  "workspace_sha256": sha(work), "sums_sha256": sha(stage / "go.work.sum"),
                  "target": json.loads(go(stage, "env", "-json", "GOOS", "GOARCH", "GOAMD64"))}
        if name == "candidate" and record["sources"]["render"] != module["source_sha256"]:
            raise ValueError("candidate source changed while building")
        data["variants"][name] = record
    # Run the actual five-room scenario on each build's module graph.
    # The test enforces the delayed room activation and final analysis.
    for name in VARIANTS:
        stage = out / name
        events = go(stage, "test", "-json", "-count=1", "-tags", "dev",
                    "-run", "^TestBenchTraversal$/^refgame[.]r5[.]find$", "./cmd/game")
        (stage / "route.jsonl").write_text(events)
        verify_replay(events)
        data["variants"][name]["route_passed"] = True
    validate_build(data)
    save(out / "build.json", {"sha256": audit.digest(data), **data})
    print("Both builds passed", ROUTE, audit.digest(data))


def validate_build(data):
    expected = dict(sdk=SDK, waterworks=WATERWORKS, archive_sha256=ARCHIVE, render_base=RENDER,
                    endpoint_sha256=sha(ENDPOINT), scene_samples=SAMPLES, config=CONFIG, build=BUILD, cgo=0)
    for field, value in expected.items():
        if data.get(field) != value:
            raise ValueError(f"wrong or missing {field}")
    if not data.get("inventory") or set(data["variants"]) != set(VARIANTS):
        raise ValueError("missing inventory or variants")
    for name, item in data["variants"].items():
        graph = item["graph"]
        if (not graph["modules"] or not graph["edges"] or not graph["toolchain"] or
                graph["graph_sha256"] != audit.digest([graph["modules"], graph["edges"]])):
            raise ValueError(f"invalid module graph for {name}")
        for key in ("route_sha256", "workspace_sha256", "sums_sha256", "binary_sha256"):
            if not re.fullmatch("[a-f0-9]{64}", item[key]):
                raise ValueError(f"invalid {key}")
    a, b = (data["variants"][v] for v in VARIANTS)
    for field in ("target", "route_sha256", "workspace_sha256"):
        if not a[field] or a[field] != b[field]:
            raise ValueError(f"mismatched {field}")
    if a["graph"]["toolchain"] != b["graph"]["toolchain"]:
        raise ValueError("mismatched Go toolchain")
    for name in ("trogon", "waterworks"):
        if not a["sources"][name] or a["sources"][name] != b["sources"][name]:
            raise ValueError(f"mismatched {name} inputs")
    if a["sources"]["render"] == b["sources"]["render"]:
        raise ValueError("identical renderer sources")
    if not all(item["route_passed"] is True for item in (a, b)):
        raise ValueError("route gate incomplete")


def check_install(out):
    report = json.loads((out / "build.json").read_text())
    signature = report.pop("sha256")
    if signature != audit.digest(report):
        raise ValueError("build manifest checksum mismatch")
    validate_build(report)
    if report["config"] != CONFIG or report["scene_samples"] != SAMPLES:
        raise ValueError("capture settings differ")
    for name in VARIANTS:
        stage = out / name
        item = report["variants"][name]
        verify_replay((stage / "route.jsonl").read_text())
        for path, field in (("game", "binary_sha256"), ("go.work", "workspace_sha256"),
                            ("go.work.sum", "sums_sha256"), ("waterworks/" + SCENE, "route_sha256")):
            if sha(stage / path) != item[field]:
                raise ValueError(f"{name}: {path} changed")
        if source_hashes(stage) != item["sources"]:
            raise ValueError(f"{name}: source changed")
    return signature


def validate_sample(sample, *, on_battery=None):
    errors = []
    for field, value in CONFIG.items():
        if sample.get(field) != value:
            errors.append(f"wrong or missing {field}")
    if sample.get("hash") != ROUTE_HASH:
        errors.append("wrong or missing traversal hash")
    for field in ("power", "governor", "gpu", "driver"):
        value = sample.get(field)
        # The pinned game looks only for an online Mains device. Desktops
        # can expose no Mains node. Preserve its explicit "unknown" and use
        # the separately observed system battery state, never a default.
        if field == "power" and value == "unknown" and type(on_battery) is bool:
            continue
        if not isinstance(value, str) or value.strip().lower() in ("", "unknown", "n/a"):
            errors.append(f"missing {field}")
    metrics = sample.get("run", {})
    for key, value in (("scene_samples", SAMPLES), ("internal_width", CONFIG["width"]),
                       ("internal_height", CONFIG["height"])):
        if metrics.get(key) != value:
            errors.append(f"wrong or missing {key}")
    for key in ("images", "draws_p99", "period_p99_ns", "draw_cpu_p99_ns", "tagged_vram_bytes",
                "hitches_over_33ms"):
        if type(metrics.get(key)) is not int or metrics[key] < (0 if key == "hitches_over_33ms" else 1):
            errors.append(f"invalid {key}")
    return errors


def probe(*args):
    try:
        proc = subprocess.run(args, capture_output=True, text=True, timeout=5,
                              env=dict(os.environ, LC_ALL="C"))
        if proc.returncode == 0:
            return proc.stdout.strip()
    except (OSError, subprocess.TimeoutExpired):
        pass
    return ""


def host_state():
    # Keep the probe results, including unavailable readings. The observer
    # must not change the power profile, GPU clocks or display settings.
    return dict(upower=probe("busctl", "get-property", "org.freedesktop.UPower",
                             "/org/freedesktop/UPower", "org.freedesktop.UPower", "OnBattery"),
                tuned=probe("tuned-adm", "active"),
                gpu_limit=probe("nvidia-smi", "--query-gpu=name,driver_version,power.limit",
                                "--format=csv,noheader,nounits"),
                monitors=probe("xrandr", "--listactivemonitors"),
                mode=probe("xrandr", "--current"),
                connected=sorted(f.parent.name for f in Path("/sys/class/drm").glob("card*-*/status")
                                 if f.read_text().strip() == "connected"),
                cpu=next((line.split(":", 1)[1].strip() for line in Path("/proc/cpuinfo").read_text().splitlines()
                          if line.startswith("model name")), ""),
                ram=next((line for line in Path("/proc/meminfo").read_text().splitlines()
                          if line.startswith("MemTotal:")), ""))


def host_errors(state, display):
    errors = []
    monitors = state.get("monitors", "").splitlines()
    if len(monitors) != 2 or monitors[0] != "Monitors: 1":
        errors.append("requires a single identifiable active monitor")
    if not any("*" in line for line in state.get("mode", "").splitlines()):
        errors.append("missing current display mode")
    if display not in ("physical", "xvfb") or "connected" not in state:
        errors.append("missing display identity")
    elif display == "physical":
        connectors = {name.split("-", 1)[1] for name in state["connected"] if "-" in name}
        if not monitors or not connectors.intersection(monitors[-1].split()):
            errors.append("no matched physical monitor")
    elif len(monitors) == 2 and not monitors[1].endswith(" screen"):
        errors.append("expected a virtual screen")
    if state.get("upower") not in ("b true", "b false"):
        errors.append("missing system power reading")
    if not state.get("tuned", "").startswith("Current active profile: ") or not state.get("gpu_limit"):
        errors.append("missing power profile or GPU power limit")
    if not state.get("cpu") or not state.get("ram"):
        errors.append("missing CPU or memory")
    return errors


def builders():
    # Record only compiler names. Never save unrelated process arguments.
    active = set()
    for path in Path("/proc").glob("[0-9]*/comm"):
        try:
            name = path.read_text(errors="replace").strip()
        except OSError:
            continue
        if name in {"compile", "link", "go", "rustc", "cc1", "cc1plus", "clang", "clang++"}:
            active.add(name)
    return active


def observation_errors(report):
    before, after = report["before"], report["after"]
    errors = host_errors(before, report["display"])
    if before != after:
        errors.append("host conditions changed during traversal")
    if report["builders"] != []:
        errors.append("compiler activity during traversal")
    if report["exit"] != 0:
        errors.append("game failed or timed out")
    sample = report["observation"]
    power = {"b true": True, "b false": False}.get(before.get("upower"))
    errors.extend(validate_sample(sample, on_battery=power))
    if sample.get("power") == "mains" and power is True:
        errors.append("conflicting system power readings")
    if sample.get("session_ticks") != 1727:
        errors.append("wrong or missing session length")
    shutdown = sample.get("shutdown_ticks")
    if (type(shutdown) is not int or shutdown < 1727 or
            not re.fullmatch("[0-9a-f]{16}", sample.get("shutdown_hash", "")) or
            shutdown == 1727 and sample["shutdown_hash"] != ROUTE_HASH):
        errors.append("invalid shutdown state")
    gpu = before.get("gpu_limit", "").split(", ")
    if (len(gpu) != 3 or gpu[:2] != [sample.get("gpu"), sample.get("driver")]
            or not re.fullmatch(r"[0-9]+(?:[.][0-9]+)?", gpu[2]) or float(gpu[2]) <= 0):
        errors.append("GPU identity or power limit mismatch")
    if report["display"] == "physical" and "llvmpipe" in sample.get("gpu", "").lower():
        errors.append("software device cannot certify a physical GPU")
    return errors


ARGS = ["-platform", "x11", "-bench=" + ROUTE, "-preset", CONFIG["preset"]]
CACHE = "new private directories"


def read_game_result(dest):
    lines = [line for line in (dest / "stdout.log").read_text(errors="replace").splitlines()
             if line.startswith("{")]
    if len(lines) != 1:
        raise ValueError("expected one traversal result")
    return json.loads(lines[0])


def capture(out, name, dest, display):
    signature = check_install(out)
    dest.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOGPU_GRAPHICS_API="vulkan", GOD3_GFX_BACKEND="vulkan",
               HOME=str(dest), PULSE_SERVER=f"unix:{dest}/no-audio")
    for key in ("CONFIG", "DATA", "STATE", "CACHE"):
        env[f"XDG_{key}_HOME"] = str(dest / key.lower())
    env["MESA_SHADER_CACHE_DIR"] = str(dest / "mesa")
    env["__GL_SHADER_DISK_CACHE_PATH"] = str(dest / "nvidia")
    stage = out / name
    report = {"build_sha256": signature, "variant": name, "display": display,
              "cache": CACHE, "audio": "no physical output", "args": ARGS,
              "vsync_requested": True, "before": host_state(), "exit": None}
    errors = []
    active = builders()
    report["start_ns"] = time.time_ns()
    with (dest / "stdout.log").open("xb") as stdout, (dest / "stderr.log").open("xb") as stderr:
        try:
            with subprocess.Popen([str(stage / "game"), *ARGS], cwd=stage / "waterworks",
                                  env=env, stdout=stdout, stderr=stderr) as game:
                until = time.monotonic() + 300
                while game.poll() is None:
                    if time.monotonic() > until:
                        errors.append("traversal timeout")
                        game.kill()
                        break
                    time.sleep(.5)
                    active.update(builders())
                report["exit"] = game.wait()
        except OSError as exc:
            errors.append(str(exc))
    report.update(end_ns=time.time_ns(), builders=sorted(active), after=host_state(),
                  logs={key: sha(dest / key) for key in ("stdout.log", "stderr.log")})
    try:
        report["observation"] = read_game_result(dest)
        errors.extend(observation_errors(report))
    except (ValueError, AttributeError, TypeError) as exc:
        errors.append(f"invalid result: {exc}")
    report["errors"] = errors
    report["valid"] = not errors
    save(dest / "observation.json", report)
    if errors:
        raise ValueError(", ".join(errors))


ORDER = (("a", "baseline"), ("a", "candidate"), ("b", "candidate"), ("b", "baseline"))


def repeat(a, b, dest, display):
    if a.samefile(b):
        raise ValueError("two different installations required")
    signatures = [check_install(path) for path in (a, b)]
    if signatures[0] != signatures[1]:
        raise ValueError("different builds")
    for name in VARIANTS:
        if (a / name / "game").samefile(b / name / "game"):
            raise ValueError("shared binary across installations")
    dest.mkdir(parents=True, exist_ok=False)
    for name, path in (("a", a), ("b", b)):
        shutil.copyfile(path / "build.json", dest / (name + ".json"))
        for variant in VARIANTS:
            shutil.copyfile(path / variant / "route.jsonl", dest / (name + "-" + variant + ".jsonl"))
    # Repeat the entire pair only for detected compiler activity.
    # A rendering failure or differing route remains a hard failure.
    for name, path in (("a", a), ("b", b)):
        variants = [variant for installation, variant in ORDER if installation == name]
        for attempt in range(3):
            contaminated = False
            for variant in variants:
                print("Running", name, variant, "attempt", attempt + 1, flush=True)
                try:
                    capture(path, variant, dest / (name + "-" + variant), display)
                except ValueError as exc:
                    if str(exc) != "compiler activity during traversal":
                        raise
                    contaminated = True
            if not contaminated:
                break
            rejected = dest / f"rejected-{name}-{attempt + 1}"
            rejected.mkdir()
            for variant in variants:
                (dest / (name + "-" + variant)).rename(rejected / variant)
            print("Rejected pair", rejected, flush=True)
        else:
            raise ValueError("compiler activity during all three attempts")
    if [check_install(path) for path in (a, b)] != signatures:
        raise ValueError("installation changed during capture")
    result = compare(dest)
    save(dest / "result.json", result)
    print("Repeated", result["build_sha256"], flush=True)


def collect(sessions, dest):
    """Recover complete pairs from interrupted repeats on the same two installs.

    Only one clean pair per install is accepted. Never select among clean
    samples, split pairs, change run order or discard a non-compiler error.
    """
    dest.mkdir(parents=True, exist_ok=False)
    for i, session in enumerate(sessions):
        for name in ("a.json", "b.json", *(f"{key}-{v}.jsonl" for key, v in ORDER)):
            if i == 0:
                shutil.copyfile(session / name, dest / name)
            elif sha(session / name) != sha(dest / name):
                raise ValueError(f"mixed installations: {name}")
        for key in ("a", "b"):
            pairs = [(pair.name, {v: pair / v for v in VARIANTS})
                     for pair in sorted(session.glob(f"rejected-{key}-*"))]
            current = {v: session / (key + "-" + v) for v in VARIANTS}
            if any(path.exists() for path in current.values()):
                pairs.append((f"rejected-{key}-last", current))
            for label, pair in pairs:
                errors = [json.loads((path / "observation.json").read_text())["errors"] for path in pair.values()]
                for variant, path in pair.items():
                    here = dest / (key + "-" + variant)
                    if any(errors):
                        here = dest / (label + f"-session-{i+1}") / variant
                    here.mkdir(parents=True, exist_ok=False)
                    for file in ("observation.json", "stdout.log", "stderr.log"):
                        shutil.copyfile(path / file, here / file)
    result = compare(dest)
    save(dest / "result.json", result)
    print("Collected", result["build_sha256"])


def compare(dest):
    records = [json.loads((dest / (name + ".json")).read_text()) for name in ("a", "b")]
    if records[0] != records[1]:
        raise ValueError("different installation manifests")
    build = records[0]
    digest = build.pop("sha256")
    if digest != audit.digest(build) or build["config"] != CONFIG or build["scene_samples"] != SAMPLES:
        raise ValueError("invalid build manifest")
    validate_build(build)
    settings = None
    last_end = 0
    captures = {}
    # Independent installs can finish in either order. Each complete pair
    # must retain its own order, and all four intervals must be disjoint.
    def start(pair):
        return json.loads((dest / "-".join(pair) / "observation.json").read_text())["start_ns"]

    order = ORDER if start(ORDER[0]) < start(ORDER[2]) else ORDER[2:] + ORDER[:2]
    for name, variant in order:
        key = name + "-" + variant
        verify_replay((dest / (key + ".jsonl")).read_text())
        here = dest / key
        report = json.loads((here / "observation.json").read_text())
        if (report["variant"] != variant or report["build_sha256"] != digest or
                report["args"] != ARGS or report["vsync_requested"] is not True or
                report["cache"] != CACHE or report["audio"] != "no physical output" or
                report["start_ns"] <= last_end or report["end_ns"] <= report["start_ns"]):
            raise ValueError("invalid run identity or order: " + key)
        last_end = report["end_ns"]
        if report["logs"] != {log: sha(here / log) for log in ("stdout.log", "stderr.log")}:
            raise ValueError("changed raw logs: " + key)
        if read_game_result(here) != report["observation"]:
            raise ValueError("changed raw results: " + key)
        if observation_errors(report) or report["errors"] or report["valid"] is not True:
            raise ValueError("invalid capture: " + key)
        sample = report["observation"]
        config = dict(CONFIG, display=report["display"], host=report["before"],
                      samples=SAMPLES, vsync_requested=True, cache=CACHE,
                      governor=sample["governor"], game_power=sample["power"],
                      session_ticks=sample["session_ticks"], hash=sample["hash"])
        if settings is not None and config != settings:
            raise ValueError("different capture conditions: " + key)
        settings = config
        captures[key] = sha(here / "observation.json")
    rejected = {}
    for pair in sorted(dest.glob("rejected-*")):
        reasons = set()
        for variant in VARIANTS:
            path = pair / variant
            report = json.loads((path / "observation.json").read_text())
            if (report["variant"] != variant or report["build_sha256"] != digest or
                    report["logs"] != {log: sha(path / log) for log in ("stdout.log", "stderr.log")} or
                    read_game_result(path) != report["observation"] or
                    report["errors"] != observation_errors(report)):
                raise ValueError("changed rejected sample")
            reasons.update(report["errors"])
            rejected[pair.name + "/" + variant] = sha(path / "observation.json")
        if reasons != {"compiler activity during traversal"}:
            raise ValueError("cannot discard a clean pair or a rendering failure")
    return dict(build_sha256=digest, settings=settings, observations=captures,
                order=list(captures), rejected=rejected, reproduced=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="action", required=True)
    build = sub.add_parser("prepare")
    build.add_argument("out", type=Path)
    build.add_argument("--manifest", type=Path, default=EVIDENCE / "E01.json")
    build.add_argument("--game", type=Path, default=EVIDENCE / "waterworks-d790fa8.tar.gz")
    check = sub.add_parser("check")
    check.add_argument("out", type=Path)
    take = sub.add_parser("capture")
    take.add_argument("out", type=Path)
    take.add_argument("variant", choices=VARIANTS)
    take.add_argument("dest", type=Path)
    take.add_argument("--display", required=True, choices=("xvfb", "physical"))
    pair = sub.add_parser("repeat")
    for name in ("first", "second", "dest"):
        pair.add_argument(name, type=Path)
    pair.add_argument("--display", required=True, choices=("xvfb", "physical"))
    verify = sub.add_parser("verify")
    verify.add_argument("dest", type=Path)
    recover = sub.add_parser("collect")
    recover.add_argument("dest", type=Path)
    recover.add_argument("sessions", type=Path, nargs="+")
    args = parser.parse_args()
    try:
        if args.action == "verify":
            result = compare(args.dest)
            if result != json.loads((args.dest / "result.json").read_text()):
                raise ValueError("changed comparison")
            print("Verified", result["build_sha256"])
        elif args.action == "collect":
            collect(args.sessions, args.dest)
        elif args.action == "repeat":
            repeat(args.first.resolve(), args.second.resolve(), args.dest.resolve(), args.display)
        elif args.action == "prepare":
            prepare(args.out.resolve(), args.manifest, args.game)
        elif args.action == "check":
            print(check_install(args.out.resolve()))
        else:
            capture(args.out.resolve(), args.variant, args.dest.resolve(), args.display)
    except (OSError, ValueError, KeyError, TypeError, AttributeError, subprocess.CalledProcessError) as exc:
        parser.error(str(exc))


if __name__ == "__main__":
    main()
