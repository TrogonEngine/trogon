"""Repeat the Linux adapter lifetime failure, then test Trogon's actual render paths."""

import argparse
from collections import Counter
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

import integrate

HERE = Path(__file__).resolve().parent
SOURCE = HERE / "probes/lifetime/main.go"
PIN = "github.com/gogpu/wgpu"
GPU = "github.com/trogonengine/gpu"
RAW = ("original", "candidate")
TESTS = {
    "parity": "TestVulkanWindowMatchesHeadless",
    "headless": "TestVulkanReopen",
    "window": "TestVulkanWindowReopen",
    "recovery": "TestVulkanOpenRecovery",
}
ADAPTERS = {"nvidia": "NVIDIA", "lvp": "llvmpipe"}
KINDS = "Instance Device SwapchainKHR Image ImageView Fence Semaphore Buffer CommandPool DescriptorPool Sampler ShaderModule PipelineLayout DescriptorSetLayout RenderPass Framebuffer".split()


def traced(source):
    # Build-only overlay. Log successful creations by native handle and log
    # destroys after the binding returns. No injected waits or extra releases.
    events = {}
    for kind in KINDS:
        events["Create" + kind] = ("+", kind)
        events["Destroy" + kind] = ("-", kind)
    for api in ("Xcb", "Xlib", "Wayland"):
        events["Create" + api + "SurfaceKHR"] = ("+", "SurfaceKHR")
    events["DestroySurfaceKHR"] = ("-", "SurfaceKHR")
    for f in (
        "QueueSubmit",
        "QueueSubmit2",
        "QueuePresentKHR",
        "DeviceWaitIdle",
        "QueueWaitIdle",
        "EnumeratePhysicalDevices",
    ):
        events[f] = ("=", f)
    body = source.replace("package vk\n", 'package vk\nimport ("fmt"; "os")\n', 1)
    for name, (op, kind) in events.items():
        match = re.search(
            r"func \(c \*Commands\) " + name + r"\(([^)]*)\)( Result)? {", body
        )
        if not match:
            raise ValueError("missing command " + name)
        params = [arg.split()[0] for arg in match[1].split(",")]
        call = "c.trace" + name + "(" + ",".join(params) + ")"
        if op == "+":
            extra = (
                ",pCreateInfo.PresentMode,pCreateInfo.ImageExtent.Width,pCreateInfo.ImageExtent.Height"
                if kind == "SwapchainKHR"
                else ""
            )
            action = f'r:={call};if r==0 {{fmt.Fprintln(os.Stderr,"VK + {kind}",uint64(*{params[-1]}){extra})}} else {{fmt.Fprintln(os.Stderr,"VK ! {kind}",int32(r))}};return r'
        elif op == "-":
            action = (
                f'{call};fmt.Fprintln(os.Stderr,"VK - {kind}",uint64({params[-2]}))'
            )
        else:
            action = (
                f'r:={call};fmt.Fprintln(os.Stderr,"VK = {name}",int32(r));return r'
            )
        old = match[0]
        body = body.replace(
            old,
            old
            + "\n"
            + action
            + "\n}\n"
            + old.replace(") " + name + "(", ") trace" + name + "("),
            1,
        )
    return body


def overlay(root, folder):
    original = root / "internal/hal/vulkan/vk/commands_gen.go"
    path = folder / "traced.go"
    path.write_text(traced(original.read_text()))
    # Device destruction bypasses the generated binding during partial init.
    adapter = original.parents[1] / "adapter.go"
    hook = "_, _ = ffi.CallFunction(&vk.SigVoidHandlePtr, proc, nil, args[:])"
    text = adapter.read_text()
    if text.count(hook) != 1:
        raise ValueError("device release path changed")
    aux = folder / "destroy.go"
    aux.write_text(
        text.replace('"fmt"', '"fmt"; "os"', 1).replace(
            hook,
            '_, err := ffi.CallFunction(&vk.SigVoidHandlePtr, proc, nil, args[:]); if err!=nil {panic(err)}; fmt.Fprintln(os.Stderr,"VK - Device",uint64(device))',
        )
    )
    mapping = folder / "overlay.json"
    mapping.write_text(
        json.dumps({"Replace": {str(original): str(path), str(adapter): str(aux)}})
    )
    return "-overlay=" + str(mapping)


