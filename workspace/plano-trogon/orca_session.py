"""Exercise Studio with Orca on a private graphical session and a silent speech output."""

import argparse
import ctypes as c
from contextlib import ExitStack
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import time

import integrate


def session(root, out, actions):
    if os.environ.get("TROGON_PRIVATE_X") != str(root) or os.environ.get("HOME") != str(
        root
    ):
        raise RuntimeError("private session required")
    # The Xvfb session has no systemd user manager. Run a registry
    # directly on its private bus and use that address for all clients.
    address = "unix:path=" + str(root / "a11y.sock")
    os.environ["AT_SPI_BUS_ADDRESS"] = address
    import gi

    gi.require_version("Atspi", "2.0")
    from gi.repository import Atspi, GLib

    def wait(seconds):
        end = time.monotonic() + seconds
        loop = GLib.MainContext.default()
        while time.monotonic() < end:
            while loop.pending():
                loop.iteration(False)
            time.sleep(0.01)

    def stop(proc):
        if proc.poll() is None:
            proc.terminate()
            try:
                proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()

    def start(name, *args):
        log = stack.enter_context((out / (name + ".log")).open("wb"))
        proc = subprocess.Popen(args, cwd=root, stdout=log, stderr=log)
        stack.callback(stop, proc)
        return proc

    def children(obj):
        obj.clear_cache()
        return [obj.get_child_at_index(i) for i in range(obj.get_child_count())]

    def controls():
        for app in children(Atspi.get_desktop(0)):
            if app and app.get_name() == "Trogon Studio":
                return children(app.get_child_at_index(0))
        return []

    x, xt = c.CDLL("libX11.so.6"), c.CDLL("libXtst.so.6")
    x.XOpenDisplay.restype = c.c_void_p
    display = c.c_void_p(x.XOpenDisplay(os.environ["DISPLAY"].encode()))
    if not display:
        raise RuntimeError("private display unavailable")

    def key(symbol, down):
        if not xt.XTestFakeKeyEvent(
            display, x.XKeysymToKeycode(display, symbol), down, c.c_ulong(0)
        ):
            raise RuntimeError("input failed")
        x.XSync(display, 0)
        wait(0.075)

    def press(name, code, ctrl=False):
        if ctrl:
            key(0xFFE3, 1)
        key(code, 1)
        key(code, 0)
        if ctrl:
            key(0xFFE3, 0)
        wait(0.30)
        focused = []
        for obj in controls():
            obj.clear_cache()
            state = obj.get_state_set()
            if state.contains(Atspi.StateType.FOCUSED):
                focused.append(
                    [
                        obj.get_name(),
                        obj.get_role_name(),
                        state.contains(Atspi.StateType.SELECTED),
                    ]
                )
        print(name, focused, flush=True)
        trace.append(dict(key=name, focus=focused))
        return focused[0][0] if focused else ""

    flag = "-atspi-actions" if actions else "-atspi"
    scene = root / "project/scenes/marker.scene"
    original = scene.read_bytes()
    settings = root / "project/trogon.project.json"

    def snapshot():
        return settings.read_bytes() if settings.is_file() else None

    initial = snapshot()
    trace = []
    debug = root / "orca-debug.log"
    with ExitStack() as stack:
        stack.callback(x.XCloseDisplay, display)
        cfg = root / "speech"
        cfg.mkdir()
        (cfg / "speechd.conf").write_text(
            'AddModule "dummy" "sd_dummy"\nDefaultModule "dummy"\nDisableAutoSpawn\n'
        )
        dispatcher = start(
            "dispatcher",
            "speech-dispatcher",
            "-s",
            "-C",
            cfg,
            "-S",
            root / "speech.sock",
            "-P",
            root / "speech.pid",
            "-L",
            cfg,
        )
        wait(0.4)
        if dispatcher.poll() is not None or not (root / "speech.sock").exists():
            raise RuntimeError("private speech dispatcher not ready")
        bus = start(
            "bus", "dbus-daemon", "--session", "--nofork", "--address=" + address
        )
        wait(0.3)
        registry = start("registry", "/usr/libexec/at-spi2-registryd")
        wait(0.4)
        if registry.poll() is not None:
            raise RuntimeError("registry exited")
        version = subprocess.check_output(["orca", "--version"], text=True).strip()
        Atspi.init()
        cleanup = ExitStack()
        stack.callback(cleanup.close)
        cleanup.callback(Atspi.exit)
        reader = start("reader", "orca", "--debug-file", debug)
        wait(2)
        if reader.poll() is not None:
            raise RuntimeError("Orca did not start")
        studio = start(
            "studio",
            root / "editor",
            "-project",
            root / "project",
            "-scene",
            "scenes/marker.scene",
            flag,
        )
        for _ in range(120):
            wait(0.1)
            if controls():
                break
        wait(0.7)
        names = [obj.get_name() for obj in controls()]
        print(names, flush=True)
        if "Marker" not in names:
            raise RuntimeError("Studio did not publish the marker")
        marker = next(obj for obj in controls() if obj.get_name() == "Marker")
        if bool(marker.is_action()) != actions:
            raise RuntimeError("action permission mismatch")
        name = press("Ctrl+Enter", 0xFF0D, True)
        for _ in names:
            if name == "Marker":
                break
            name = press("Tab", 0xFF09)
        if name != "Marker":
            raise RuntimeError("could not focus Marker")
        press("Enter", 0xFF0D)
        press("Escape", 0xFF1B)
        press("Ctrl+.", ord("."), True)
        name = press("Ctrl+Enter", 0xFF0D, True)
        for _ in controls():
            if name == "Project name":
                break
            name = press("Tab", 0xFF09)
        if name != "Project name":
            raise RuntimeError("could not focus project name")
        press("Enter", 0xFF0D)
        press("x", ord("x"))
        press("Escape", 0xFF1B)
        press("Escape", 0xFF1B)
        wait(0.8)
        if (
            studio.poll() is not None
            or reader.poll() is not None
            or original != scene.read_bytes()
            or snapshot() != initial
        ):
            raise RuntimeError("reader, Studio or scene changed unexpectedly")
        stop(reader)
        speech = re.findall(r"SPEECH OUTPUT: (.*)", debug.read_text(errors="replace"))
        words = [s.split("'")[1] for s in speech if s.startswith("'")]
        for expected in (
            "Trogon Studio 3D",
            "Marker.",
            "Project name",
            "entry.",
            "button.",
        ):
            if expected not in words:
                raise RuntimeError("missing announcement " + expected)
        cleanup.close()
        stop(bus)
        # No AT-SPI requests after disconnect. Use local shortcuts to
        # edit and save the disposable scene through the same window.
        time.sleep(0.6)
        for code in (ord("n"), ord("s")):
            key(0xFFE3, 1)
            key(code, 1)
            key(code, 0)
            key(0xFFE3, 0)
            wait(0.35)
        if (
            studio.poll() is not None
            or len(json.loads(scene.read_text())["entities"]) != 2
        ):
            raise RuntimeError("could not edit and save after bus disconnect")
        if not any(["Marker", "list item", True] in event["focus"] for event in trace):
            raise RuntimeError("marker selection was not published")
        report = dict(
            flag=flag,
            keyboard=trace,
            version=version,
            display="private Xvfb",
            backend="Vulkan",
            speech=words,
            audio="dummy",
            scene_unchanged_on_cancel=True,
            saved_after_disconnect=True,
            shortcuts_repeated=any(
                sum(w.rstrip(".").split().count(key) for w in words) != 1
                for key in ("V", "U", "F5", "Ctrl+,")
            ),
        )
        (out / "trace.json").write_text(json.dumps(report, indent=2) + "\n")
        if report["shortcuts_repeated"]:
            raise RuntimeError("missing or duplicate shortcut announcement")
        print(len(speech), "Orca utterances", flush=True)


