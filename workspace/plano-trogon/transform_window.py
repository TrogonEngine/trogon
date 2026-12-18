"""Exercise Studio transforms, character editing, movement, asset moves, prefabs or terrain on private Xvfb."""
import argparse
import ctypes as c
import json
import math
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import time

import integrate


def window(binary, out, project, terrain=False, regeneration="", prefab="", assets=False, movement="", rig="", reimport=False, orbit=False, rotation=False, machine=False):
    # Only launched by xvfb-run, with the parent display removed.
    x = c.CDLL("libX11.so.6")
    xt = c.CDLL("libXtst.so.6")
    x.XOpenDisplay.restype = c.c_void_p
    display = c.c_void_p(x.XOpenDisplay(os.environ["DISPLAY"].encode()))
    if not display:
        raise RuntimeError("private display unavailable")

    delay = .15

    def send(event, *args):
        if app.poll() is not None or not event(display, *args, c.c_ulong(0)):
            raise RuntimeError("Studio stopped or XTest input failed")
        x.XSync(display, 0)
        time.sleep(delay)

    def key(symbol, pressed):
        send(xt.XTestFakeKeyEvent, x.XKeysymToKeycode(display, symbol), pressed)

    def press(letter, ctrl=False):
        if ctrl:
            key(0xffe3, 1)
        key(ord(letter), 1)
        key(ord(letter), 0)
        if ctrl:
            key(0xffe3, 0)
        time.sleep(.35)

    def capture(name):
        subprocess.run(["import", "-window", "root", out / (name + ".png")], check=True)

    scene = project / ("scenes/platform.scene" if movement else "level.scene" if assets or rig else "lamps.scene" if prefab else "scenes/marker.scene")
    original = json.loads(scene.read_text())

    def save(name, expected):
        press("s", ctrl=True)
        deadline = time.monotonic() + 8
        while json.loads(scene.read_text()) != expected:
            if app.poll() is not None or time.monotonic() > deadline:
                raise RuntimeError(f"{name} scene differs from expected: {scene.read_text()}")
            time.sleep(.1)
        shutil.copyfile(scene, out / (name + ".scene"))
        capture(name)

    def click(px, py):
        send(xt.XTestFakeMotionEvent, 0, px, py)
        send(xt.XTestFakeButtonEvent, 1, 1)
        send(xt.XTestFakeButtonEvent, 1, 0)

    def record(name):
        # Wait for the terrain's staged mesh uploads to finish.
        time.sleep(3)
        capture(name)
        press("s", ctrl=True)
        shutil.copyfile(scene, out / (name + ".scene"))

    def wait_for(offset, seed, view, busy=False):
        deadline = time.monotonic() + 30
        while time.monotonic() < deadline and app.poll() is None:
            if any((s, v, active) == (seed, view, busy) for s, v, active, _, _ in
                   batches(log.read_text()[offset:])):
                return
            time.sleep(.01)
        raise RuntimeError(f"missing upload for seed {seed}, distance {view}, busy {busy}")

    log = out / ("reopen.log" if "reopen" in (regeneration, prefab, movement, rig) else "window.log")
    with log.open("xb") as stream:
        args = [binary, "-project", project]
        if prefab or assets or movement or rig:
            args += ["-scene", str(scene.relative_to(project))]
        if rig:
            args += ["-character", "mesh.character"]
        app = subprocess.Popen(args, stdout=stream, stderr=stream)
        try:
            deadline = time.monotonic() + 20
            while "window: started" not in log.read_text():
                if app.poll() is not None or time.monotonic() > deadline:
                    raise RuntimeError(f"Studio failed to start, see {log}")
                time.sleep(.15)
            time.sleep(1.7)
            if machine:
                def tap(symbol):
                    key(symbol, 1)
                    key(symbol, 0)

                def store_preset(label):
                    press("s", ctrl=True)
                    shutil.copyfile(project / "mesh.character", out / (label + ".character"))

                press("c")
                if rig == "edit":
                    press("i")
                    tap(0xff54)
                    tap(0xff0d)
                    store_preset("imported")
                    press("g")
                    # Wait for the first character layout before targeting a row.
                    time.sleep(1.5)
                    click(74, 197)     # jump state
                    time.sleep(.5)
                    click(186, 363)    # greet / Little hop
                    tap(0xff53)        # enter idle
                    capture("idle")
                    click(1252, 310)   # speed 0.1
                    click(1252, 310)   # speed 0.2
                    click(1252, 342)   # jump
                    for _ in range(3):
                        tap(0xff53)
                    click(1080, 661)   # capture tick 4
                    capture("jump")
                else:
                    press("g")
                    capture("reopened")
                for _ in range(4):
                    tap(0xff53)
                capture(rig + "-step")
                tap(0xff0d)
                store_preset("saved" if rig == "edit" else "reopened")
                if rig == "reopen":
                    press("z", ctrl=True)
                    store_preset("undo")
                shutil.copyfile(project / "animations/gestures.gltf", out / (rig + ".gltf"))
                press("c")
                return
            if rotation:
                def tap(symbol):
                    key(symbol, 1)
                    key(symbol, 0)

                def store_pose(label):
                    press("s", ctrl=True)
                    shutil.copyfile(project / "mesh.character", out / (label + ".character"))

                press("c")
                if rig == "edit":
                    press("i")
                    tap(0xff54)
                    tap(0xff0d)
                    store_pose("imported")
                press("k")
                press("r")
                tap(0xff56)  # Page Down
                if rig == "edit":
                    capture("before")
                    click(997, 244)
                    capture("edited")
                    tap(0xff53)
                    capture("composite")
                    press("b")
                    capture("muted")
                    press("b")
                    capture("restored")
                    press("i")  # hips translation
                    press("r")  # create hips rotation
                    capture("created")
                    store_pose("saved")
                else:
                    capture("reopened")
                    store_pose("reopened")
                    for _ in range(2):
                        press("z", ctrl=True)
                    store_pose("undo")
                shutil.copyfile(project / "animations/gestures.gltf", out / (rig + ".gltf"))
                tap(0xff1b)
                press("c")
                return
            if orbit:
                press("c")
                key(0xff54, 1)  # select the head slot
                key(0xff54, 0)
                if rig == "edit":
                    press("o")
                    capture("front")
                    click(1090, 210)
                    capture("profile")
                    click(1210, 210)
                    capture("back")
                    click(1148, 313)
                    click(1229, 178)
                    capture("part")
                    click(1144, 383)
                    press("w")
                    capture("joint")
                    press("0")
                    capture("reset")
                    press("s", ctrl=True)
                else:
                    capture("limit")
                for name in ("mesh.character", "mesh/guide.gltf"):
                    shutil.copyfile(project / name, out / (rig + Path(name).suffix))
                press("c")
                return
            if reimport:
                preset = project / "mesh.character"
                model = project / "mesh/guide.gltf"

                def tap(symbol):
                    key(symbol, 1)
                    key(symbol, 0)

                def simulate():
                    press("j")
                    capture("missing")
                    tap(0xff53)  # Helmet -> Cap
                    tap(0xff54)  # viseme.aa
                    for _ in range(3):
                        tap(0xff53)  # blink, brow_up, mouth.a
                    tap(0xff0d)
                    for _ in range(2):
                        click(1254, 248)
                    capture("simulated")

                press("c")
                if rig == "edit":
                    simulate()
                    tap(0xff1b)
                    capture("cancelled")
                    shutil.copyfile(preset, out / "cancelled.character")
                    shutil.copyfile(model, out / "cancelled.gltf")
                    simulate()
                    click(1144, 705)
                    time.sleep(.6)
                    state = "saved"
                else:
                    state = "reopened"
                    tap(0xffc2)
                    capture("audition")
                    tap(0xff1b)
                capture(state)
                shutil.copyfile(preset, out / (state + ".character"))
                shutil.copyfile(model, out / (state + ".gltf"))
                press("c")
                return
            if rig:
                press("c")
                preset = project / "mesh.character"
                if rig == "edit":
                    press("i")
                    key(0xff0d, 1)
                    key(0xff0d, 0)
                    press("r")
                    capture("slots")
                    click(1144, 433)  # Edit skeleton
                    capture("references")
                    click(1227, 180)  # Parent to Root
                    click(1157, 241)  # Change parent with Keep world pose
                    click(1253, 311)  # Local X +0.01
                    click(1158, 108)  # Rename joint
                    for ch in "crown":
                        press(ch)
                    key(0xff0d, 1)
                    key(0xff0d, 0)
                    capture("edited")
                    key(0xffc2, 1)
                    key(0xffc2, 0)
                    capture("audition")
                    key(0xff1b, 1)
                    key(0xff1b, 0)
                    state = "saved"
                else:
                    capture("reopened")
                    for _ in range(4):
                        press("z", ctrl=True)
                    state = "undo"
                press("s", ctrl=True)
                capture(state)
                shutil.copyfile(preset, out / (state + ".character"))
                shutil.copyfile(project / "mesh/guide.gltf", out / (state + ".gltf"))
                press("c")
                return
            if movement:
                press("v")
                click(79, 135)  # Player
                if movement == "edit":
                    capture("initial")
                    click(1150, 389)  # Movement profile
                    for _ in range(4):
                        click(1253, 301)  # Take-off +0.5 m/s
                    capture("profile")
                    state = "saved"
                else:
                    capture("reopened")
                    press("z", ctrl=True)
                    press("s", ctrl=True)
                    shutil.copyfile(scene, out / "one-step.scene")
                    for _ in range(3):
                        press("z", ctrl=True)
                    state = "undo"
                press("s", ctrl=True)
                capture(state)
                shutil.copyfile(scene, out / (state + ".scene"))
                return
            if assets:
                capture("initial")
                click(166, 67)  # Assets in the hierarchy title
                time.sleep(.5)
                click(132, 460)  # parts/hair_a.gltf
                capture("links")
                click(650, 680)
                delay = .055
                for letter in "parts/wavy.gltf":
                    key(ord(letter), 1)
                    key(ord(letter), 0)
                delay = .15
                click(1195, 680)
                time.sleep(.45)
                capture("review")
                click(1086, 704)  # Cancel
                capture("cancelled")
                check_assets(project, False)
                click(1195, 680)
                time.sleep(.45)
                click(1195, 704)  # Move
                time.sleep(.65)
                capture("moved")
                check_assets(project, True)
                for name in ("guide.character", "friend.character"):
                    shutil.copyfile(project / name, out / name)
                return
            if prefab:
                source = project / "lamp.prefab"
                if prefab == "edit":
                    capture("initial")
                    click(1120, 160)  # Prefab properties
                    click(1228, 327)  # Red minus
                    capture("local")
                    click(1190, 460)  # Review
                    capture("review")
                    click(1190, 423)  # Promote
                    state = "saved"
                else:
                    capture("reopened")
                    press("z", ctrl=True)
                    state = "undo"
                press("s", ctrl=True)
                capture(state)
                shutil.copyfile(source, out / (state + ".prefab"))
                shutil.copyfile(scene, out / (state + ".scene"))
                return
            if regeneration:
                if regeneration == "reopen":
                    wait_for(0, 43, 288)
                    # Exercise the copy Studio uses during Play, then return
                    # to the authored scene before saving again.
                    key(0xffc2, 1)
                    key(0xffc2, 0)
                    deadline = time.monotonic() + 8
                    while "B08 play 43 288" not in log.read_text():
                        if app.poll() is not None or time.monotonic() > deadline:
                            raise RuntimeError("terrain was not loaded in Play")
                        time.sleep(.05)
                    time.sleep(.6)
                    capture("playing")
                    key(0xff1b, 1)
                    key(0xff1b, 0)
                    press("s", ctrl=True)
                    capture("reopened")
                    shutil.copyfile(scene, out / "reopened.scene")
                    return
                click(67, 745)
                wait_for(0, 42, 256)
                record("initial")
                # Interrupt a real partial upload, then try again to completion.
                offset = len(log.read_text())
                delay = .026
                click(1252, 190)
                wait_for(offset, 43, 256, True)
                press("z", ctrl=True)
                delay = .15
                wait_for(offset, 42, 256)
                record("cancelled")
                for name, y, seed, distance in [
                        ("edited", 190, 43, 256), ("restored", None, 42, 256),
                        ("distance", 250, 42, 288), ("near", None, 42, 256),
                        ("wide", 250, 42, 288), ("saved", 190, 43, 288)]:
                    offset = len(log.read_text())
                    if y:
                        click(1252, y)
                    else:
                        press("z", ctrl=True)
                    wait_for(offset, seed, distance)
                    record(name)
                return
            if terrain:
                click(67, 745)   # Add terrain
                record("initial")
                click(1252, 190)  # Seed +
                record("edited")
                press("z", ctrl=True)
                record("restored")
                return
            press("f")
            for letter, name in [("g", "move"), ("t", "turn"), ("s", "scale")]:
                press(letter)
                capture(name)
            press("g")
            # Projected X handle in the framed minimal project at 1280 x 800.
            send(xt.XTestFakeMotionEvent, 0, 692, 429)
            send(xt.XTestFakeButtonEvent, 1, 1)
            send(xt.XTestFakeMotionEvent, 0, 742, 443)
            send(xt.XTestFakeMotionEvent, 0, 790, 457)
            capture("preview")
            send(xt.XTestFakeButtonEvent, 1, 0)
            moved = json.loads(scene.read_text())
            moved["entities"][0]["components"]["world.transform"]["position"] = [2, 0, 0]
            save("moved", moved)
            press("z", ctrl=True)
            save("undo", original)
        finally:
            if app.poll() is None:
                app.terminate()
                app.wait(timeout=12)
            x.XCloseDisplay(display)


