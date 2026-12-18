"""B25. Compare Waterworks references and isolate AO changes in a throwaway workspace."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile

import numpy as np
from PIL import Image
import integrate

SCENES = {
    "room": "m2-room-probe",
    "room-noprobe": "m2-room-noprobe",
    "gi": "m3-gi",
    "error": "m2-error-fixed",
}
DRIVERS = {"nvidia": "NVIDIA", "lvp": "llvmpipe"}
# Read the same settled frame after its normal passes. Preserve the hot reload
# image before the second, intentionally broken material creates a new renderer.
READBACK = """
 if dir:=os.Getenv("REPORT_B25");dir!="" {
  for _,item:=range []struct{name string; tex gfx.TextureID; size uint32}{
   {"depth",t.depth,4},{"ao",t.ao,4},{"hdr",t.hdr,8},
  }{
   if item.name=="ao" && !t.aoOn {continue}
   // Depth copies require the entire subresource. Crop the padded
   // allocation back to the actual viewport after readback.
   raw:=make([]byte,item.size*t.bw*t.bh)
   if err:=r.dev.ReadTexture(item.tex,raw);err!=nil{return err}
   stride,pitch:=item.size*t.w,item.size*t.bw
   for y:=range t.h {copy(raw[y*stride:(y+1)*stride],raw[y*pitch:])}
   if err:=os.WriteFile(dir+"/"+item.name+".bin",raw[:stride*t.h],0600);err!=nil{return err}
  }
 }
