"""Exercise Waterworks fields on a private X11 display with a private clipboard."""
import argparse
import ctypes as c
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

import integrate


def focus_editor(display, x):
    # Xvfb has no window manager to give the clipboard owner keyboard focus.
    # The full-screen editor is the only mapped client at the centre.
    screen = c.c_ulong(x.XDefaultRootWindow(display))
    root, win, mask = c.c_ulong(), c.c_ulong(), c.c_uint()
    coords = [c.c_int() for _ in range(4)]
    if not x.XQueryPointer(display, screen, c.byref(root), c.byref(win),
                           *(c.byref(v) for v in coords), c.byref(mask)) or not win.value:
        return False
    name = c.c_char_p()
    if not x.XFetchName(display, win, c.byref(name)):
        return False
    try:
        if b"Waterworks" not in (name.value or b""):
            return False
        x.XSetInputFocus(display, win, 2, c.c_ulong(0))
        x.XSync(display, 0)
        return True
    finally:
        x.XFree(name)


def exercise(binary, out):
    x = c.CDLL("libX11.so.6")
    x.XOpenDisplay.restype = c.c_void_p
    display = c.c_void_p(x.XOpenDisplay(None))
    if not display:
        raise RuntimeError("Xvfb unavailable")
    try:
        for suffix in ("SchemaWindow", "BidiWindow", "NativeClipboard"):
            name = "TestInspector" + suffix
            path = out / (suffix + ".log")
            with path.open("xb") as stream:
                app = subprocess.Popen([binary, "-test.v", "-test.run=^" + name + "$", "-test.timeout=90s"],
                                       stdout=stream, stderr=stream)
                try:
                    if suffix == "NativeClipboard":
                        deadline = time.monotonic() + 18
                        while app.poll() is None and time.monotonic() < deadline:
                            if focus_editor(display, x):
                                break
                            time.sleep(.05)
                    if app.wait(timeout=95) or "--- PASS: " + name not in path.read_text():
                        raise RuntimeError(path.read_text()[-1200:])
                    print(name, "passed", flush=True)
                finally:
                    if app.poll() is None:
                        app.kill()
                        app.wait()
    finally:
        x.XCloseDisplay(display)


def run(root, out):
    out.mkdir(parents=True, exist_ok=False)
    work = root / "consumers"
    game = work / "waterworks/cmd/editor"
    env = dict(os.environ, GOWORK=str(work / "go.work"), CGO_ENABLED="0", GOFLAGS="-buildvcs=false",
               GOPROXY="off", GOENV="off", XDG_SESSION_TYPE="x11", GOD3_GFX_BACKEND="vulkan",
               GOGPU_GRAPHICS_API="vulkan", GOD3_TEST_SCHEMA_WINDOW="1", GOD3_TEST_BIDI_WINDOW="1",
               GOD3_TEST_NATIVE_CLIPBOARD="1", GOD3_SCHEMA_CAPTURE_DIR=str(out), GOD3_BIDI_CAPTURE_DIR=str(out))
    for key in ("WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DISPLAY", "DBUS_SESSION_BUS_ADDRESS"):
        env.pop(key, None)
    with tempfile.TemporaryDirectory() as tmp:
        binary = Path(tmp) / "fields"
        subprocess.run(["go", "test", "-c", "-tags", "dev", "-o", binary, "."], cwd=game, env=env, check=True)
        env.update(HOME=tmp, XDG_CONFIG_HOME=tmp, XDG_CACHE_HOME=tmp)
        child = "import sys; sys.path.insert(0, sys.argv[1]); from fields_window import exercise, Path; exercise(*map(Path, sys.argv[2:]))"
        subprocess.run(["xvfb-run", "-a", "-s", "-screen 0 1440x900x24 -dpi 96 -nolisten tcp",
                        sys.executable, "-B", "-c", child, Path(__file__).resolve().parent, binary, out],
                       cwd=game, env=env, check=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--root", type=Path, default=integrate.ROOT / "integrated")
    args = parser.parse_args()
    run(args.root.resolve(), args.out.resolve())
