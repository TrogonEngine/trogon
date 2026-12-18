"""Reopen Studio across disposable X displays and check panel drag persistence."""
import argparse
import ctypes as c
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time

import integrate


def exercise(binary, project, out, scale):
    x = c.CDLL("libX11.so.6")
    xt = c.CDLL("libXtst.so.6")
    x.XOpenDisplay.restype = c.c_void_p
    display = c.c_void_p(x.XOpenDisplay(os.environ["DISPLAY"].encode()))
    if not display:
        raise RuntimeError("private display unavailable")
    subprocess.run(["xrdb", "-nocpp", "-merge"], input=f"Xft.dpi: {96*scale:g}\n", text=True, check=True)
    path = Path(os.environ["XDG_CONFIG_HOME"]) / "Trogon/Studio/settings.json"
    tag = str(int(scale*100))
    log = out / (tag + ".log")

    def send(event, *args):
        if app.poll() is not None or not event(display, *args, c.c_ulong(0)):
            raise RuntimeError("Studio stopped or XTest input failed")
        x.XSync(display, 0)
        time.sleep(.17)

    def point(px, py):
        send(xt.XTestFakeMotionEvent, 0, round(px*scale), round(py*scale))

    def drag(start, end, cancel=False):
        point(*start)
        send(xt.XTestFakeButtonEvent, 1, 1)
        point(*end)
        if cancel:
            key = x.XKeysymToKeycode(display, 0xff1b)
            send(xt.XTestFakeKeyEvent, key, 1)
            send(xt.XTestFakeKeyEvent, key, 0)
        send(xt.XTestFakeButtonEvent, 1, 0)

    def expect(left, hierarchy, inspector):
        # XSync only waits for the X server. Studio may still be drawing
        # the previous frame when the release reaches its event queue.
        deadline = time.monotonic()+5
        while True:
            actual = None
            if path.exists():
                data = json.loads(path.read_text())
                actual = [data[k] for k in ("inspector_left", "hierarchy_width", "inspector_width")]
            if actual == [left, hierarchy, inspector]:
                return actual
            if app.poll() is not None or time.monotonic() >= deadline:
                raise ValueError((tag, actual, left, hierarchy, inspector))
            time.sleep(.05)

    def capture(name):
        time.sleep(.3)
        subprocess.run(["import", "-window", "root", out / (tag+"-"+name+".png")], check=True)

    with log.open("xb") as stream:
        app = subprocess.Popen([binary, "-project", project], stdout=stream, stderr=stream)
        try:
            deadline = time.monotonic()+30
            while "window: started" not in log.read_text():
                if app.poll() is not None or time.monotonic() > deadline:
                    raise RuntimeError(f"Studio failed to start, see {log}")
                time.sleep(.2)
            if f"scale={scale:g}" not in log.read_text().split():
                raise RuntimeError(f"unexpected display scale, see {log}")
            time.sleep(1.4)
            capture("open")
            if scale == 2:
                drag((213, 300), (300, 300))
                expect(False, 300, 0)
                drag((42, 66), (1120, 340))
                result = expect(True, 300, 0)
            elif scale == 1.5:
                expect(True, 300, 0)
                drag((980, 300), (940, 300), cancel=True)
                expect(True, 300, 0)
                drag((256, 300), (330, 300))
                result = expect(True, 300, 330)
            else:
                expect(True, 300, 330)
                drag((1120, 66), (100, 300))
                expect(False, 300, 330)
                drag((949, 300), (929, 300))
                result = expect(False, 300, 350)
            capture("edited")
            (out / (tag+".json")).write_text(json.dumps(dict(scale=scale, layout=result))+"\n")
        finally:
            if app.poll() is None:
                app.terminate()
                app.wait(timeout=12)
            x.XCloseDisplay(display)


def run(root, out):
    out.mkdir(exist_ok=False, parents=True)
    env = dict(os.environ, GOWORK=str(root / "go.work"), CGO_ENABLED="0", GOFLAGS="-buildvcs=false",
               GOPROXY="off", GOENV="off", GOD3_GFX_BACKEND="vulkan", XDG_SESSION_TYPE="x11")
    for name in ("WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DISPLAY", "DBUS_SESSION_BUS_ADDRESS",
                 "GDK_SCALE", "QT_SCALE_FACTOR", "GDK_DPI_SCALE"):
        env.pop(name, None)
    with tempfile.TemporaryDirectory() as tmp:
        binary, project = Path(tmp)/"editor", Path(tmp)/"project"
        shutil.copytree(root / "editor-src/examples/minimal", project)
        subprocess.run(["go", "build", "-o", binary, "./editor-src/cmd/editor"], cwd=root, env=env, check=True)
        env.update(HOME=tmp, XDG_CONFIG_HOME=tmp, XDG_CACHE_HOME=tmp, XDG_RUNTIME_DIR=tmp)
        child = "from dock_window import exercise, Path, sys; exercise(*map(Path,sys.argv[1:4]),float(sys.argv[4]))"
        for scale in (2, 1.5, 1):
            width, height = int(1280*scale), int(800*scale)
            server = f"-screen 0 {width}x{height}x24 -dpi {int(96*scale)} -nolisten tcp"
            subprocess.run(["xvfb-run", "-a", "-s", server, sys.executable, "-B", "-c", child,
                            binary, project, out, str(scale)], cwd=Path(__file__).parent, env=env, check=True)
            print(f"Studio at {scale*100:g}% passed", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--root", type=Path, default=integrate.ROOT / "integrated")
    args = parser.parse_args()
    run(args.root.resolve(), args.out.resolve())