"""


def change(path, old, new):
    text = path.read_text()
    if text.count(old) != 1:
        raise ValueError((path, old))
    path.write_text(text.replace(old, new))


def instrument(render):
    change(
        render / "targets.go",
        "depthUsage := gfx.TextureRenderTarget",
        "depthUsage := gfx.TextureRenderTarget | gfx.TextureCopySrc",
    )
    change(
        render / "targets.go",
        "rt := gfx.TextureRenderTarget | gfx.TextureSampled\n\tif r.msaa()",
        "rt := gfx.TextureRenderTarget | gfx.TextureSampled | gfx.TextureCopySrc\n\tif r.msaa()",
    )
    # The device API deliberately rejects depth. Limit this readback to the
    # diagnostic binary, Depth32Float and single-sample textures.
    submit = render / "wgpu/submit.go"
    change(
        submit,
        "bpp == 0 || t.format.IsDepth() || t.layers > 1",
        "bpp == 0 || (t.format.IsDepth() && t.format!=gfx.FormatDepth32Float) || t.layers > 1",
    )
    change(
        submit,
        "enc.CopyTextureToBuffer(t.t, staging,",
        """var aspect gputypes.TextureAspect
    if t.format.IsDepth(){aspect=gputypes.TextureAspectDepthOnly}
    enc.CopyTextureToBuffer(t.t, staging,""",
    )
    change(
        submit,
        "gw.ImageCopyTexture{Texture: t.t},",
        "gw.ImageCopyTexture{Texture: t.t,Aspect:aspect},",
    )
    change(render / "render.go", '"log/slog"', '"log/slog"\n "os"')
    change(
        render / "render.go",
        "return gfx.ReadPixelsRegion(r.dev, t.out,",
        READBACK + "return gfx.ReadPixelsRegion(r.dev, t.out,",
    )


def pixels(path):
    with Image.open(path) as img:
        if img.size != (256, 144):
            raise ValueError(path)
        return np.asarray(img.convert("RGBA"), dtype=np.int16)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def draw_diff(path, delta):
    amp = np.clip(delta.astype(float) * 8, 0, 255).astype(np.uint8)
    img = Image.fromarray(amp)
    img.resize((1024, 576), Image.Resampling.NEAREST).save(path)


def compare(a, b, out):
    out.mkdir()
    report = {}
    for name, dtype, n in [
        ("depth", "<f4", 1),
        ("ao", "u1", 4),
        ("hdr", "<f2", 4),
        ("final", None, 4),
    ]:

        def read(folder):
            if not dtype:
                return pixels(folder / "current.png")
            file = folder / (name + ".bin")
            if name == "ao" and not file.exists():
                return None
            return np.fromfile(file, dtype=dtype).reshape((144, 256, n)).astype(float)

        first, second = read(a), read(b)
        if first is None and second is None:
            report[name] = "disabled"
            continue
        if (
            first is None
            or second is None
            or not np.isfinite(first).all()
            or not np.isfinite(second).all()
        ):
            raise ValueError((out, name))
        delta = np.abs(first - second).max(axis=2)
        threshold = {"depth": 1e-6, "ao": 8, "hdr": 0.015625, "final": 8}[name]
        report[name] = dict(
            unequal=int(np.sum(delta > 0)),
            threshold=threshold,
            over=int(np.sum(delta > threshold)),
            max=float(delta.max()),
        )
        if name == "depth":
            report[name]["different_coverage"] = int(
                np.sum((first > 0) != (second > 0))
            )
        if name == "ao":
            report[name]["contact_changed"] = int(
                np.sum(first[:, :, 1] != second[:, :, 1])
            )
        draw_diff(
            out / (name + ".png"), delta * (255 if dtype in ("<f2", "<f4") else 1)
        )
    return report


def collect(exe, cmd, driver, scene, folder, env, reference):
    folder.mkdir(parents=True)
    name = SCENES[scene]
    pattern = (
        "^TestGoldenM2$/^vulkan$/^" + scene + "$"
        if scene != "error"
        else "^TestGoldenErrorMaterial$/^vulkan$"
    )
    icd = "/usr/share/vulkan/icd.d/" + driver + "_icd.x86_64.json"
    log = folder / "output.log"
    with log.open("wb") as stream:
        code = subprocess.run(
            [
                exe,
                "-test.v",
                "-test.count=1",
                "-test.run=" + pattern,
                "-test.timeout=120s",
            ],
            cwd=cmd,
            env=dict(
                env,
                VK_DRIVER_FILES=icd,
                GOD3_GOLDEN_REQUIRE="1",
                GOD3_GOLDEN_BACKENDS="vulkan",
                GOD3_GOLDEN_OUT=str(folder),
                REPORT_B25=str(folder),
                GOD3_GOLDEN_DEBUG="0",
            ),
            stdout=stream,
            stderr=subprocess.STDOUT,
            timeout=140,
        ).returncode
    text = log.read_text()
    hit = re.search(
        r"vulkan "
        + name
        + r" vs golden: (\d+) pixels differ, (\d+) by more than 8, largest channel difference (\d+), SSIM ([0-9.]+)",
        text,
    )
    if not hit or "SKIP" in text or DRIVERS[driver] not in text:
        raise ValueError(log)
    src = folder / "current.png"
    a, b = pixels(reference), pixels(src)
    delta = np.abs(a - b).max(axis=2)
    changed, over, maximum, ssim = hit.groups()
    if (int(changed), int(over), int(maximum)) != (
        int(np.sum(delta > 0)),
        int(np.sum(delta > 8)),
        int(np.max(delta)),
    ):
        raise ValueError("pixel counts disagree: " + str(log))
    accepted = int(over) <= 36 and float(ssim) >= 0.990
    if code != int(not accepted) or (
        code and "differs from the golden image " + name not in text
    ):
        raise ValueError("unexpected failure: " + str(log))
    draw_diff(folder / "difference.png", delta)
    return dict(
        sha256=digest(src),
        reference=digest(reference),
        changed=int(changed),
        over=int(over),
        maximum=int(maximum),
        ssim=float(ssim),
        passed=accepted,
        adapter=re.search(r"adapter: (.+)", text)[1],
    )


def run(out, src):
    out.mkdir(parents=True)
    selection = json.loads((src / "selection.json").read_text())
    if selection["sources"] != integrate.sources(src):
        raise ValueError("stale selection")
    result = dict(selection=selection["sha256"], runs={}, comparisons={}, failed=[])
    env = dict(
        os.environ,
        CGO_ENABLED="0",
        GOPROXY="off",
        GOENV="off",
        GOFLAGS="-buildvcs=false",
    )
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        work = root / "workspace"
        shutil.copytree(src, work)
        project = work / "consumers/waterworks"
        cmd = project / "cmd/headless"
        render = work / "render"
        env["GOWORK"] = str(work / "consumers/go.work")
        refs = project / "testdata/golden"
        reviewed = json.loads((refs / "reviews.json").read_text())["images"]
        for name in SCENES.values():
            if reviewed[name + ".png"] != digest(refs / (name + ".png")):
                raise ValueError("unreviewed reference " + name)
        change(
            cmd / "golden_test.go",
            "ref := readGolden(t, backend, name)",
            """if dir:=os.Getenv("REPORT_B25");dir!=""{
         writePNG(t,filepath.Join(dir,"current.png"),img)
         t.Setenv("REPORT_B25","")
        }
        ref := readGolden(t, backend, name)""",
        )
        for variant in ("regular", "targets", "open-edges"):
            if variant == "targets":
                instrument(render)
            elif variant == "open-edges":
                # Negative control changes only the scene setting. Leave
                # open scenes and the instrumented renderer alone.
                for file in ("scenes.go", "gi_scene.go"):
                    change(
                        work / "trogon/headless" / file,
                        "ClampToEdge: true",
                        "ClampToEdge: false",
                    )
            exe = root / variant
            subprocess.run(
                ["go", "test", "-c", "-o", exe, "./cmd/headless"],
                env=env,
                cwd=project,
                check=True,
            )
            for driver in DRIVERS:
                for scene, name in SCENES.items():
                    key = driver + "/" + scene
                    path = variant + "/" + key
                    print(path, flush=True)
                    row = collect(
                        exe, cmd, driver, scene, out / path, env, refs / (name + ".png")
                    )
                    result["runs"][path] = row
                    if variant == "regular" and not row["passed"]:
                        result["failed"].append(key)
                    if variant == "targets" and row != result["runs"]["regular/" + key]:
                        raise ValueError("instrumentation changed " + key)
        for scene in SCENES:
            for name, first, second in [
                ("drivers", "targets/lvp", "targets/nvidia"),
                ("drivers-open-edges", "open-edges/lvp", "open-edges/nvidia"),
                ("nvidia-ao", "targets/nvidia", "open-edges/nvidia"),
                ("lvp-ao", "targets/lvp", "open-edges/lvp"),
            ]:
                key = name + "-" + scene
                result["comparisons"][key] = compare(
                    out / first / scene, out / second / scene, out / key
                )
    for driver in DRIVERS:
        for scene in SCENES:
            delta = result["comparisons"][driver + "-ao-" + scene]
            if delta["depth"]["unequal"] or delta["ao"]["contact_changed"]:
                raise ValueError("AO policy changed depth or contact shadows")
            if scene == "error":
                if delta["final"]["unequal"]:
                    raise ValueError("AO policy leaked into the open scene")
            elif not delta["ao"]["over"] or not delta["final"]["over"]:
                raise ValueError("indoor AO setting has no effect")
    (out / "result.json").write_text(json.dumps(result, indent=2) + "\n")
    if result["failed"]:
        raise SystemExit("Unresolved comparisons: " + ", ".join(result["failed"]))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("out", type=Path)
    p.add_argument("--source", type=Path, default=integrate.ROOT / "integrated")
    args = p.parse_args()
    run(args.out.resolve(), args.source.resolve())
