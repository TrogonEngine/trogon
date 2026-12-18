"""Exercise committed text, shortcut isolation and undo on a disposable X11 display."""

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


def play(root, out):
    if os.environ.get("TROGON_XKB_FIXTURE") != str(root) or os.environ.get(
        "HOME"
    ) != str(root):
        raise RuntimeError("only run inside a private Xvfb session")
    x, xt = c.CDLL("libX11.so.6"), c.CDLL("libXtst.so.6")
    x.XOpenDisplay.restype = c.c_void_p
    display = c.c_void_p(x.XOpenDisplay(os.environ["DISPLAY"].encode()))
    if not display:
        raise RuntimeError("no test display")
    project = root / "character"
    path = project / "mesh.character"
    scene = project / "level.scene"
    initial = scene.read_bytes()
    original = json.loads(path.read_text())
    log = out / "window.log"
    report = dict(
        display="private Xvfb",
        backend="X11",
        input="XKB dead acute, no IME daemon",
        layouts=[],
        cases=[],
    )

    def layout(variant):
        subprocess.run(["setxkbmap", "-layout", "us", "-variant", variant], check=True)
        report["layouts"].append(
            subprocess.check_output(["setxkbmap", "-query"], text=True)
        )
        time.sleep(0.5)

    def key(symbol, down):
        code = x.XKeysymToKeycode(display, symbol)
        if not code or not xt.XTestFakeKeyEvent(display, code, down, c.c_ulong(0)):
            raise RuntimeError(f"missing key {symbol:x}")
        x.XSync(display, 0)
        time.sleep(0.10)

    def press(symbol, ctrl=False):
        if ctrl:
            key(0xFFE3, 1)
        if isinstance(symbol, str):
            symbol = ord(symbol)
        key(symbol, 1)
        key(symbol, 0)
        if ctrl:
            key(0xFFE3, 0)

    def submit(test, keys, expected, cancel=False):
        press(0xFF0D)
        time.sleep(0.4)
        for symbol in keys:
            press(symbol)
        time.sleep(0.3)
        subprocess.run(["import", "-window", "root", out / (test + ".png")], check=True)
        press(0xFF1B if cancel else 0xFF0D)
        time.sleep(0.5)
        press("s", True)
        time.sleep(0.4)
        saved = json.loads(path.read_text())
        actual = saved["lines"][0]["text"]
        shutil.copyfile(path, out / (test + ".character"))
        saved["lines"][0]["text"] = original["lines"][0]["text"]
        if saved != original or scene.read_bytes() != initial:
            raise ValueError("unrelated edits during " + test)
        if not cancel:
            press("z", True)
            press("s", True)
            time.sleep(0.4)
        restored = json.loads(path.read_text()) == original
        report["cases"].append(
            dict(
                test=test,
                expected=expected,
                actual=actual,
                restored=restored,
                capture=test + ".png",
                passed=expected == actual and restored,
            )
        )
        if not restored:
            raise ValueError("undo or cancellation failed")

    layout("")
    with log.open("wb") as stream:
        app = subprocess.Popen(
            [
                root / "editor",
                "-project",
                project,
                "-scene",
                "level.scene",
                "-character",
                "mesh.character",
            ],
            stdout=stream,
            stderr=stream,
        )
        try:
            deadline = time.monotonic() + 25
            while "window: started" not in log.read_text():
                if app.poll() is not None or time.monotonic() > deadline:
                    raise RuntimeError("Studio failed to start")
                time.sleep(0.2)
            time.sleep(2)
            press("c")
            time.sleep(1)
            submit("plain", "cafe", "cafe")
            layout("intl")
            # Open a fresh lookup connection after changing the key map.
            updated = c.c_void_p(x.XOpenDisplay(os.environ["DISPLAY"].encode()))
            if not updated:
                raise RuntimeError("could not reload XKB map")
            x.XCloseDisplay(display)
            display = updated
            submit("accent", ["c", "a", "f", 0xFE51, "e"], "café")
            submit("cancel", [0xFE51, "e"], original["lines"][0]["text"], True)
            press("c")
            press("n", True)
            press("s", True)
            time.sleep(0.5)
            report["shortcut_back"] = (
                len(json.loads(scene.read_text())["entities"])
                == len(json.loads(initial)["entities"]) + 1
            )
            (out / "observed.json").write_text(
                json.dumps(report, ensure_ascii=False, indent=2) + "\n"
            )
        finally:
            if app.poll() is None:
                app.terminate()
                app.wait(timeout=12)
            x.XCloseDisplay(display)


def run(out):
    out.mkdir(parents=True, exist_ok=False)
    src = integrate.ROOT / "integrated"
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    selection = integrate.verify(src, info)
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        shutil.copytree(src / "editor-src/character/testdata", root / "character")
        env = dict(
            os.environ,
            GOWORK=str(src / "go.work"),
            GOENV="off",
            CGO_ENABLED="0",
            GOPROXY="off",
            GOFLAGS="-buildvcs=false",
        )
        subprocess.run(
            ["go", "build", "-o", root / "editor", "./editor-src/cmd/editor"],
            env=env,
            cwd=src,
            check=True,
        )
        env = dict(
            PATH=os.environ["PATH"],
            LANG="C.UTF-8",
            HOME=tmp,
            TROGON_XKB_FIXTURE=tmp,
            XDG_SESSION_TYPE="x11",
            XDG_RUNTIME_DIR=tmp,
            GOD3_GFX_BACKEND="vulkan",
            GOMAXPROCS="3",
        )
        invoke = "from input_window import play,Path,sys; play(Path(sys.argv[1]),Path(sys.argv[2]))"
        subprocess.run(
            [
                "xvfb-run",
                "-a",
                "-s",
                "-screen 0 1280x800x24 -nolisten tcp",
                sys.executable,
                "-B",
                "-c",
                invoke,
                root,
                out,
            ],
            cwd=Path(__file__).parent,
            env=env,
            check=True,
        )
    if selection != integrate.verify(src, info):
        raise RuntimeError("selection changed")
    data = json.loads((out / "observed.json").read_text())
    data["selection"] = selection
    (out / "result.json").write_text(
        json.dumps(data, ensure_ascii=False, indent=2) + "\n"
    )
    if not all(c["passed"] for c in data["cases"]) or not data["shortcut_back"]:
        raise ValueError("input regression recorded in result.json")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("out", type=Path)
    run(p.parse_args().out.resolve())
