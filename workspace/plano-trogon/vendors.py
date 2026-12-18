"""Run R10 on selected Linux Vulkan ICDs. A missing adapter or test never passes."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import subprocess
import tempfile

from PIL import Image
import integrate
import lifetime
import waterworks

VENDORS = {"intel": 0x8086, "radeon": 0x1002, "nvidia": 0x10DE, "lvp": 0x10005}
DEVICE = (
    "TestGrantedCapabilities",
    "TestComputeDrivesIndirectDraw",
    "TestDeviceDrawsAndReadsBack",
    "TestVulkanCrossBitCount",
)
ROUTES = (
    "TestGoldenDepotSkinned",
    "TestGoldenStoreDrawBudget",
    "TestGoldenPumpSteam",
    "TestGoldenRouteLectern",
)
SCENES = (
    "pbr",
    "shadows",
    "room",
    "room-noprobe",
    "textures",
    "lighting",
    "lighting-rt",
    "gi",
    "clusters",
)
PROBE = Path(__file__).parent.resolve() / "probes/vendor_gpu/main.go"


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def validate_tests(log, names):
    passed = re.findall(r"^\s*--- PASS: (\S+) ", log, re.M)
    if (
        set(passed) != set(names)
        or len(passed) != len(names)
        or re.search(r"--- (FAIL|SKIP):", log)
    ):
        raise ValueError(f"unexpected test results {passed}")


def identity(log, caps, count):
    selected = re.findall(
        r'^(?:[ \t]*adapter: |[ \t]*[^ ]*.go:[0-9]+: )?backend=(\w+) type=\S+ adapter="([^"]+)" driver="([^"]+)"',
        log,
        re.M,
    )
    if selected != [("vulkan", caps["Adapter"], caps["Driver"])] * count:
        raise ValueError(f"adapter mismatch {selected}")


def image_hash(path, size):
    with Image.open(path) as im:
        if im.format != "PNG" or im.size != size or im.convert("RGB").getcolors(1):
            raise ValueError(f"wrong image or solid colour {path}")
        im.load()
    return digest(path)


def exercise(root, env, work, cmd, driver, out, record):
    out.mkdir()
    icd = Path("/usr/share/vulkan/icd.d") / (driver + "_icd.x86_64.json")
    record["icd"] = str(icd)
    record["icd_sha256"] = digest(icd)
    env = dict(env, VK_DRIVER_FILES=str(icd), GOD3_GOLDEN_OUT=str(out))

    def run(name, args, cwd=cmd):
        print(driver, name, flush=True)
        path = out / (name + ".log")
        with path.open("wb") as f:
            subprocess.run(
                args,
                cwd=cwd,
                env=env,
                timeout=200,
                check=True,
                stdout=f,
                stderr=subprocess.STDOUT,
            )
        return path.read_text()

    reports = [
        json.loads(line) for line in run("blend", [root / "probe", out]).splitlines()
    ]
    details = record["device"] = reports[0]
    caps = details["caps"]
    if (
        caps["Backend"] != "vulkan"
        or caps["VendorID"] != VENDORS[driver]
        or not caps["Driver"]
        or not caps["Adapter"]
    ):
        raise ValueError("wrong Vulkan device")
    modes = ["loop", "multi"] if details["multi_draw"] else ["loop"]
    if reports[1:] != [dict(mode=m, pixels=8192) for m in modes]:
        raise ValueError("incomplete draw probe")
    hashes = record["images"] = {
        m: image_hash(out / (m + ".png"), (128, 64)) for m in modes
    }
    if len(set(hashes.values())) != 1:
        raise ValueError("indirect images differ")

    def tests(exe, name, names, count, suffix="", extra=()):
        pattern = "^(" + "|".join(names) + ")$" + suffix
        log = run(
            name,
            [root / exe, "-test.v", "-test.timeout=180s", "-test.run=" + pattern],
            work if exe == "device" else cmd,
        )
        validate_tests(log, (*names, *extra))
        identity(log, caps, count)
        record[name] = list(names) + list(extra)

    tests("device", "device_tests", DEVICE, 1)
    tests(
        "gold",
        "routes",
        ROUTES,
        5,
        extra=(
            "TestGoldenStoreDrawBudget/aisle6",
            "TestGoldenStoreDrawBudget/vestibule",
        ),
    )
    for scene in ("depot", "textures"):
        spec = (
            ["-scene", scene]
            if scene == "textures"
            else ["-route", "../../testdata/captures/depot.json"]
        )
        path = out / (scene + ".png")
        output = run(
            scene,
            [
                root / "headless",
                "-backend",
                "vulkan",
                "-width",
                "320",
                "-height",
                "180",
                "-frames",
                "1",
                "-out",
                path,
                *spec,
            ],
        )
        identity(output, caps, 1)
        hashes[scene] = image_hash(path, (320, 180))
    if details["bc"]:
        tests(
            "gold",
            "bc_decode",
            ("TestGoldenBCDecode",),
            2,
            "/^vulkan$",
            ("TestGoldenBCDecode/vulkan",),
        )
    tests(
        "gold",
        "scenes",
        ("TestGoldenM2",),
        len(SCENES),
        "/^vulkan$",
        tuple("TestGoldenM2/vulkan/" + s for s in SCENES),
    )
    if not details["bc"] or not details["multi_draw"]:
        raise ValueError("reduced path only, full hardware coverage unavailable")
    record["passed"] = True


def run(out, drivers):
    src = integrate.ROOT / "integrated"
    work = src / "consumers"
    cmd = work / "waterworks/cmd/headless"
    out.mkdir(parents=True)
    report = dict(
        system=platform.platform(),
        selection=waterworks.verify(src),
        probe=digest(PROBE),
        runs={},
    )
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)

        def build(cwd, workspace, *args):
            env = dict(
                os.environ,
                CGO_ENABLED="0",
                GOENV="off",
                GOPROXY="off",
                GOFLAGS="-buildvcs=false",
                GOWORK=str(workspace / "go.work"),
            )
            subprocess.run(["go", *args], cwd=cwd, env=env, check=True)

        build(src, src, "build", "-o", root / "probe", PROBE)
        build(src, src, "test", "-c", "-o", root / "device", "./render/wgpu")
        build(cmd, work, "test", "-c", "-o", root / "gold", ".")
        build(cmd, work, "build", "-o", root / "headless", ".")
        for driver in drivers:
            home = root / driver
            home.mkdir()
            env = dict(
                HOME=str(home),
                PATH=os.environ["PATH"],
                XDG_RUNTIME_DIR=str(home),
                GOD3_GFX_BACKEND="vulkan",
                GOD3_GOLDEN_REQUIRE="1",
                GOD3_GOLDEN_BACKENDS="vulkan",
            )
            record = report["runs"][driver] = dict(passed=False)
            try:
                exercise(
                    root, env, src / "render/wgpu", cmd, driver, out / driver, record
                )
            except (
                ValueError,
                OSError,
                subprocess.SubprocessError,
                KeyError,
                IndexError,
            ) as exc:
                record["error"] = str(exc)
            lifetime.save(out / "partial.json", report)
    if report["selection"] != waterworks.verify(src):
        raise ValueError("changed inputs")
    lifetime.save(out / "result.json", report)
    if any(not r["passed"] for r in report["runs"].values()):
        raise SystemExit("incomplete vendor coverage, see result.json")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("out", type=Path)
    p.add_argument("drivers", nargs="+", choices=VENDORS)
    a = p.parse_args()
    run(a.out.resolve(), list(dict.fromkeys(a.drivers)))
