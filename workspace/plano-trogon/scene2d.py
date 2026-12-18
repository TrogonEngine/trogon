"""Compare the headless sample's blue-tile drag with a dedicated Xvfb window."""
import argparse
import ctypes as c
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

from PIL import Image

import integrate


def window(binary, out):
    # This child is only started by xvfb-run. Address that new server explicitly.
    x = c.CDLL("libX11.so.6")
    xt = c.CDLL("libXtst.so.6")
    x.XOpenDisplay.restype = c.c_void_p
    display = c.c_void_p(x.XOpenDisplay(os.environ["DISPLAY"].encode()))
    if not display:
        raise RuntimeError("private display unavailable")
    def send(event, *args):
        if not event(display, *args, c.c_ulong(0)):
            raise RuntimeError("XTest input failed")
        x.XSync(display, 0)
        time.sleep(.12)
    def capture(name, predicate):
        deadline = time.monotonic()+12
        while True:
            subprocess.run(["import", "-window", "root", str(out / name)], check=True)
            with Image.open(out / name) as frame:
                rgb = frame.convert("RGB")
            if predicate(rgb):
                return rgb
            if app.poll() is not None or time.monotonic() > deadline:
                raise RuntimeError(f"{name}: expected sprite was not presented")
            time.sleep(.15)
    with (out / "window.log").open("xb") as log:
        app = subprocess.Popen([binary, "-integer", "-3d", "-seconds", "18"], stdout=log, stderr=log)
        try:
            first = capture("window-start.png", lambda img: img.getpixel((155,365)) == (40,90,220))
            # Sample camera scale is 20 here and 2 in the 96x64 headless test.
            send(xt.XTestFakeMotionEvent, 0, 155, 365)
            send(xt.XTestFakeButtonEvent, 1, 1)
            send(xt.XTestFakeMotionEvent, 0, 185, 375)
            send(xt.XTestFakeMotionEvent, 0, 235, 425)
            send(xt.XTestFakeButtonEvent, 1, 0)
            send(xt.XTestFakeMotionEvent, 0, 0, 0)
            last = capture("window-drag.png", lambda img: img.getpixel((230,310)) == (40,90,220))
            if app.wait(timeout=25):
                raise RuntimeError("sample did not exit cleanly")
        finally:
            if app.poll() is None:
                app.terminate()
                app.wait()
            x.XCloseDisplay(display)
    # Check every sprite pixel against the corresponding headless sample.
    # Only the sprites are invariant under the different 3D viewport sizes.
    palette = {(40,44,52), (220,50,47), (60,180,75), (40,90,220), (250,200,30)}
    results = {}
    for phase, img in (("integer",first), ("drag",last)):
        with Image.open(out / (phase+".png")) as saved:
            ref = saved.convert("RGB")
        count = errors = 0
        for y in range(480):
            for col in range(800):
                want = ref.getpixel((8+col//10,8+y//10))
                got = img.getpixel((col,y))
                if want in palette or got in palette:
                    count += 1
                    errors += got != want
        if count == 0 or errors:
            raise ValueError(f"{phase}: {errors} sprite differences over {count} pixels")
        results[phase] = count
    return results


def run(out):
    root = integrate.ROOT / "integrated"
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    signature = integrate.verify(root, info)
    out.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOWORK=str(root / "go.work"), CGO_ENABLED="0", GOFLAGS="-buildvcs=false",
               GOPROXY="off", GONOPROXY="none", GOENV="off", TROGON_SCENE2D_OUT=str(out),
               GOD3_GFX_BACKEND="vulkan", XDG_SESSION_TYPE="x11")
    for key in ("WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DISPLAY"):
        env.pop(key, None)
    with tempfile.TemporaryDirectory() as tmp:
        binary = str(Path(tmp) / "scene2d")
        with (out / "headless.log").open("xb") as log:
            subprocess.run(["go", "test", "-count=1", "-v", "./render/scene2d", "-run",
                            "^Test(Fit|HitAndOrder|Sample)$"], cwd=root, env=env, stdout=log,
                           stderr=log, check=True)
        subprocess.run(["go", "build", "-o", binary, "./render/cmd/scene2d"], cwd=root, env=env, check=True)
        child = "from scene2d import window, Path, json, sys; print(json.dumps(window(sys.argv[1],Path(sys.argv[2]))))"
        data = subprocess.check_output(["xvfb-run", "-a", "-s", "-screen 0 800x480x24 -nolisten tcp",
                                        sys.executable, "-B", "-c", child, binary, str(out)],
                                       cwd=Path(__file__).parent, env=env, text=True)
    report = dict(selection=signature, matched_pixels=json.loads(data), backend="Vulkan", display="Xvfb")
    (out / "comparison.json").write_text(json.dumps(report, indent=2)+"\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    run(parser.parse_args().out.resolve())
