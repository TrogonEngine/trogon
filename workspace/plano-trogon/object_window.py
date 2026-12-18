"""Check Studio's keyboard selection against its AT-SPI cache on a private display."""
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


def exercise(binary, project, out):
    import dbus

    os.environ["AT_SPI_BUS_ADDRESS"] = os.environ["DBUS_SESSION_BUS_ADDRESS"]
    bus = dbus.SessionBus()
    x = c.CDLL("libX11.so.6")
    xt = c.CDLL("libXtst.so.6")
    x.XOpenDisplay.restype = c.c_void_p
    display = c.c_void_p(x.XOpenDisplay(os.environ["DISPLAY"].encode()))
    if not display:
        raise RuntimeError("private display unavailable")
    registry = subprocess.Popen(["/usr/libexec/at-spi2-registryd"])
    report = []

    def wait(probe, description):
        deadline = time.monotonic()+30
        while True:
            result = probe()
            if result:
                return result
            if time.monotonic() >= deadline or registry.poll() is not None:
                raise RuntimeError("timeout waiting for "+description)
            time.sleep(.1)

    def tap(*symbols):
        for down, keys in ((1, symbols), (0, reversed(symbols))):
            for symbol in keys:
                code = x.XKeysymToKeycode(display, symbol)
                if not code or not xt.XTestFakeKeyEvent(display, code, down, c.c_ulong(0)):
                    raise RuntimeError("XTest key failed")
                x.XSync(display, 0)
                time.sleep(.1)

    def tree():
        entries = cache.GetItems(dbus_interface="org.a11y.atspi.Cache")
        if "PRIVATE" in str(entries):
            raise RuntimeError("private widget data in cache")
        return [dict(path=str(it[0][1]), parent=str(it[2][1]), name=str(it[6]), position=str(it[8]),
                     focus=bool(it[9][0] & (1 << 12)), selected=bool(it[9][0] & (1 << 23)))
                for it in entries if "/obj_" in it[0][1]]

    def expect(step, name, count, index):
        def check():
            rows = tree()
            if len(rows) != count or rows[index]["name"] != name:
                return None
            if [i for i, v in enumerate(rows) if v["focus"]] == [index] and rows[index]["selected"]:
                return rows
        rows = wait(check, step)
        report.append(dict(step=step, rows=rows))
        (out / "steps.json").write_text(json.dumps(report, indent=2)+"\n")
        subprocess.run(["import", "-window", "root", out / (step+".png")], check=True)
        return rows

    app = None
    try:
        name = "org.a11y.atspi.Registry"
        wait(lambda: bus.name_has_owner(name), "registry")
        desktop = bus.get_object(name, "/org/a11y/atspi/accessible/root", introspect=False)
        log = out / "studio.log"
        with log.open("xb") as stream:
            app = subprocess.Popen([binary, "-project", project, "-atspi"], stdout=stream, stderr=stream)
        apps = wait(lambda: desktop.GetChildren(dbus_interface="org.a11y.atspi.Accessible"), "registration")
        cache = bus.get_object(apps[0][0], "/org/a11y/atspi/cache", introspect=False)
        wait(lambda: len(tree()) == 2, "initial marker")
        ctrl, shift, enter, down, delete, esc = 0xffe3, 0xffe1, 0xff0d, 0xff54, 0xffff, 0xff1b
        tap(ctrl, ord("n"))
        wait(lambda: len(tree()) == 3, "second marker")
        tap(ctrl, shift, enter)
        added = expect("added", "Marker 2", 3, 2)
        tap(down)
        expect("wrapped", "Marker", 3, 1)
        tap(delete)
        remaining = expect("neighbor", "Marker 2", 2, 1)
        if added[2]["path"] != remaining[1]["path"]:
            raise RuntimeError("scene identity changed")
        tap(esc)
        tap(ord("u"))
        wait(lambda: len(tree()) == 4, "canvas")
        tap(ctrl, shift, enter)
        wait(lambda: any(row["focus"] for row in tree()), "canvas focus")
        for _ in range(4):
            if tree()[1]["focus"]:
                break
            tap(down)
        before = expect("first", "Button", 4, 1)
        tap(shift, down)
        after = expect("reordered", "Button", 4, 2)
        if before[1]["path"] != after[2]["path"] or before[2]["path"] != after[1]["path"]:
            raise RuntimeError("canvas identity changed")
        tap(delete)
        expect("field", "TextField", 3, 2)
        print("Scene and canvas focus passed", flush=True)
    finally:
        for proc in (app, registry):
            if proc and proc.poll() is None:
                proc.terminate()
                proc.wait(timeout=12)
        x.XCloseDisplay(display)


def run(root, out):
    out.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOWORK=str(root / "go.work"), CGO_ENABLED="0", GOFLAGS="-buildvcs=false",
               GOPROXY="off", GOENV="off", GOD3_GFX_BACKEND="vulkan", XDG_SESSION_TYPE="x11")
    for key in ("DISPLAY", "WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DBUS_SESSION_BUS_ADDRESS", "AT_SPI_BUS_ADDRESS"):
        env.pop(key, None)
    with tempfile.TemporaryDirectory() as tmp:
        binary, project = Path(tmp)/"editor", Path(tmp)/"project"
        shutil.copytree(root / "editor-src/examples/minimal", project)
        (project / "screens/hud.screen").write_text('''Column {
 Button { text: "Equal" }
 Button { text: "Equal" }
 TextField { kind: password; placeholder: "PRIVATE hint"; value: "PRIVATE data" }
}
''')
        subprocess.run(["go", "build", "-o", binary, "./editor-src/cmd/editor"], cwd=root, env=env, check=True)
        env.update(HOME=tmp, XDG_CONFIG_HOME=tmp, XDG_CACHE_HOME=tmp, XDG_RUNTIME_DIR=tmp)
        child = "from object_window import exercise, Path, sys; exercise(*map(Path,sys.argv[1:]))"
        subprocess.run(["dbus-run-session", "--", "xvfb-run", "-a", "-s", "-screen 0 1280x800x24 -nolisten tcp",
                        sys.executable, "-B", "-c", child, binary, project, out],
                       cwd=Path(__file__).parent, env=env, check=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--root", type=Path, default=integrate.ROOT / "integrated")
    args = parser.parse_args()
    run(args.root.resolve(), args.out.resolve())
