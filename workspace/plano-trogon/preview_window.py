"""Exercise Go Play on a disposable project and private X server."""
import argparse
import ctypes as c
import json
import os
import re
from pathlib import Path
import subprocess
import sys
import tempfile
import time

import expedition
import integrate
import live
import live_check


# Distinguish the two workers from their 2048 MiB preview parent in procfs.
CEILINGS = (1536, 1792)


def check_workers(pid, step, history):
    expected = set(CEILINGS)
    if step in ("live-vm","panel-draft","panel-reset"):
        expected = {CEILINGS[0], CEILINGS[1] - 128}
    if step == "crash":
        expected.remove(CEILINGS[0])
    elif step == "over":
        expected.remove(CEILINGS[1])
    elif step == "stopped":
        expected.clear()
    candidates = {}
    for child in live_check.children(pid):
        try:
            if live_check.virtual_limit(child) == 2048:
                candidates[child] = sorted(live_check.children(child))
        except (ProcessLookupError, ValueError):
            continue  # Studio can also run a build or asset worker
    if step == "stopped":
        previous = history["allocated"]
        if candidates or any(Path(f"/proc/{p}").exists() for p in previous["workers"]):
            raise RuntimeError("preview workers survived Stop")
        return
    if len(candidates) != 1:
        raise RuntimeError(f"{step}: expected one limited preview, found {candidates}")
    preview, children = next(iter(candidates.items()))
    workers = {child: live_check.virtual_limit(child) for child in children}
    if sorted(workers.values()) != sorted(expected):
        raise RuntimeError(f"{step}: unexpected virtual ceilings {workers}")
    if step in ("crash", "resumed", "over", "restarted", "allocated"):
        previous = next(reversed(history.values()))
        if previous["preview"] != preview or not (workers.items() <= previous["workers"].items()
                                                 or previous["workers"].items() <= workers.items()):
            raise RuntimeError(f"{step}: healthy worker or preview replaced")
    if step in ("compile-error", "restore-error", "swapped"):
        initial = history["running"]
        unchanged = initial["workers"].items() & workers.items()
        want = [CEILINGS[1]] if step == "swapped" else sorted(CEILINGS)
        if initial["preview"] != preview or sorted(limit for _, limit in unchanged) != want:
            raise RuntimeError(f"{step}: unexpected child turnover {initial} -> {workers}")
    if step in ("live-rss", "live-vm", "live-allocation"):
        previous = next(reversed(history.values()))
        unchanged = previous["workers"].items() & workers.items()
        expected_same = sorted(CEILINGS) if step == "live-allocation" else [CEILINGS[0]]
        if previous["preview"] != preview or sorted(v for _, v in unchanged) != expected_same:
            raise RuntimeError(f"{step}: live budget replaced wrong worker")
    if step.startswith("panel-"):
        previous = next(reversed(history.values()))
        same = previous["workers"].items() & workers.items()
        want = [CEILINGS[0]] if step in ("panel-apply", "panel-rebuild") else sorted(expected)
        if previous["preview"] != preview or sorted(v for _, v in same) != want:
            raise RuntimeError(f"{step}: unexpected process turnover")
    if step == "raised" and preview == history["restarted"]["preview"]:
        raise RuntimeError("budget edit did not rebuild preview")
    history[step] = dict(preview=preview, workers=workers)