def check_terrain(out):
    def load(name):
        saved = json.loads((out / (name + ".scene")).read_text())
        terrain, = [e for e in saved["entities"] if "worlds.terrain" in e["components"]]
        seed = terrain["components"]["worlds.terrain"].get("seed", 42)
        # Inspect only the inner viewport. Ignore labels and inspector state.
        pixels = subprocess.check_output([shutil.which("magick") or "convert", out / (name + ".png"), "-crop", "760x580+238+95",
                                          "+repage", "-depth", "8", "rgb:-"])
        if len(pixels) != 760 * 580 * 3:
            raise ValueError("unexpected viewport dimensions")
        return saved, seed, pixels

    initial, a, before = load("initial")
    edited, b, after = load("edited")
    restored, c, undo = load("restored")
    if (a, b, c) != (42, 43, 42) or initial != restored:
        raise ValueError(f"terrain seeds {a}, {b}, {c}, expected 42, 43, 42 and a complete undo")
    expected = json.loads(json.dumps(initial))
    for entity in expected["entities"]:
        if "worlds.terrain" in entity["components"]:
            entity["components"]["worlds.terrain"]["seed"] = 43
    if edited != expected:
        raise ValueError("another field changed when incrementing the seed")
    def fraction(image):
        return sum(abs(x-y) > 4 for x, y in zip(before, image)) / len(before)
    changed, residual = fraction(after), fraction(undo)
    if changed < 0.10 or residual > 0.01:
        raise ValueError(f"viewport change {changed:.4f}, residual {residual:.4f}")
    return dict(seeds=[a,b,c], changed_channels=changed, residual_channels=residual, scene_restored=True)


