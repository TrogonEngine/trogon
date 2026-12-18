"""Measure Studio's on-demand presents and overlap selection on private Xvfb."""
import argparse
import base64
import ctypes as c
import json
import math
import os
from pathlib import Path
import shutil
import struct
import subprocess
import sys
import tempfile
import time

import integrate


def exercise(binary, out, project):
    x, xt = c.CDLL("libX11.so.6"), c.CDLL("libXtst.so.6")
    x.XOpenDisplay.restype = c.c_void_p
    display = c.c_void_p(x.XOpenDisplay(os.environ["DISPLAY"].encode()))
    if not display:
        raise RuntimeError("Xvfb unavailable")
    subprocess.run(["xrdb", "-nocpp", "-merge"], input="Xft.dpi: 144\n", text=True, check=True)
    log = out / "viewport.log"
    report = {"decorations": os.environ["TROGON_VIEWPORT_PLAIN"] == "0"}
    gap = (project / "assets/gate.gltf").exists()

    def entries(kind):
        return [line.split()[1:] for line in log.read_text().splitlines() if line.startswith(kind+" ")]

    def wait(check, message, seconds=8):
        deadline = time.monotonic()+seconds
        while not check():
            if app.poll() is not None or time.monotonic() > deadline:
                raise RuntimeError(message)
            time.sleep(.025)

    def send(event, *args):
        if not event(display, *args, c.c_ulong(0)):
            raise RuntimeError("XTest failed")
        x.XSync(display, 0)

    def resumed(name, start):
        wait(lambda: int(entries("PRESENT")[-1][0]) >= start, "no present after "+name)
        frame = next(row for row in entries("PRESENT") if int(row[0]) >= start)
        report[name+"_ms"] = (int(frame[0])-start)/1e6
        time.sleep(.25)
        subprocess.run(["import", "-window", "root", out / (name+".png")], check=True)

    def resize():
        root, parent, children, count = c.c_ulong(), c.c_ulong(), c.POINTER(c.c_ulong)(), c.c_uint()
        screen = c.c_ulong(x.XDefaultRootWindow(display))
        if not x.XQueryTree(display, screen, c.byref(root), c.byref(parent), c.byref(children), c.byref(count)):
            raise RuntimeError("XQueryTree")
        try:
            for i in range(count.value):
                win, title = c.c_ulong(children[i]), c.c_char_p()
                if x.XFetchName(display, win, c.byref(title)) and b"Trogon" in title.value:
                    start = time.time_ns()
                    x.XResizeWindow(display, win, 1650, 1050)
                    x.XSync(display, 0)
                    return start
        finally:
            x.XFree(children)
        raise RuntimeError("Studio window not found")

    with log.open("xb") as stream:
        app = subprocess.Popen([binary, "-test.v", "-test.run=^TestViewportWindow$"], stdout=stream, stderr=stream)
        try:
            wait(lambda: entries("PRESENT") and entries("PAINT"), "initial frame", 30)
            if gap:
                wait(lambda: entries("LOADED"), "mesh load")
            time.sleep(1)
            wait(lambda: entries("TICK"), "no updates")
            before = entries("TICK")[-1]
            time.sleep(1.2)
            after = entries("TICK")[-1]
            report.update(idle_before=before, idle_after=after, scale=entries("PRESENT")[-1][4])
            if int(after[1]) <= int(before[1]) or before[2:] != after[2:] or float(report["scale"]) != 1.5:
                raise RuntimeError(report)
            key = x.XKeysymToKeycode(display, ord("e"))
            start = time.time_ns()
            send(xt.XTestFakeKeyEvent, key, 1)
            send(xt.XTestFakeKeyEvent, key, 0)
            resumed("orbit", start)
            start = resize()
            wait(lambda: entries("PRESENT")[-1][2:4] == ["1650", "1050"], "resize")
            resumed("resize", start)
            paint = entries("PAINT")[-1]
            if paint[5] != "Back":
                raise RuntimeError(paint)
            def pick(label, offset, want, suffix):
                send(xt.XTestFakeMotionEvent, 0, int(paint[3])+offset, int(paint[4]))
                time.sleep(.3)
                start = time.time_ns()
                send(xt.XTestFakeButtonEvent, 1, 1)
                send(xt.XTestFakeButtonEvent, 1, 0)
                wait(lambda: entries("PAINT")[-1][5] == want, f"{label}: expected {want}")
                selected = entries("PAINT")[-1]
                resumed(label, start)
                wait(lambda: int(entries("PRESENT")[-1][0]) >= int(selected[0]), "selection frame")
                shown = next(row for row in entries("PRESENT") if int(row[0]) >= int(selected[0]))
                report[label+"_highlight_ms"] = (int(shown[0])-start)/1e6
                report[label+"_id"] = selected[6]
                if selected[6] != "1269395b-d83c-464f-8ce8-1c42d19b59b"+suffix:
                    raise RuntimeError(report)

            pick("pick", 140 if gap else 0, "Front", "f")
            if gap:
                pick("gap", 0, "Back", "d")
            report["selected"] = entries("PAINT")[-1][6]
            (project / "stop").touch()
            if app.wait(timeout=15) != 0:
                raise RuntimeError("Studio shutdown")
            (out / "result.json").write_text(json.dumps(report, indent=2)+"\n")
            print(report)
        finally:
            if app.poll() is None:
                app.terminate()
                app.wait(timeout=12)
            x.XCloseDisplay(display)