def window(binary, out, project, game):
    # Only launched by xvfb-run, with the parent display removed.
    x = c.CDLL("libX11.so.6")
    xt = c.CDLL("libXtst.so.6")
    x.XOpenDisplay.restype = c.c_void_p
    display = c.c_void_p(x.XOpenDisplay(os.environ["DISPLAY"].encode()))
    if not display:
        raise RuntimeError("private display unavailable")

    def send(event, *args):
        if app.poll() is not None or not event(display, *args, c.c_ulong(0)):
            raise RuntimeError("Studio stopped or XTest input failed")
        x.XSync(display, 0)
        time.sleep(.15)

    def key(symbol, pressed):
        send(xt.XTestFakeKeyEvent, x.XKeysymToKeycode(display, symbol), pressed)

    def click(x, y):
        send(xt.XTestFakeMotionEvent, 0, x, y)
        send(xt.XTestFakeButtonEvent, 1, 1)
        send(xt.XTestFakeButtonEvent, 1, 0)

    history = {}

    def capture(name):
        if (game / "budgets.go").is_file():
            check_workers(app.pid, name, history)
            (out / "processes.json").write_text(json.dumps(history, indent=2)+"\n")
        subprocess.run(["import", "-window", "root", out / (name + ".png")], check=True)


    def tap(code):
        key(code, 1)
        key(code, 0)

    src = game / "main.go"
    code = src.read_text()
    log = out / "window.log"
    with log.open("xb") as stream:
        app = subprocess.Popen([binary, "-project", project, "-preview", game, "-preview-memory", "2147483648"], stdout=stream, stderr=stream)
        try:
            deadline = time.monotonic() + 25
            while "window: started" not in log.read_text():
                if app.poll() is not None or time.monotonic() > deadline:
                    raise RuntimeError(f"Studio failed to start, see {log}")
                time.sleep(.15)
            time.sleep(1.6)
            tap(0xffc2)  # F5
            time.sleep(2)
            if os.environ.get("TROGON_EXPEDITION") == str(game.parent):
                crossing(app, game.parent, out, tap, capture)
                return
            capture("running")
            if (game / "budgets.go").is_file():
                source = game.parent / "Teal" / "main.go"
                original = source.read_text()
                diagnostics = game.parent / "reload.jsonl"
                for i, (stage, edit, problem) in enumerate((
                        ("compile-error", original + "\ninvalid\n", "plugin build"),
                        ("restore-error", original.replace("Uint64(data)", "Uint64(data) + 1"), "state mismatch"),
                        ("swapped", original.replace("ticks += 1", "ticks += 3"), ""))):
                    start = time.monotonic()
                    source.write_text(edit)
                    while True:
                        lines = diagnostics.read_text().splitlines() if diagnostics.exists() else []
                        if len(lines) > i:
                            record = json.loads(lines[i])
                            break
                        if app.poll() is not None or time.monotonic() - start > 20:
                            raise RuntimeError(f"{stage}: no reload diagnostic, got {lines}")
                        time.sleep(.03)
                    elapsed = time.monotonic() - start
                    if record["Name"] != "Teal" or problem not in record["Problem"]:
                        raise RuntimeError(f"{stage}: {record}")
                    if not problem and (record["Generation"] != 1 or record["Problem"]
                                        or record["Before"] < 3 or record["After"] != record["Before"] + 3):
                        raise RuntimeError(f"lost live state: {record}")
                    if i and record["Before"] <= previous:
                        raise RuntimeError("old worker stopped advancing during compilation")
                    previous = record["Before"]
                    with (out / "reload.jsonl").open("a") as report:
                        report.write(json.dumps(dict(record, elapsed=elapsed))+"\n")
                    time.sleep(.25)
                    capture(stage)
                tap(ord("c"))
                key(ord("d"), 1)
                key(0x20, 1)
                time.sleep(.35)
                capture("crash")
                key(0x20, 0)
                key(ord("d"), 0)
                for name, button in (("resumed", "r"), ("over", "m"), ("restarted", "r")):
                    tap(ord(button))
                    time.sleep(.4)
                    capture(name)
                tap(ord("2"))
                for name, button in (("live-rss", "="), ("live-allocation", "m"), ("live-vm", "[")):
                    tap(ord(button))
                    if name != "live-allocation":
                        count = 4 if name == "live-rss" else 5
                        start = time.monotonic()
                        while len(diagnostics.read_text().splitlines()) < count:
                            if time.monotonic() - start > 12:
                                raise RuntimeError(f"{name}: no budget change")
                            time.sleep(.04)
                        event = json.loads(diagnostics.read_text().splitlines()[count-1])
                        if (event["Name"] != "Amber" or event["Problem"] or event["After"] != event["Before"]+1
                                or event["MaxResidentBytes"] != 96 << 20
                                or event["MaxMemoryBytes"] != (1792 if count == 4 else 1664) << 20):
                            raise RuntimeError(f"{name}: {event}")
                        with (out / "reload.jsonl").open("a") as report:
                            report.write(json.dumps(event)+"\n")
                    time.sleep(.45)
                    capture(name)
                # Fixed private 1280x800 display. Select Amber in Studio,
                # discard a temporary edit, then commit two limits together.
                key(0xffe3, 1)  # Ctrl+Enter starts on the selected worker
                tap(0xff0d)
                key(0xffe3, 0)
                tap(0xff09)  # Tab to Amber
                tap(0xff0d)
                click(1228, 393)
                capture("panel-draft")
                click(1094, 484)
                capture("panel-reset")
                click(1082, 135)
                click(1228, 393)
                click(1254, 447)
                for i, step in enumerate(("panel-apply", "panel-rebuild"), 6):
                    click(1190, 484)
                    start = time.monotonic()
                    while len(diagnostics.read_text().splitlines()) < i:
                        if time.monotonic() - start > 8:
                            subprocess.run(["import", "-window", "root", out / "panel-failed.png"], check=True)
                            raise RuntimeError(f"{step}: missing response")
                        time.sleep(.04)
                    event = json.loads(diagnostics.read_text().splitlines()[i-1])
                    if (event["Name"] != "Amber" or event["Problem"] or event["After"] != event["Before"]+1
                            or event["MaxResidentBytes"] != 64 << 20 or event["MaxMemoryBytes"] != 1792 << 20
                            or event["Generation"] != i - 3):
                        raise RuntimeError(f"{step}: {event}")
                    with (out / "reload.jsonl").open("a") as report:
                        report.write(json.dumps(event)+"\n")
                    time.sleep(.25)
                    capture(step)
                (game / "budgets.go").write_text(live.budget_source(64, 96, 1536, 1792))
                time.sleep(2)
                capture("raised")
                tap(ord("m"))
                time.sleep(.4)
                capture("allocated")
                tap(0xff1b)
                time.sleep(.6)
                capture("stopped")
                return
            key(ord("d"), 1)
            key(0x20, 1)
            time.sleep(.55)
            key(0x20, 0)
            key(ord("d"), 0)
            capture("input")
            src.write_text(code + "\ninvalid\n")
            time.sleep(1.1)
            capture("broken")
            src.write_text(code.replace("0x68c6cc", "0xbb90db"))
            time.sleep(1.5)
            capture("rebuilt")
            tap(0xff1b)
            time.sleep(.6)
            capture("stopped")
        finally:
            if app.poll() is None:
                app.terminate()
                app.wait(timeout=12)
            x.XCloseDisplay(display)