def run(out):
    out.mkdir(parents=True, exist_ok=False)
    src = integrate.ROOT / "integrated"
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    selection = integrate.verify(src, info)
    with tempfile.TemporaryDirectory() as tmp:
        base = Path(tmp)
        subprocess.run(
            ["go", "build", "-o", base / "editor", "./editor-src/cmd/editor"],
            cwd=src,
            check=True,
            env=dict(
                os.environ,
                CGO_ENABLED="0",
                GOFLAGS="-buildvcs=false",
                GOENV="off",
                GOPROXY="off",
                GOWORK=str(src / "go.work"),
            ),
        )
        for mode in ["read", "actions"]:
            d = base / mode
            d.mkdir(mode=0o700)
            (out / mode).mkdir()
            (d / "editor").symlink_to(base / "editor")
            shutil.copytree(src / "editor-src/examples/minimal", d / "project")
            env = dict(
                PATH=os.environ["PATH"],
                LANG="C.UTF-8",
                HOME=str(d),
                XDG_RUNTIME_DIR=str(d),
                XDG_SESSION_TYPE="x11",
                TROGON_PRIVATE_X=str(d),
                GSETTINGS_BACKEND="memory",
                GIO_USE_VFS="local",
                GST_PLUGIN_FEATURE_RANK="pipewiresrc:NONE",
                SPEECHD_ADDRESS="unix_socket:" + str(d / "speech.sock"),
                GOD3_GFX_BACKEND="vulkan",
                GOMAXPROCS="3",
            )
            invoke = "from orca_session import session,Path,sys; session(Path(sys.argv[1]),Path(sys.argv[2]),sys.argv[3]=='actions')"
            with (out / mode / "session.log").open("wb") as log:
                subprocess.run(
                    [
                        "xvfb-run",
                        "-a",
                        "-s",
                        "-screen 0 1280x800x24 -nolisten tcp",
                        "dbus-run-session",
                        "--",
                        sys.executable,
                        "-B",
                        "-c",
                        invoke,
                        d,
                        out / mode,
                        mode,
                    ],
                    stdout=log,
                    stderr=log,
                    check=True,
                    env=env,
                    cwd=Path(__file__).parent,
                    timeout=100,
                )
    if integrate.verify(src, info) != selection:
        raise RuntimeError("changed selection")
    (out / "selection.txt").write_text(selection + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    run(parser.parse_args().out.resolve())