def gate(project):
    # Two front-facing strips in one mesh. Their shared bounds include
    # the center pixel, which shows a second entity between the strips.
    vertices = []
    for lo, hi in ((-1.25, -.5), (.5, 1.25)):
        for u, v in ((lo, -1), (hi, -1), (hi, 1), (lo, -1), (hi, 1), (lo, 1)):
            vertices.append([math.cos(.81)*u-math.sin(.81)*math.sin(.48)*v,
                             math.cos(.48)*v, -math.sin(.81)*u-math.cos(.81)*math.sin(.48)*v])
    raw = b"".join(struct.pack("<fff", *p) for p in vertices)
    uri = "data:application/octet-stream;base64,"+base64.b64encode(raw).decode()
    data = dict(asset=dict(version="2.0"), scenes=[dict(nodes=[0])], scene=0, nodes=[dict(mesh=0)],
                meshes=[dict(primitives=[dict(attributes={"POSITION": 0})])],
                buffers=[dict(byteLength=len(raw), uri=uri)], bufferViews=[dict(buffer=0, byteLength=len(raw))],
                accessors=[dict(bufferView=0, componentType=5126, count=len(vertices), type="VEC3",
                                min=list(map(min, zip(*vertices))), max=list(map(max, zip(*vertices))))])
    (project/"assets").mkdir(exist_ok=True)
    (project/"assets/gate.gltf").write_text(json.dumps(data))


def run(root, out, gap=False, plain=False, inspector=False):
    out.mkdir(parents=True, exist_ok=False)
    with tempfile.TemporaryDirectory() as tmp:
        binary, project, overlay = Path(tmp)/"test", Path(tmp)/"sample", Path(tmp)/"overlay.json"
        shutil.copytree(root / "editor-src/examples/minimal", project)
        # E turns the initial camera yaw from 0.56 to 0.81 radians.
        near = [2*math.sin(.81)*math.cos(.48), 2*math.sin(.48), 2*math.cos(.81)*math.cos(.48)]
        entities = [dict(id="1269395b-d83c-464f-8ce8-1c42d19b59b"+suffix, components={
            "world.name": {"text": name}, "world.transform": {"position": point}})
            for suffix, name, point in (("d", "Back", [0, 0, 0]), ("e", "Aside", [3, 0, 0]), ("f", "Front", near))]
        if gap:
            gate(project)
            entities[2]["components"]["gfx.mesh_instance"] = {"mesh": "GATE_MESH"}
        if inspector:
            entities = [entities[2]]
            entities[0]["components"]["world.transform"]["position"] = [0, 0, 0]
            (project/"assets/mint.material").write_text(json.dumps(dict(schema_version=1, base_color=[.1,.8,.4,1])))
        (project / "scenes/marker.scene").write_text(json.dumps(dict(schema_version=1, entities=entities))+"\n")
        target = root / "editor-src/studio/viewport_probe_test.go"
        if target.exists():
            raise RuntimeError("overlay would hide an existing test")
        source = Path(__file__).resolve().parent / "probes/workspace/viewport_test.go"
        overlay.write_text(json.dumps({"Replace": {str(target): str(source)}}))
        env = dict(os.environ, GOWORK=str(root / "go.work"), CGO_ENABLED="0", GOFLAGS="-buildvcs=false",
                   GOPROXY="off", GOENV="off", GOD3_GFX_BACKEND="vulkan", XDG_SESSION_TYPE="x11")
        for key in ("DISPLAY", "WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DBUS_SESSION_BUS_ADDRESS",
                    "GDK_SCALE", "GDK_DPI_SCALE", "QT_SCALE_FACTOR"):
            env.pop(key, None)
        subprocess.run(["go", "test", "-c", "-overlay", overlay, "-o", binary, "./editor-src/studio"],
                       cwd=root, env=env, check=True)
        env.update(HOME=tmp, XDG_CONFIG_HOME=tmp, XDG_RUNTIME_DIR=tmp, TROGON_VIEWPORT_COPY=str(project),
                   TROGON_VIEWPORT_PLAIN=str(int(plain)))
        module = "inspector_window" if inspector else "viewport_window"
        env["TROGON_FIELD_PROBE"] = str(int(inspector))
        child = f"from {module} import exercise, Path, sys; exercise(*map(Path,sys.argv[1:]))"
        subprocess.run(["xvfb-run", "-a", "-s", "-screen 0 1920x1200x24 -dpi 144 -nolisten tcp",
                        sys.executable, "-B", "-c", child, binary, out, project],
                       cwd=source.parents[2], env=env, check=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--root", type=Path, default=integrate.ROOT / "integrated")
    parser.add_argument("--mesh-gap", action="store_true")
    parser.add_argument("--plain", action="store_true", help="hide grid, selection tint and preview shadows")
    args = parser.parse_args()
    run(args.root.resolve(), args.out.resolve(), args.mesh_gap, args.plain)