def batches(log):
    return [(int(seed), int(view), busy == "true", int(shown), int(aim))
            for seed, view, busy, shown, aim in re.findall(
                r"^B08 (\d+) (\d+) (true|false) (\d+) (\d+)$", log, re.M)]


def check_regeneration(out):
    def scene(name):
        return json.loads((out / (name + ".scene")).read_text())

    marker, = scene("manual")["entities"]
    if not marker["components"]["world.editor_info"]["locked"]:
        raise ValueError("fixture has no locked edit")
    initial = scene("initial")
    if marker not in initial["entities"]:
        raise ValueError("lost manual edit when adding terrain")
    states = [("initial", 42, 256), ("cancelled", 42, 256), ("edited", 43, 256),
              ("restored", 42, 256), ("distance", 42, 288), ("near", 42, 256),
              ("wide", 42, 288), ("saved", 43, 288), ("reopened", 43, 288)]
    expected = [(seed, view) for _, seed, view in states[:-1]]
    expected.insert(1, (43, 256))  # interrupted before the first undo
    for name, seed, view in states:
        target = json.loads(json.dumps(initial))
        land, = [e["components"]["worlds.terrain"] for e in target["entities"]
                 if "worlds.terrain" in e["components"]]
        if view != 256:
            land["view_distance"] = view
        if seed != 42:
            land["seed"] = seed
        if scene(name) != target:
            raise ValueError(f"unexpected edit in {name}")
    groups = []
    for row in batches((out / "window.log").read_text()):
        if not groups or groups[-1][-1][:2] != row[:2]:
            groups.append([])
        groups[-1].append(row)
    if [g[0][:2] for g in groups] != expected:
        raise ValueError("unexpected regeneration order")
    last = groups[1][-1]
    if not all(r[2] for r in groups[1]) or not 0 < last[3] < last[4]:
        raise ValueError("missed the partial upload")
    settled = [g[-1] for i, g in enumerate(groups) if i != 1]
    reload_log = (out / "reopen.log").read_text()
    edit = f'B08 locked {marker["id"]} [7 3 -2]'
    before, play, after = reload_log.partition("B08 play 43 288")
    if not play or edit not in before or edit not in after:
        raise ValueError("missing locked marker before or after Play")
    if not batches(after):
        raise ValueError("missing terrain after entering Play")
    reopened = batches(after)[-1]
    counts = {view: {shown for _, distance, _, shown, _ in settled if distance == view}
              for view in (256, 288)}
    if (any(busy or shown != aim or shown == 0 for _, _, busy, shown, aim in settled)
            or reopened != settled[-1] or any(len(values) != 1 for values in counts.values())
            or min(counts[288]) <= max(counts[256])):
        raise ValueError("incorrect visible ground after changing view distance or reloading")
    return dict(locked_marker=marker["id"], interrupted_after=last[3], interrupted_total=last[4],
                settled=settled, reopened=reopened, play_copy=True)