def companions(out):
    # Check the keyboard selection before the first pointer selection.
    # Compare to the running frame so themes can change their colours.
    def panel(name):
        pixels = subprocess.check_output([
            "magick", out/(name+".png"), "-format",
            "%[hex:p{1199,107}] %[hex:p{1199,135}] %[hex:p{1248,482}]", "info:"
        ], text=True)
        return pixels.split()
    initial, draft, reset = panel("running"), panel("panel-draft"), panel("panel-reset")
    if (initial[0] == initial[1] or draft[:2] != initial[:2][::-1]
            or reset[:2] != draft[:2] or draft[2] == reset[2]):
        raise RuntimeError("worker selection or uncommitted limits did not paint")
    # Exclude the status swatches. Check the play area after each hotkey.
    observations = {}
    for name in ("running", "compile-error", "restore-error", "swapped", "crash", "resumed", "over", "restarted", "live-rss", "live-allocation", "live-vm", "panel-draft", "panel-reset", "panel-apply", "panel-rebuild", "raised", "allocated", "stopped"):
        positions = {}
        for bird, color in (("teal", "41e1c8"), ("amber", "ffba3f"), ("player", "ff613e")):
            bounds = subprocess.check_output([
                "magick", out/(name+".png"), "-quiet", "-crop", "790x600+220+160",
                "-alpha", "on", "-fill", "none", "+opaque", "#"+color, "-format", "%@", "info:"
            ], text=True)
            width, height, x, y = map(int, re.findall(r"\d+", bounds))
            visible = name != "stopped" and (name, bird) not in (("crash","teal"), ("over","amber"))
            if bool(width and height) != visible:
                raise RuntimeError(f"unexpected {bird} visibility in {name}")
            if visible:
                positions[bird] = [x, y]
        observations[name] = positions
    initial = observations["running"]["player"][0]
    if observations["crash"]["player"][0] <= initial or observations["raised"]["player"][0] != initial:
        raise RuntimeError("unexpected flight input or budget rebuild")
    (out/"positions.json").write_text(json.dumps(observations, indent=2)+"\n")