def move():
    import ctypes as c

    x = c.CDLL("libX11.so.6")
    x.XOpenDisplay.restype = c.c_void_p
    x.XDefaultRootWindow.restype = c.c_ulong
    display = c.c_void_p(x.XOpenDisplay(None))
    if not display:
        raise RuntimeError("display unavailable")
    root = c.c_ulong(x.XDefaultRootWindow(display))
    children = c.POINTER(c.c_ulong)()
    parent, actual, count = c.c_ulong(), c.c_ulong(), c.c_uint()
    try:
        if not x.XQueryTree(
            display,
            root,
            c.byref(actual),
            c.byref(parent),
            c.byref(children),
            c.byref(count),
        ):
            raise RuntimeError("cannot inspect window")
        for child in children[: count.value]:
            win = c.c_ulong(child)
            title = c.c_char_p()
            if not x.XFetchName(display, win, c.byref(title)):
                continue
            match = title.value == b"Trogon Vulkan lifetime"
            x.XFree(title)
            if not match:
                continue

            def origin():
                a, b = c.c_int(), c.c_int()
                if not x.XTranslateCoordinates(
                    display, win, root, 0, 0, c.byref(a), c.byref(b), c.byref(actual)
                ):
                    raise RuntimeError("cannot translate window")
                return a.value, b.value

            start = origin()
            dest = (85, 93) if start != (85, 93) else (155, 115)
            x.XMoveWindow(display, win, *dest)
            x.XSync(display, 0)
            end = origin()
            if dest != end:
                raise ValueError((start, end))
            print("moved", *start, *end, flush=True)
            return
        raise RuntimeError("probe window not found")
    finally:
        if children:
            x.XFree(children)
        x.XCloseDisplay(display)


def private(cmd):
    if (
        os.environ.get("TROGON_LIFETIME_X") != os.getcwd()
        or os.environ.get("HOME") != os.getcwd()
    ):
        raise ValueError("private test display required")
    with subprocess.Popen(
        cmd,
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
    ) as proc:
        try:
            for line in proc.stdout:
                print(line, end="", flush=True)
                if line.strip() == "move-window":
                    move()
                    print("moved", file=proc.stdin, flush=True)
        finally:
            proc.stdin.close()
        return proc.wait()


def objects(text):
    live = set()
    created = Counter()
    calls = Counter()
    chains = []
    dirty = False
    episodes = 0
    moved = stale = rebuilt = False
    for line in text.splitlines():
        if line.startswith("moved "):
            moved = True
        if not line.startswith("VK "):
            continue
        _, op, kind, value, *extra = line.split()
        key = (kind, int(value))
        if op == "+":
            if key in live or key[1] == 0:
                raise ValueError("invalid creation " + line)
            created[kind] += 1
            live.add(key)
            if kind == "SwapchainKHR":
                chains.append(list(map(int, extra)))
                if moved and chains[-1][1:] == [240, 156]:
                    rebuilt = True
        elif op == "-":
            if key not in live or (kind == "Device" and dirty):
                raise ValueError("unmatched or busy release " + line)
            live.remove(key)
            if kind == "Instance":
                if moved or stale:
                    raise ValueError("no successful presentation after resize")
                if live:
                    raise ValueError(f"still live at instance release: {live}")
                episodes += 1
        elif (
            op == "="
            and kind == "QueuePresentKHR"
            and value in ("-1000001004", "1000001003")
        ):
            # VK_ERROR_OUT_OF_DATE_KHR / VK_SUBOPTIMAL_KHR can be returned
            # for the old surface during a move. Require a new swapchain,
            # followed by a successful present before this window closes.
            if not moved or rebuilt:
                raise ValueError("unexpected stale swapchain")
            calls["resize_present_" + value] += 1
            dirty = stale = True
        elif op == "=" and value == "0":
            calls[kind] += 1
            if kind == "QueuePresentKHR" and rebuilt:
                moved = stale = rebuilt = False
            if kind in ("QueuePresentKHR", "QueueSubmit", "QueueSubmit2"):
                dirty = True
            elif kind == "DeviceWaitIdle":
                dirty = False
        else:
            raise ValueError("Vulkan call failed: " + line)
    if live or dirty or not episodes:
        raise ValueError(f"unbalanced trace: {episodes}, {live}, pending={dirty}")
    return dict(
        released=created,
        cycles=episodes,
        calls=calls,
        swapchains=chains,
        live_at_end=len(live),
        queue_pending=dirty,
    )