def instrument(root, directory):
    # Slow down regeneration using the normal per-frame upload budget.
    # The inspector and the undo and save paths remain unmodified.
    paths = {}
    for source, changes in [
        ("editor-src/studio/land.go", [
            ('"viewport", log, 16', '"viewport", log, 2'),
            ('for _, n := range s.nodes {', '''for _, n := range s.nodes {
                if s.play != nil && n.land != nil {
                    fmt.Printf("B08 play %d %.0f\\n", n.land.Seed, n.land.ViewDistance)
                }
                if s.play == nil && n.name == "Marker" {
                    obj, ok := s.store().Lookup(n.id)
                    if ok {
                        if info, ok := s.store().Get(obj,world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
                            fmt.Printf("B08 locked %v %v\\n",n.id,n.local)
                        }
                    }
                }''')]),
        ("worlds/terrain/draw.go", [('import (', 'import (\n"fmt"'),
             ('d.emit(pk.Back())', 'd.emit(pk.Back())\nfmt.Printf("B08 %d %.0f %t %d %d\\n", '
              'm.from.Seed,m.from.ViewDistance,d.busy(),len(d.shown),len(d.aim))')])]:
        path = root / source
        code = path.read_text()
        for before, after in changes:
            if code.count(before) != 1:
                raise ValueError(f"unknown source in {path}")
            code = code.replace(before, after)
        dest = directory / path.name
        dest.write_text(code)
        paths[str(path)] = str(dest)
    overlay = directory / "overlay.json"
    overlay.write_text(json.dumps({"Replace": paths}))
    return ["-overlay", str(overlay)]