def crossing(app, tmp, out, tap, capture):
    history = {}

    def processes():
        for child in live_check.children(app.pid):
            try:
                if live_check.virtual_limit(child) == 2048:
                    pids = live_check.children(child)
                    if len(pids) == 2 and all(live_check.virtual_limit(p) == 1536 for p in pids):
                        return child, pids
            except (ProcessLookupError, ValueError):
                continue
        return None, set()

    def stage(name, previous=None):
        deadline = time.monotonic() + 20
        while True:
            preview, pids = processes()
            if pids and (previous is None or len(previous & pids) == 1):
                break
            if time.monotonic() > deadline:
                raise RuntimeError(f"missing worker replacement at {name}")
            time.sleep(.05)
        if history and preview != history["running"]["preview"]:
            raise RuntimeError("preview was replaced")
        time.sleep(.25)
        capture(name)
        history[name] = dict(preview=preview, workers=sorted(pids))
        return pids

    tap(0x20)
    original = stage("running")
    forest = tmp / "forest/main.go"
    forest.write_text(forest.read_text().replace("density = 225", "density = 0"))
    cleared = stage("bridge", original)
    scout = tmp / "scout/main.go"
    scout.write_text(scout.read_text().replace("marshCost = 12", "marshCost = 1"))
    final = stage("shortcut", cleared)
    if final & original:
        raise RuntimeError("expected a different replacement for each save")
    tap(ord("n"))
    capture("reroll")
    tap(0xff1b)
    time.sleep(.6)
    capture("stopped")
    if any(Path(f"/proc/{pid}").exists() for pid in final | {history["running"]["preview"]}):
        raise RuntimeError("surviving preview after Stop")
    (out / "processes.json").write_text(json.dumps(history, indent=2)+"\n")


def run(out, root, plugins=False, trails=False):
    out.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOWORK=str(root / "go.work"), CGO_ENABLED="0", GOFLAGS="-buildvcs=false",
               GOPROXY="off", GOENV="off", GOD3_GFX_BACKEND="vulkan", XDG_SESSION_TYPE="x11")
    for name in ("WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DISPLAY", "DBUS_SESSION_BUS_ADDRESS"):
        env.pop(name, None)
    with tempfile.TemporaryDirectory() as tmp:
        if trails:
            binary, project, game = expedition.prepare(root, Path(tmp), env)
        else:
            binary, project, game = live.prepare(root, Path(tmp), env, plugins, ceilings=CEILINGS)
        env.update(HOME=tmp, XDG_CONFIG_HOME=tmp, XDG_CACHE_HOME=tmp,
                   GOPATH=subprocess.check_output(["go","env","GOPATH"],env=env,text=True).strip())
        child = "from preview_window import window, Path, sys; window(*map(Path, sys.argv[1:]))"
        subprocess.run(["xvfb-run", "-a", "-s", "-screen 0 1280x800x24 -nolisten tcp",
                        sys.executable, "-B", "-c", child, binary, out, project, game],
                       cwd=Path(__file__).parent, env=env, check=True)
    if trails:
        scenes = set()
        for name in ("running", "bridge", "shortcut", "reroll", "stopped"):
            pixels = subprocess.check_output(["magick", out/(name+".png"), "-crop", "750x480+240+135",
                                              "-depth", "8", "rgb:-"])
            if (bytes.fromhex("e74738") in pixels) != (name != "stopped"):
                raise RuntimeError(f"unexpected courier visibility at {name}")
            scenes.add(pixels)
        if len(scenes) != 5:
            raise RuntimeError("expected five distinct viewport states")
        return
    if plugins:
        return companions(out)
    for name, color in [("running", "68C6CC"), ("input", "68C6CC"), ("broken", "68C6CC"), ("rebuilt", "BB90DB")]:
        pixel = subprocess.check_output(["magick", out / (name + ".png"), "-format", "%[hex:p{550,100}]", "info:"], text=True)
        if not pixel.upper().startswith(color):
            raise RuntimeError(f"{name}: expected {color} found {pixel}")

    positions = {}
    for name in ("running","input","broken","rebuilt","stopped"):
        bounds = subprocess.check_output([
            "magick", out / (name + ".png"), "-quiet", "-crop", "790x690+220+60",
            "-alpha", "on", "-fill", "none", "+opaque", "#ff613e", "-format", "%@", "info:"
        ], text=True)
        w, h, x, y = map(int, re.findall(r"\d+", bounds))
        if name == "stopped":
            if w or h:
                raise RuntimeError("bird still visible after Stop")
        elif not w or not h:
            raise RuntimeError("missing bird in " + name)
        else:
            positions[name] = [x, y]
    if positions["input"][0] <= positions["running"][0] or positions["input"][1] >= positions["running"][1]:
        raise RuntimeError("keyboard movement did not reach game")
    if positions["broken"][0] != positions["input"][0] or positions["rebuilt"][0] != positions["running"][0]:
        raise RuntimeError("unexpected restart across failed or successful rebuild")
    (out / "positions.json").write_text(json.dumps(positions, indent=2) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--root", type=Path, default=integrate.ROOT / "integrated")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--expedition", action="store_true", help="test Pine Crossing in Studio")
    mode.add_argument("--plugins", action="store_true", help="test the companion budget demo")
    args = parser.parse_args()
    run(args.out.resolve(), args.root.resolve(), args.plugins, args.expedition)