def assess(text, mode, driver, code, trace):
    if (
        code
        or f"--- PASS: {TESTS[mode]} " not in text
        or "SKIP" in text
        or ADAPTERS[driver] not in text
    ):
        raise ValueError(f"{mode} did not pass on {driver}")
    if "cannot allocate memory in static TLS block" in text:
        raise ValueError("driver TLS failure")
    result = {}
    if mode in ("headless", "window"):
        cycles = [
            json.loads(s.split("released ", 1)[1])
            for s in text.splitlines()
            if "released {" in s
        ]
        if [o["index"] for o in cycles] != list(range(1, 33)) or len(
            {o["pid"] for o in cycles}
        ) != 1:
            raise ValueError("incomplete or restarted")
        if any(
            ADAPTERS[driver] not in o["caps"]["Adapter"]
            or o["caps"]["Backend"] != "vulkan"
            for o in cycles
        ):
            raise ValueError("different adapter")
        if mode == "window" and (
            len(re.findall(r"^moved \d+ \d+ \d+ \d+$", text, re.M)) != 2
            or any(
                o["window"]["Presents"] < 1 or o["window"]["Scale"] <= 0 for o in cycles
            )
        ):
            raise ValueError("missing move or presentation")
        result["caps"] = cycles[0]["caps"]
        result["cycles"] = [{k: v for k, v in o.items() if k != "caps"} for o in cycles]
    if trace:
        counts = objects(text)
        if mode in ("headless", "window"):
            if (
                counts["cycles"] != 32
                or counts["released"]["Device"] != 32
                or counts["calls"]["DeviceWaitIdle"] < 32
            ):
                raise ValueError("missing device lifetimes")
            if mode == "window":
                if (
                    counts["released"]["SurfaceKHR"] != 32
                    or counts["calls"]["QueuePresentKHR"] < 32
                    or sum(c[1:] == [240, 156] for c in counts["swapchains"]) < 2
                ):
                    raise ValueError("missing surface recreation")
        result["trace"] = counts
    return result


def save(path, data):
    path.write_text(json.dumps(data, indent=2, sort_keys=True) + "\n")


def build(src, root, out, env):
    pkg = "./trogon/cmd/internal/integration"

    def go(cwd, *args, work="off"):
        return subprocess.check_output(
            ["go", *args], cwd=cwd, env=dict(env, GOWORK=str(work)), text=True
        ).strip()

    # All Go edits, including module replacements and binding overlays, are in this copy.
    workspace = root / "workspace"
    shutil.copytree(src, workspace, ignore=shutil.ignore_patterns("consumers"))
    work = workspace / "go.work"
    go(workspace, "test", "-c", "-o", root / "engine", pkg, work=work)
    go(workspace, "build", "-o", root / "candidate", SOURCE, work=work)
    selected = json.loads(go(workspace, "list", "-m", "-json", GPU, work=work))
    old = root / "original-build"
    old.mkdir()
    (old / "go.mod").write_text(
        f"module probe.local/instance\n\ngo 1.27.0\n\nrequire {PIN} v0.35.6\n"
    )
    (old / "main.go").write_text(SOURCE.read_text().replace(GPU, PIN))
    go(old, "build", "-mod=mod", "-o", root / "original", ".")
    pin = json.loads(go(old, "list", "-m", "-json", PIN))
    for name, module in (("original", pin), ("candidate", selected)):
        if name == "original":
            base = root / (name + "-source")
            shutil.copytree(module["Dir"], base)
        else:
            base = workspace / "gpu"
            if Path(module["Dir"]) != base or not module["Main"]:
                raise ValueError("the probe must use the integrated GPU module")
        hooks = root / (name + "-overlay")
        hooks.mkdir()
        flag = overlay(base, hooks)
        if name == "candidate":
            go(
                workspace,
                "test",
                flag,
                "-c",
                "-o",
                root / "engine-trace",
                pkg,
                work=work,
            )
            go(
                workspace,
                "build",
                flag,
                "-o",
                root / "candidate-trace",
                SOURCE,
                work=work,
            )
        else:
            go(old, "mod", "edit", "-replace", PIN + "=" + str(base))
            go(old, "build", flag, "-o", root / "original-trace", ".")
    for name in ("engine", "original", "candidate"):
        (out / (name + ".modules")).write_text(
            go(root, "version", "-m", root / name) + "\n"
        )
    return {
        "original": pin["Version"],
        "candidate": json.loads((src / "selection.json").read_text())["sources"]["gpu"],
    }


