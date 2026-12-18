"""B26 diagnostic. Compare Linux RSS with glibc allocation totals across 96 windows."""

import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

import integrate
import lifetime


def parse(text, driver):
    rows = [
        (int(i), stage, int(kib))
        for i, stage, kib in re.findall(
            r"^SAMPLE (\d+) (\w+) VmRSS:\s+(\d+) kB$", text, re.M
        )
    ]
    totals = [
        (int(system), int(used))
        for system, used in re.findall(
            r"Total \(incl\. mmap\):\s+system bytes\s+=\s+(\d+)\s+in use bytes\s+=\s+(\d+)",
            text,
        )
    ]
    cycles = [
        json.loads(line.split("released ", 1)[1])
        for line in text.splitlines()
        if "released {" in line
    ]
    if (
        [c["index"] for c in cycles] != list(range(1, 97))
        or len({c["pid"] for c in cycles}) != 1
        or any(
            lifetime.ADAPTERS[driver] not in c["caps"]["Adapter"]
            or c["window"]["Presents"] < 1
            for c in cycles
        )
        or "--- PASS: TestVulkanWindowReopen " not in text
        or [(i, stage) for i, stage, _ in rows]
        != [(i, "closed") for i in (1, 16, 32, 48, 64, 80, 96)]
        + [(96, "go"), (96, "glibc")]
        or len(totals) != 8
    ):
        raise ValueError("incomplete allocation trial")
    values = [dict(cycle=i, stage=stage, rss_kib=kib) for i, stage, kib in rows]
    for row, (system, used) in zip(values[:7] + values[-1:], totals, strict=True):
        row.update(glibc_system_bytes=system, glibc_in_use_bytes=used)
    return values


def run(out):
    src = integrate.ROOT / "integrated"
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    report = dict(selection=integrate.verify(src, info), runs={})
    out.mkdir(parents=True)
    with tempfile.TemporaryDirectory() as temp:
        tmp = Path(temp)
        pkg = src / "trogon/cmd/internal/integration"
        test = pkg / "lifetime_linux_test.go"
        body = test.read_text()
        for old, new in (
            ("i <= 32", "i <= 96"),
            ("i == 32", "i == 96"),
            ("runtime.GC()", "runtime.GC()\n\t\tallocationSample(i)"),
        ):
            if body.count(old) != 1:
                raise ValueError("unexpected reopen test")
            body = body.replace(old, new)
        (tmp / "test.go").write_text(body)
        overlay = tmp / "overlay.json"
        overlay.write_text(
            json.dumps(
                {
                    "Replace": {
                        str(test): str(tmp / "test.go"),
                        str(pkg / "allocation_linux_test.go"): str(
                            lifetime.SOURCE.with_name("allocator.go.in")
                        ),
                    }
                }
            )
        )
        subprocess.run(
            [
                "go",
                "test",
                "-c",
                "-overlay",
                overlay,
                "-o",
                tmp / "test",
                "./trogon/cmd/internal/integration",
            ],
            cwd=src,
            check=True,
            env=dict(
                os.environ,
                GOWORK=str(src / "go.work"),
                GOENV="off",
                CGO_ENABLED="0",
                GOFLAGS="-buildvcs=false",
                GOPROXY="off",
            ),
        )
        for driver in lifetime.ADAPTERS:
            log = out / (driver + ".log")
            with log.open("wb") as stream:
                subprocess.run(
                    [
                        "xvfb-run",
                        "-a",
                        "-s",
                        "-screen 0 1280x800x24 -nolisten tcp",
                        sys.executable,
                        "-B",
                        lifetime.__file__,
                        "--private",
                        tmp / "test",
                        "-test.v",
                        "-test.timeout=300s",
                        "-test.run=^TestVulkanWindowReopen$",
                    ],
                    cwd=tmp,
                    stdout=stream,
                    stderr=subprocess.STDOUT,
                    check=True,
                    timeout=320,
                    env=dict(
                        PATH=os.environ["PATH"],
                        HOME=temp,
                        XDG_RUNTIME_DIR=temp,
                        XDG_SESSION_TYPE="x11",
                        TROGON_LIFETIME_X=temp,
                        TROGON_LIFETIME_MOVE="1",
                        GOD3_GFX_BACKEND="vulkan",
                        TROGON_LIFETIME="1",
                        VK_DRIVER_FILES=f"/usr/share/vulkan/icd.d/{driver}_icd.x86_64.json",
                    ),
                )
            report["runs"][driver] = parse(log.read_text(), driver)
    if integrate.verify(src, info) != report["selection"]:
        raise ValueError("source changed")
    lifetime.save(out / "result.json", report)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    run(parser.parse_args().out.resolve())