def check_prefab(out, example):
    original = example / "lamp.prefab"
    expected = json.loads(original.read_text())
    colour = expected["entities"][0]["components"]["gfx.mesh_instance"]["color"]
    colour[0] = 0.75
    if json.loads((out / "saved.prefab").read_text()) != expected:
        raise ValueError("unexpected source edit")
    if (out / "undo.prefab").read_bytes() != original.read_bytes():
        raise ValueError("undo did not restore original source bytes")
    scene = json.loads((example / "lamps.scene").read_text())
    if json.loads((out / "saved.scene").read_text()) != scene:
        raise ValueError("promotion changed scene overrides")
    member = expected["entities"][0]["id"]
    scene["instances"][0]["overrides"].insert(0, dict(entity=member, component="gfx.mesh_instance",
                                                      field="color", value=colour))
    if json.loads((out / "undo.scene").read_text()) != scene:
        raise ValueError("undo did not restore the edited override after reopen")
    return dict(source_restored=True, local_after_undo=colour, other_overrides_unchanged=True)


def check_assets(project, moved):
    example = integrate.ROOT / "integrated/editor-src/character/testdata"
    expected = (example / "guide.character").read_bytes()
    source, target = "parts/hair_a.gltf", "parts/wavy.gltf"
    if moved:
        expected = expected.replace(b"parts/hair_a.gltf#HairA", b"parts/wavy.gltf#HairA")
    for name in ("guide.character", "friend.character"):
        if (project / name).read_bytes() != expected:
            raise ValueError(f"incorrect part binding in {name}")
    present, absent = (target, source) if moved else (source, target)
    if (project / absent).exists() or (project / present).read_bytes() != (example / source).read_bytes():
        raise ValueError("incorrect character part publication")


def check_rig(out, example):
    original = json.loads((example / "mesh.character").read_text())
    saved = json.loads((out / "saved.character").read_text())
    operations = saved.pop("skeleton", [])
    if operations != [dict(joint="head", parent="", keep_world=True),
                      dict(joint="head", rest=dict(translation=[.01, 0, 0], yaw=0, pitch=0, roll=0)),
                      dict(joint="head", rename="crown")]:
        raise RuntimeError(f"unexpected skeleton operations {operations}")
    clip = saved["lines"][0].pop("clip", {})
    if (clip.get("source") != "animations/gestures.gltf" or clip.get("name") != "Look around"
            or [(ch["joint"], ch["path"]) for ch in clip["channels"]] !=
            [("crown", "rotation"), ("hips", "rotation")]):
        raise RuntimeError("rename lost the imported clip or its joint references")
    if json.loads((out / "undo.character").read_text()) != original:
        raise RuntimeError("rig undo differs from original character")
    for slot in original["rig"]["slots"]:
        if slot.get("attach") == "head":
            slot["attach"] = "crown"
    for line in original["lines"]:
        for channel in line.get("body", []):
            if channel["joint"] == "head":
                channel["joint"] = "crown"
    if saved != original:
        raise RuntimeError("rename missed a reference or changed unrelated preset data")
    for state in ("saved", "undo"):
        if (out / (state + ".gltf")).read_bytes() != (example / "mesh/guide.gltf").read_bytes():
            raise RuntimeError(f"glTF changed after {state}")
    return dict(operations=operations, clip=clip["name"], undo_after_reopen=True, source_unchanged=True)