def run(out, src):
    out.mkdir(parents=True, exist_ok=False)
    signature = json.loads((src / "selection.json").read_text())["sha256"]
    sources = integrate.sources(src)
    if sources != json.loads((src / "selection.json").read_text())["sources"]:
        raise ValueError("stale revision")
    report = dict(
        selection=signature,
        results={},
        errors={},
        probe=hashlib.sha256(SOURCE.read_bytes()).hexdigest(),
    )
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        env = dict(
            os.environ,
            GOENV="off",
            CGO_ENABLED="0",
            GOPROXY="off",
            GOFLAGS="-buildvcs=false",
        )
        report["versions"] = build(src, root, out, env)
        for driver in ADAPTERS:
            icd = Path(f"/usr/share/vulkan/icd.d/{driver}_icd.x86_64.json")
            if not icd.is_file():
                raise FileNotFoundError(icd)
            env = dict(
                PATH=os.environ["PATH"],
                HOME=tmp,
                XDG_RUNTIME_DIR=tmp,
                XDG_SESSION_TYPE="x11",
                VK_DRIVER_FILES=str(icd),
                VK_LOADER_DEBUG="error,warn",
                TROGON_LIFETIME="1",
                GOD3_GFX_BACKEND="vulkan",
                TROGON_LIFETIME_X=tmp,
                TROGON_LIFETIME_MOVE="1",
            )
            for suffix in ("", "-trace"):
                for mode in [*RAW, *TESTS]:
                    name = driver + "-" + mode + suffix
                    print(name, flush=True)
                    log = out / (name + ".log")
                    command = (
                        [root / (mode + suffix)]
                        if mode in RAW
                        else [
                            root / ("engine" + suffix),
                            "-test.v",
                            "-test.count=1",
                            "-test.timeout=150s",
                            "-test.run=^" + TESTS[mode] + "$",
                        ]
                    )
                    if mode in ("parity", "window", "recovery"):
                        command = [
                            "xvfb-run",
                            "-a",
                            "-s",
                            "-screen 0 1280x800x24 -nolisten tcp",
                            sys.executable,
                            "-B",
                            __file__,
                            "--private",
                            *command,
                        ]
                    with log.open("wb") as stream:
                        code = subprocess.run(
                            command,
                            cwd=root,
                            env=env,
                            stdout=stream,
                            stderr=subprocess.STDOUT,
                            timeout=180,
                        ).returncode
                    text = log.read_text()
                    try:
                        if mode in RAW:
                            rows = [
                                json.loads(s)
                                for s in text.splitlines()
                                if s.startswith("{")
                            ]
                            end = [r for r in rows if r["phase"] == "released"]
                            if (
                                not end
                                or [r["index"] for r in end]
                                != list(range(1, len(end) + 1))
                                or len({r["pid"] for r in rows}) != 1
                                or ADAPTERS[driver] not in end[0]["adapter"]["Name"]
                            ):
                                raise ValueError("invalid adapter probe")
                            failed = end[-1].get("error")
                            if not (
                                (not code and not failed and len(end) == 32)
                                or (
                                    code == 1
                                    and failed
                                    and "cannot allocate memory in static TLS block"
                                    in text
                                    and driver == "nvidia"
                                    and mode == "original"
                                )
                            ):
                                raise ValueError("unexpected raw driver result")
                            result = dict(
                                code=code,
                                first_failure=end[-1]["index"] if failed else None,
                                last=end[-1],
                                static_tls="cannot allocate memory in static TLS block"
                                in text,
                            )
                            if suffix:
                                # The failed call may never return an instance.
                                result["trace"] = objects(
                                    "\n".join(
                                        line
                                        for line in text.splitlines()
                                        if not line.startswith("VK ! Instance ")
                                    )
                                )
                                if result["trace"]["cycles"] != len(end) - int(
                                    bool(failed)
                                ):
                                    raise ValueError("raw release count")
                        else:
                            result = assess(text, mode, driver, code, bool(suffix))
                            if (
                                mode == "window"
                                and result["caps"]
                                != report["results"][driver + "-headless" + suffix][
                                    "caps"
                                ]
                            ):
                                raise ValueError(
                                    "different headless and window capabilities"
                                )
                        report["results"][name] = result
                    except (ValueError, KeyError) as error:
                        report["errors"][name] = str(error)
                    save(out / "partial.json", report)
    if sources != integrate.sources(src):
        raise ValueError("source changed")
    save(out / "result.json", report)
    if report["errors"]:
        raise ValueError(report["errors"])


if __name__ == "__main__":
    if sys.argv[1:2] == ["--private"]:
        sys.exit(private(sys.argv[2:]))
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--source", type=Path, default=integrate.ROOT / "integrated")
    args = parser.parse_args()
    run(args.out.resolve(), args.source.resolve())
