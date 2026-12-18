"""Use physical XTest events and document snapshots to check Studio fields."""
import argparse
import ctypes as c
import json
import os
from pathlib import Path
import subprocess
import sys
import time

import integrate
import viewport_window


def exercise(binary, out, project):
    x, xt = c.CDLL("libX11.so.6"), c.CDLL("libXtst.so.6")
    x.XOpenDisplay.restype = c.c_void_p
    display = c.c_void_p(x.XOpenDisplay(os.environ["DISPLAY"].encode()))
    if not display:
        raise RuntimeError("Xvfb unavailable")
    subprocess.run(["xrdb", "-nocpp", "-merge"], input="Xft.dpi: 144\n", text=True, check=True)
    log = out / "inspector.log"
    steps = {}

    def send(event, *args):
        if not event(display, *args, c.c_ulong(0)):
            raise RuntimeError("XTest failed")
        x.XSync(display, 0)

    def key(symbol, ctrl=False):
        def edge(k, pressed):
            send(xt.XTestFakeKeyEvent, x.XKeysymToKeycode(display, k), pressed)
        if ctrl:
            edge(0xffe3, 1)
        edge(symbol, 1)
        edge(symbol, 0)
        if ctrl:
            edge(0xffe3, 0)

    def button(down):
        send(xt.XTestFakeButtonEvent, 1, int(down))

    def move(pos):
        send(xt.XTestFakeMotionEvent, 0, *pos)

    def check(name, predicate, capture=False):
        deadline = time.monotonic() + 9
        previous = next(reversed(steps.values()))["at"] if steps else 0
        state = None
        while time.monotonic() < deadline and app.poll() is None:
            lines = log.read_text().splitlines()
            rows = [line[7:] for line in lines if line.startswith("FIELDS ") and line.endswith("}")]
            if rows:
                state = json.loads(rows[-1])
                if state["at"] > previous and predicate(state):
                    if not any(int(line.split()[1]) >= state["at"] for line in lines if line.startswith("PRESENT ")):
                        time.sleep(.03)
                        continue
                    if capture:
                        subprocess.run(["import", "-window", "root", out / (name+".png")], check=True)
                    steps[name] = state
                    return state
            time.sleep(.03)
        raise RuntimeError(f"{name}: last paint {state}")

    with log.open("xb") as stream:
        app = subprocess.Popen([binary, "-test.v", "-test.run=^TestViewportWindow$"], stdout=stream, stderr=stream)
        try:
            before = check("initial", lambda s: s["scale"] == 1.5 and "component/open" in s["controls"])
            key(ord("i"), True)
            controls = check("fields", lambda s: "source/mint.material" in s["controls"], True)["controls"]

            def clean(s):
                return s["scene"] == before["scene"] and not s["drag"]

            def start(name):
                move(controls[name])
                button(True)

            px, py = controls["component/Position X"]
            start("component/Position X")
            move((px-150, py))
            check("preview", lambda s: s["drag"] and s["position"][0] == -1 and s["scene"] == before["scene"], True)
            key(0xff1b)
            button(False)
            check("escape", lambda s: clean(s) and s["position"][0] == 0)
            start("component/Position X")
            move((px-150, py))
            button(False)
            check("moved", lambda s: not s["drag"] and s["position"][0] == -1 and s["scene"] != before["scene"])
            key(ord("z"), True)
            check("undo", clean)

            start("component/Colour")
            button(False)
            check("typing", lambda s: s["drag"] and "Type" in s["status"])
            for ch in "ff8000":
                key(ord(ch))
            check("orange", lambda s: s["drag"] and s["scene"] == before["scene"] and s["colour"][2] == 0, True)
            key(0xff0d)
            check("applied", lambda s: not s["drag"] and s["scene"] != before["scene"] and s["colour"][2] == 0)
            start("undo")
            button(False)
            check("toolbar", clean)

            start("source/mint.material")
            move(controls["component/Mesh"])
            button(False)
            check("rejected", lambda s: clean(s) and "needs" in s["status"])
            start("source/mint.material")
            move(controls["component/Material"])
            check("hover", lambda s: s["drag"] and s["scene"] == before["scene"], True)
            button(False)
            check("assigned", lambda s: not s["drag"] and s["material"] != before["material"] and s["scene"] != before["scene"], True)
            key(ord("z"), True)
            check("restored", clean)
            (project/"stop").touch()
            if app.wait(timeout=12) != 0:
                raise RuntimeError("Studio shutdown")
            (out/"steps.json").write_text(json.dumps(steps, indent=2)+"\n")
            print("Passed", len(steps), "field observations")
        finally:
            if app.poll() is None:
                app.terminate()
                app.wait(timeout=12)
            x.XCloseDisplay(display)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--root", type=Path, default=integrate.ROOT / "integrated")
    args = parser.parse_args()
    viewport_window.run(args.root.resolve(), args.out.resolve(), gap=True, inspector=True)