def reexported_model(example):
    original = (example / "mesh/guide.gltf").read_bytes()
    return original.replace(b'"Helmet"', b'"Cap"').replace(b'"viseme.aa"', b'"mouth.a"')


def check_reimport(out, example):
    original = (example / "mesh.character").read_bytes()
    if (out / "cancelled.character").read_bytes() != original:
        raise RuntimeError("cancelling changed the preset")
    expected = json.loads(original.replace(b'#Helmet"', b'#Cap"').replace(b'"viseme.aa"', b'"mouth.a"'))
    for phase in ("cancelled", "saved", "reopened"):
        if (out / (phase + ".gltf")).read_bytes() != reexported_model(example):
            raise RuntimeError(f"source bytes changed during {phase}")
        if phase != "cancelled" and json.loads((out / (phase + ".character")).read_text()) != expected:
            raise RuntimeError(f"unexpected character after {phase}")
    return dict(cancel_preserved_source=True, saved_part="Cap", speech_target="mouth.a",
                reopen_matches=True, source_unchanged=True)


def check_machine(out, example):
    imported, saved, reopened, undo = [json.loads((out / (name + ".character")).read_text())
                                      for name in ("imported", "saved", "reopened", "undo")]
    if saved != reopened or imported != undo or imported != {k:v for k,v in saved.items() if k != "machine"}:
        raise ValueError("animation graph save or Undo changed the wrong data")
    for phase in ("edit", "reopen"):
        if (out / (phase + ".gltf")).read_bytes() != (example / "animations/gestures.gltf").read_bytes():
            raise ValueError("source animation changed")
    machine = saved["machine"]
    checkpoint = machine["checkpoint"]
    state = checkpoint["state"]
    head = state["Heads"][1]
    if (checkpoint["tick"], state["Playing"], head["State"], head["Via"], head["Blended"],
            state["Floats"][0], state["Flags"], machine["states"][2].get("line")) != (4, 2, 2, 0, 3, .2, 2, "greet"):
        raise ValueError("jump did not win the simultaneous inputs")
    def view(name):
        return subprocess.check_output([shutil.which("magick") or "convert", out / (name + ".png"),
                                       "-crop", "510x535+224+60", "+repage", "-depth", "8", "rgb:-"])
    jump = view("jump")
    if view("reopened") != jump or view("reopen-step") != view("edit-step"):
        raise RuntimeError("the reopened checkpoint or subsequent pose differs")
    delta = sum(abs(a-b) > 4 for a,b in zip(jump,view("idle")))
    if delta < 100 or view("edit-step") == jump:
        raise RuntimeError("expected visible motion on both sides of the checkpoint")
    return dict(changed_channels=delta, tick=checkpoint["tick"], winner="jump", fade_tick=head["Blended"],
                reopened=True, replay_ticks=4, undo=True, source_unchanged=True)


