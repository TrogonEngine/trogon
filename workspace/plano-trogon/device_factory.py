"""Build a local Platform device factory experiment, never editing the installed module."""

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

import integrate
import lifetime

PROBE = Path(__file__).resolve().parent / "probes/factory"
PLATFORM = "github.com/trogonengine/platform"


def inject(platform):
    def patch(file, changes):
        target = platform / file
        text = target.read_text()
        for old, new in changes:
            if text.count(old) != 1:
                raise ValueError("different Platform layout: " + old)
            text = text.replace(old, new)
        target.chmod(0o644)
        target.write_text(text)

    patch(
        "config.go",
        [
            (
                "type Config struct {",
                "type Config struct {\n DeviceFactory DeviceFactory",
            )
        ],
    )
    patch(
        "renderer.go",
        [
            (
                "type Renderer struct {",
                "type Renderer struct {\n factory DeviceFactory",
            ),
            (
                "optionalFeatures: cfg.OptionalFeatures,",
                "optionalFeatures: cfg.OptionalFeatures,\n factory: cfg.DeviceFactory,",
            ),
            (
                "r.device, err = r.adapter.RequestDevice(r.deviceDescriptor(r.adapter.Features()))",
                """
        request:=r.factory
        if request==nil { request=func(a *wgpu.Adapter,desc *wgpu.DeviceDescriptor)(*wgpu.Device,error){return a.RequestDevice(desc)} }
        r.device,err=request(r.adapter,r.deviceDescriptor(r.adapter.Features()))
        if err==nil && r.device==nil {err=errors.New("nil factory device")}""",
            ),
        ],
    )
    shutil.copyfile(PROBE / "hook.go.in", platform / "factory.go")


def run(out):
    out.mkdir(parents=True)
    src = integrate.ROOT / "integrated"
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    selection = integrate.verify(src, info)
    report = dict(selection=selection, runs={})
    with tempfile.TemporaryDirectory() as temp:
        root = Path(temp)
        work = root / "engine"
        shutil.copytree(src, work, ignore=shutil.ignore_patterns("consumers"))
        env = dict(
            os.environ,
            GOWORK=str(work / "go.work"),
            GOENV="off",
            GOPROXY="off",
            CGO_ENABLED="0",
            GOFLAGS="-buildvcs=false",
        )

        def go(*args):
            return subprocess.check_output(["go", *args], cwd=work, env=env, text=True)

        paths = {}
        hashes = integrate.sources(work)
        for module in (PLATFORM, lifetime.GPU):
            data = json.loads(go("list", "-m", "-json", module))
            name = module.rsplit("/", 1)[1]
            paths[module] = work / name
            if not data.get("Main") or Path(data["Dir"]) != paths[module]:
                raise ValueError("unexpected source for " + module)
            report[module] = hashes[name]
        inject(paths[PLATFORM])
        trace = lifetime.overlay(paths[lifetime.GPU], root)
        exe = root / "factory"
        go("build", trace, "-o", exe, PROBE / "main.go")
        for driver, adapter in lifetime.ADAPTERS.items():
            log = out / (driver + ".log")
            with log.open("wb") as stream:
                subprocess.run(
                    [
                        "xvfb-run",
                        "-a",
                        "-s",
                        "-screen 0 800x600x24 -nolisten tcp",
                        "timeout",
                        "60",
                        exe,
                    ],
                    cwd=root,
                    stdout=stream,
                    stderr=subprocess.STDOUT,
                    timeout=90,
                    check=True,
                    env=dict(
                        PATH=os.environ["PATH"],
                        HOME=temp,
                        XDG_SESSION_TYPE="x11",
                        XDG_RUNTIME_DIR=temp,
                        VK_DRIVER_FILES=f"/usr/share/vulkan/icd.d/{driver}_icd.x86_64.json",
                    ),
                )
            text = log.read_text()
            events = [
                json.loads(line) for line in text.splitlines() if line.startswith("{")
            ]
            counts = lifetime.objects(text)
            if (
                len(events) != 8
                or any(adapter not in row["Adapter"] for row in events)
                or counts["cycles"] != 8
                or counts["released"]["Device"] != 6
                or counts["released"]["SurfaceKHR"] != 4
                or counts["calls"]["QueuePresentKHR"] < 2
            ):
                raise ValueError((events, counts))
            report["runs"][driver] = dict(events=events, objects=counts)
    if selection != integrate.verify(src, info):
        raise ValueError("inputs changed")
    lifetime.save(out / "result.json", report)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    run(parser.parse_args().out.resolve())