def check_rotation(out, example):
    imported, saved, reopened, undo = [json.loads((out / (name + ".character")).read_text())
                                      for name in ("imported", "saved", "reopened", "undo")]
    if saved != reopened or imported != undo:
        raise ValueError("motion save or Undo changed the wrong data")
    for phase in ("edit", "reopen"):
        if (out / (phase + ".gltf")).read_bytes() != (example / "animations/gestures.gltf").read_bytes():
            raise ValueError("source animation changed")
    clip = imported["lines"][0]["clip"]
    if clip["name"] != "Little hop":
        raise ValueError("expected Little hop")
    channels = clip["channels"]
    head = channels[2]
    key = head["keys"][1]
    x, y, z, w = key["value"]
    if (head["joint"], head["path"]) != ("head", "rotation") or y != 0 or z != 0:
        raise ValueError("unexpected starting rotation")
    # Yaw by one degree in front of the original local X rotation.
    sine, cosine = math.sin(math.pi/360), math.cos(math.pi/360)
    expected = [cosine*x, sine*w, -sine*x, cosine*w]
    actual = saved["lines"][0]["clip"]["channels"][2]["keys"][1]["value"]
    if len(actual) != 4 or max(abs(a-b) for a,b in zip(expected,actual)) > 1e-6:
        raise ValueError(f"wrong rotation {actual}, expected {expected}")
    key["value"] = actual
    channels.append(dict(joint="hips", path="rotation", keys=[dict(tick=0, value=[0,0,0,1])]))
    if imported != saved:
        raise ValueError("unexpected change outside the edited key and new channel")
    def view(name):
        return subprocess.check_output([shutil.which("magick") or "convert", out / (name + ".png"),
                                      "-crop", "460x640+230+80", "+repage", "-depth", "8", "rgb:-"])
    composite = view("composite")
    if view("restored") != composite or view("edited") != view("reopened"):
        raise RuntimeError("reopening or restoring the layer changed the viewport")
    delta = sum(abs(a-b) > 4 for a,b in zip(composite,view("muted")))
    if delta < 100 or view("before") == view("edited"):
        raise RuntimeError("no visible layer or rotation change")
    return dict(changed_channels=delta, tick=key["tick"], rotation=actual, new_channel="hips",
                restored=True, reopened=True, undo=True, source_unchanged=True)


def over_budget_model(example):
    doc = json.loads((example / "mesh/guide.gltf").read_text())
    body = doc["meshes"][0]
    primitive = body["primitives"][0]
    width = doc["accessors"][primitive["attributes"]["POSITION"]]["count"]
    if width != 420:
        raise ValueError("unexpected Beacon chassis")
    body["primitives"] = [primitive] * 834
    return json.dumps(doc).encode()


def check_orbit(out, example):
    for phase in ("edit", "reopen"):
        expected = (example / "mesh/guide.gltf").read_bytes() if phase == "edit" else over_budget_model(example)
        if ((out / (phase + ".gltf")).read_bytes() != expected or
                (out / (phase + ".character")).read_bytes() != (example / "mesh.character").read_bytes()):
            raise RuntimeError(f"camera changed a source during {phase}")
    def view(name):
        rgb = subprocess.check_output([shutil.which("magick") or "convert", out / (name + ".png"),
                                       "-crop", "460x640+230+80", "+repage", "-depth", "8", "rgb:-"])
        if len(rgb) != 460*640*3:
            raise ValueError("unexpected viewport size")
        return rgb
    start = view("front")
    if start != view("reset"):
        raise RuntimeError("camera reset changed the front viewport")
    pixels = {name: view(name) for name in ("profile", "back", "part", "joint", "limit")}
    if len(set(pixels.values()) | {start}) != 6:
        raise RuntimeError("camera inspection produced duplicate views")
    counts = {name: sum(abs(a-b) > 4 for a, b in zip(start, rgb)) for name, rgb in pixels.items()}
    if min(counts.values()) < 1000:
        raise RuntimeError(f"no visible change {counts}")
    return dict(changed_channels=counts, reset_identical=True, sources_unchanged=True)


def run(out, terrain=False, regeneration=False, prefab=False, assets=False, movement=False, rig=False, reimport=False, orbit=False, rotation=False, machine=False):
    if sum((prefab, assets, movement, rig, reimport, orbit, rotation, machine, terrain or regeneration)) > 1:
        raise ValueError("choose a single fixture")
    rig = rig or reimport or orbit or rotation or machine  # two launches of the character fixture
    root = integrate.ROOT / "integrated"
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    signature = integrate.verify(root, info)
    out.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOWORK=str(root / "go.work"), CGO_ENABLED="0", GOFLAGS="-buildvcs=false",
               GOPROXY="off", GONOPROXY="none", GOENV="off", GOD3_GFX_BACKEND="vulkan",
               XDG_SESSION_TYPE="x11")
    for name in ("WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DISPLAY", "DBUS_SESSION_BUS_ADDRESS"):
        env.pop(name, None)
    with tempfile.TemporaryDirectory() as tmp:
        binary = Path(tmp) / "editor"
        project = Path(tmp) / "project"
        example = root / "editor-src/examples" / ("prefabs" if prefab else "minimal")
        if assets or rig:
            example = root / "editor-src/character/testdata"
        shutil.copytree(example, project)
        if reimport:
            (project / "mesh/guide.gltf").write_bytes(reexported_model(example))
        if assets:
            shutil.copyfile(project / "guide.character", project / "friend.character")
        extra = []
        if regeneration:
            extra = instrument(root, Path(tmp))
            path = project / "scenes/marker.scene"
            data = json.loads(path.read_text())
            components = data["entities"][0]["components"]
            components["world.transform"]["position"] = [7, 3, -2]
            components["world.editor_info"] = {"locked": True}
            path.write_text(json.dumps(data))
            shutil.copyfile(path, out / "manual.scene")
        subprocess.run(["go", "build", *extra, "-o", binary, "./editor-src/cmd/editor"], cwd=root, env=env, check=True)
        env.update(HOME=tmp, XDG_CONFIG_HOME=tmp, XDG_CACHE_HOME=tmp)
        for phase in (("edit", "reopen") if regeneration or prefab or movement or rig else ("",)):
            if orbit and phase == "reopen":
                (project / "mesh/guide.gltf").write_bytes(over_budget_model(example))
            child = (f"from transform_window import window, Path, sys; "
                     f"window(*map(Path, sys.argv[1:]), terrain={terrain}, "
                     f"regeneration={phase if regeneration else ''!r}, prefab={phase if prefab else ''!r}, "
                     f"assets={assets}, movement={phase if movement else ''!r}, rig={phase if rig else ''!r}, reimport={reimport}, orbit={orbit}, rotation={rotation}, machine={machine})")
            subprocess.run(["xvfb-run", "-a", "-s", "-screen 0 1280x800x24 -nolisten tcp",
                            sys.executable, "-B", "-c", child, binary, out, project],
                           cwd=Path(__file__).parent, env=env, check=True)
    if signature != integrate.verify(root, info):
        raise RuntimeError("selection changed during test")
    report = dict(selection=signature, display="Xvfb", backend="Vulkan", positions={})
    if terrain or regeneration:
        report["terrain"] = check_terrain(out)
    if regeneration:
        report["regeneration"] = check_regeneration(out)
    if prefab:
        report["prefab"] = check_prefab(out, example)
    if assets:
        report["assets"] = dict(cancel_preserved_sources=True, character_bindings=2,
                                moved="parts/wavy.gltf#HairA")
    if reimport:
        report["reimport"] = check_reimport(out, example)
    elif machine:
        report["machine"] = check_machine(out, example)
    elif rotation:
        report["rotation"] = check_rotation(out, example)
    elif orbit:
        report["orbit"] = check_orbit(out, example)
    elif rig:
        report["rig"] = check_rig(out, example)
    if movement:
        base = json.loads((example / "scenes/platform.scene").read_text())
        if json.loads((out / "undo.scene").read_text()) != base:
            raise RuntimeError("movement undo differs from original scene")
        profile = dict(speed=4, jump_speed=10, gravity=20, max_fall=20)
        player, = (e for e in base["entities"] if "physics.character" in e["components"])
        player["components"]["map2d.movement"] = profile
        if json.loads((out / "saved.scene").read_text()) != base:
            raise RuntimeError("expected only a movement edit on the player")
        player["components"]["map2d.movement"] = dict(profile, jump_speed=9.5)
        if json.loads((out / "one-step.scene").read_text()) != base:
            raise RuntimeError("expected one Undo to lower take-off to 9.5 m/s")
        report["movement"] = dict(profile=profile, first_undo=9.5, undo_after_reopen=True)
    for state in (() if terrain or regeneration or prefab or assets or movement or rig else ("moved", "undo")):
        entity = json.loads((out / (state + ".scene")).read_text())["entities"][0]
        report["positions"][state] = entity["components"]["world.transform"]["position"]
    (out / "comparison.json").write_text(json.dumps(report, indent=2) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--terrain", action="store_true", help="check terrain seed edit and undo")
    parser.add_argument("--regeneration", action="store_true", help="interrupt terrain uploads, undo, save and reopen")
    parser.add_argument("--prefab", action="store_true", help="review, promote, save, reopen and undo")
    parser.add_argument("--reimport", action="store_true", help="review, simulate, cancel, repair and reopen")
    parser.add_argument("--machine", action="store_true", help="save a mid-fade checkpoint and replay it after restarting Studio")
    parser.add_argument("--rotation", action="store_true", help="edit a rotation, mute body keys, save, reopen and undo")
    parser.add_argument("--orbit", action="store_true", help="orbit, focus, reset and exceed the triangle limit")
    parser.add_argument("--rig", action="store_true", help="edit a skeleton, play, save, reopen and undo")
    parser.add_argument("--movement", action="store_true", help="edit take-off, save, reopen and undo")
    parser.add_argument("--assets", action="store_true", help="cancel and then move a shared character part")
    args = parser.parse_args()
    run(args.out.resolve(), args.terrain, args.regeneration, args.prefab, args.assets, args.movement, args.rig, args.reimport, args.orbit, args.rotation, args.machine)
