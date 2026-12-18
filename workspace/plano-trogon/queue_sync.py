"""Validate mixed offscreen and swapchain Vulkan submissions in a private X11 session."""

import argparse
from collections import Counter
import hashlib
from itertools import product
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

import integrate
import lifetime

SOURCE = Path("trogon/cmd/internal/integration/mixed_linux_test.go")
LAYER = "VK_LAYER_KHRONOS_validation"
SETTINGS = """khronos_validation.validate_sync = true
khronos_validation.syncval_submit_time_validation = true
khronos_validation.report_flags = error,warn,info,perf
"""
# Wrap the generated calls only in the traced binary. Record the actual Vulkan
# arguments, never a flag from the renderer describing what it meant to submit.
CALLS = {
    "CreateSwapchainKHR": 'if r==0 {record("extent",*pSwapchain,pCreateInfo.ImageExtent.Width,pCreateInfo.ImageExtent.Height)}',
    "CreateImage": 'if r==0 {record("image",*pImage,pCreateInfo.Samples)}',
    "GetSwapchainImagesKHR": 'if r==0 && pSwapchainImages!=nil {record("images",swapchain,unsafe.Slice(pSwapchainImages,*pSwapchainImageCount))}',
    "CreateImageView": 'if r==0 {record("view",*pView,pCreateInfo.Image)}',
    "CreateFramebuffer": 'if r==0 {record("framebuffer",*pFramebuffer,unsafe.Slice(pCreateInfo.PAttachments,pCreateInfo.AttachmentCount))}',
    "AcquireNextImageKHR": 'if r==0 || r==1000001003 {record("acquire",swapchain,*pImageIndex,semaphore,r)} else {record("failed",r)}',
    "BeginCommandBuffer": 'record("begin",commandBuffer,r)',
    "CmdBeginRenderPass": 'record("pass",commandBuffer,pRenderPassBegin.Framebuffer)',
    "CmdBeginRenderPass2": 'record("pass",commandBuffer,pRenderPassBegin.Framebuffer)',
    "CmdBeginRendering": 'for _,a:=range unsafe.Slice(pRenderingInfo.PColorAttachments,pRenderingInfo.ColorAttachmentCount){record("dynamic",commandBuffer,a.ImageView,a.ResolveImageView)}',
    "CmdPipelineBarrier": 'for _,b:=range unsafe.Slice(pImageMemoryBarriers,imageMemoryBarrierCount){record("barrier",commandBuffer,b.Image,b.NewLayout)}',
    "CmdPipelineBarrier2": 'for _,b:=range unsafe.Slice(pDependencyInfo.PImageMemoryBarriers,pDependencyInfo.ImageMemoryBarrierCount){record("barrier",commandBuffer,b.Image,b.NewLayout)}',
    "CmdDraw": 'record("draw",commandBuffer,vertexCount)',
    "CmdCopyBufferToImage": 'record("upload",commandBuffer,dstImage)',
    "CmdCopyImageToBuffer": 'record("read",commandBuffer,srcImage)',
    "QueueSubmit": """for _,s:=range unsafe.Slice(pSubmits,submitCount) {
      record("submit",queue,unsafe.Slice(s.PCommandBuffers,s.CommandBufferCount),
         unsafe.Slice(s.PWaitSemaphores,s.WaitSemaphoreCount),
         unsafe.Slice(s.PSignalSemaphores,s.SignalSemaphoreCount),r)
    }""",
    "QueueSubmit2": 'record("unsupported-submit",r)',
    "QueuePresentKHR": """p:=pPresentInfo
      record("present",queue,unsafe.Slice(p.PSwapchains,p.SwapchainCount),unsafe.Slice(p.PImageIndices,p.SwapchainCount),unsafe.Slice(p.PWaitSemaphores,p.WaitSemaphoreCount),r)""",
    "DestroySwapchainKHR": 'record("destroy",swapchain)',
}
RECORDER = """
import ("encoding/json";"fmt";"os")
"""
FUNCTION = """
func record(fields ...any) {
    line, err := json.Marshal(fields)
    if err != nil { panic(err) }
    fmt.Fprintln(os.Stdout,"QTRACE", string(line))
}
"""


def traced(body):
    body = body.replace("package vk\n", "package vk\n" + RECORDER, 1)
    for name, after in CALLS.items():
        m = re.search(
            r"func \(c \*Commands\) " + name + r"\(([^)]*)\)( Result)? {", body
        )
        if not m:
            raise ValueError("missing Vulkan call " + name)
        args = ",".join(param.split()[0] for param in m[1].split(","))
        result = m[2] is not None
        call = ("r:=" if result else "") + f"c.observed{name}({args})"
        original = m[0].replace(") " + name + "(", ") observed" + name + "(")
        body = body.replace(
            m[0],
            m[0]
            + "\n"
            + call
            + "\n"
            + after
            + ("\nreturn r" if result else "")
            + "\n}\n"
            + original,
            1,
        )
    return body + FUNCTION


def build(src, root, instrument):
    files = {}
    if instrument:
        commands = src / "gpu/internal/hal/vulkan/vk/commands_gen.go"
        overlay = root / "trace.go"
        overlay.write_text(traced(commands.read_text()))
        files[str(commands)] = str(overlay)
        # Held render passes bypass Commands and submit an FFI call batch.
        batch = commands.with_name("cmdlist_batch.go")
        body = batch.read_text()
        for old, event in (
            ("case opDraw:", 'record("draw",r.cb,a[0])'),
            (
                "info := at[RenderPassBeginInfo](data, r.data)",
                'record("pass",r.cb,info.Framebuffer)',
            ),
        ):
            if body.count(old) != 1:
                raise ValueError("changed command batch")
            body = body.replace(old, old + "\n" + event)
        (root / "batch.go").write_text(body)
        files[str(batch)] = str(root / "batch.go")
    mapping = root / "overlay.json"
    mapping.write_text(json.dumps({"Replace": files}))
    exe = root / ("trace" if instrument else "ordinary")
    subprocess.run(
        [
            "go",
            "test",
            *(["-overlay", mapping] if instrument else []),
            "-c",
            "-o",
            exe,
            "./trogon/cmd/internal/integration",
        ],
        cwd=src,
        check=True,
        env=dict(
            os.environ,
            GOENV="off",
            CGO_ENABLED="0",
            GOFLAGS="-buildvcs=false",
            GOWORK=str(src / "go.work"),
            GOPROXY="off",
        ),
    )
    return exe


def run(out, layer, lib):
    src = integrate.ROOT / "integrated"
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    selection = integrate.verify(src, info)
    manifest = json.loads((layer / "VkLayer_khronos_validation.json").read_text())[
        "layer"
    ]
    if manifest["name"] != LAYER:
        raise ValueError("wrong validation layer")
    out.mkdir(parents=True)
    report = dict(
        selection=selection,
        source=hashlib.sha256((src / SOURCE).read_bytes()).hexdigest(),
        layer=manifest["api_version"],
        settings=SETTINGS,
        runs={},
        errors={},
    )
    with tempfile.TemporaryDirectory() as temp:
        root = Path(temp)
        (root / "vk_layer_settings.txt").write_text(SETTINGS)
        env = dict(
            PATH=os.environ["PATH"],
            HOME=temp,
            XDG_SESSION_TYPE="x11",
            XDG_RUNTIME_DIR=temp,
            GOD3_GFX_BACKEND="vulkan",
            TROGON_QUEUE_SYNC="1",
            VK_LAYER_PATH=str(layer),
            VK_LAYER_SETTINGS_PATH=temp,
            VK_INSTANCE_LAYERS=LAYER,
            VK_LAYER_VALIDATE_SYNC="1",
            VK_LAYER_SYNCVAL_SUBMIT_TIME_VALIDATION="1",
        )
        if lib:
            env["LD_LIBRARY_PATH"] = str(lib)
        for instrument in [False, True]:
            exe = build(src, root, instrument)
            for driver, idle in product(lifetime.ADAPTERS, [True, False]):
                key = driver + "-" + exe.name + ("-idle" if idle else "-active")
                print(key, flush=True)
                log = out / (key + ".log")
                with log.open("wb") as stream:
                    result = subprocess.run(
                        [
                            "xvfb-run",
                            "-a",
                            "-s",
                            "-screen 0 1280x800x24 -nolisten tcp",
                            "timeout",
                            "50",
                            exe,
                            "-test.run=^TestMixedQueue$",
                            "-test.v",
                            "-test.timeout=42s",
                        ],
                        cwd=root,
                        env=dict(
                            env,
                            VK_DRIVER_FILES=f"/usr/share/vulkan/icd.d/{driver}_icd.x86_64.json",
                            TROGON_RESIZE_IDLE=str(int(idle)),
                        ),
                        stdout=stream,
                        stderr=subprocess.STDOUT,
                        timeout=70,
                    )
                try:
                    if result.returncode:
                        raise ValueError(f"exit {result.returncode}")
                    report["runs"][key] = assess(
                        log.read_text(), driver, instrument, idle
                    )
                except (ValueError, KeyError, IndexError, TypeError) as exc:
                    report["errors"][key] = str(exc)
                lifetime.save(out / "partial.json", report)
    if selection != integrate.verify(src, info):
        raise ValueError("source changed")
    lifetime.save(out / "result.json", report)
    if report["errors"]:
        raise ValueError(report["errors"])


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def expected(index):
    mode = index % 6
    work = ["upload", "read", "thumbnail", "read"]
    if mode in (1, 4):
        work = work[2:] + work[:2]
    if mode == 2 and index != 8:
        work = []
    return (
        work
        + (
            ["direct"],
            ["resolve"],
            [],
            ["resolve", "direct"],
            ["direct", "thumbnail", "read"],
            [],
        )[mode]
    )


def workload(text, idle):
    markers = [
        line
        for line in text.splitlines()
        if line.startswith("MIX ") and not line.startswith("MIX adapter ")
    ]
    wanted = []
    transitions = {}
    current = "160 128"
    for i in range(18):
        wanted.append(f"MIX begin {i} {i % 6}")
        if i % 6 != 5:
            size = markers[len(wanted)].removeprefix("MIX size ")
            goal = "240 156" if 6 <= i < 11 else "160 128"
            # X11 RequestSize posts a request. With no intervening present
            # the old extent may survive for two acquisitions. Still require
            # three consecutive frames at each new size, without reversals.
            if size != current:
                require(size == goal, "unexpected resize")
                current = size
                transitions[i] = size
            require(
                size == goal or (idle and i in (6, 7, 12, 13)), "resize did not settle"
            )
            wanted.append("MIX size " + size)
        for op in expected(i):
            wanted.append("MIX " + op)
            if op == "read":
                wanted.append("MIX pixels 468")
        if i in (4 + idle, 10 + idle):
            wanted.append("MIX resize " + ("240 156" if i == 4 + idle else "160 128"))
        wanted.append(f"MIX end {i}")
    require(markers == wanted, "incomplete or out-of-order work, pixels or resize")
    require(len(transitions) == 2, "missing resize")
    return dict(
        frames=18,
        checked_readbacks=markers.count("MIX pixels 468"),
        transitions=transitions,
    )


def verify_frame(index, acquired, presented, submitted):
    """Each element contains the actual operations of one queue submission."""
    uses = [s for s in submitted if s["surface"]]
    need_surface = index % 6 != 5
    ops = [op for s in submitted for op in s["ops"]]
    want = expected(index)
    if index % 6 == 2:
        want.append("barrier")
    require(ops == want, f"frame {index}: submitted {ops}, expected {want}")
    require(
        len(acquired) == len(presented) == int(need_surface),
        f"frame {index}: acquire/present count",
    )
    if not need_surface:
        require(not uses, "surface used without acquisition")
        return
    chain, image, sem = acquired[0]
    chains, indices, waits = presented[0]
    require(chains == [chain] and indices == [image] and sem, "presented another image")
    require(
        len(uses) == len(waits) == len(set(waits)) > 0 and all(waits),
        "wrong number of present waits",
    )
    require(
        sum(s["waits"].count(sem) for s in submitted) == 1 and sem in uses[0]["waits"],
        "acquire must be consumed once on first surface use",
    )
    # A present semaphore belongs to exactly one submission that touched
    # this image. Queue relays and timeline signals are independent.
    present = set(waits)
    signals = [v for s in submitted for v in s["signals"] if v in present]
    require(
        Counter(signals) == Counter(waits)
        and all(len(present.intersection(s["signals"])) == 1 for s in uses),
        "missing, duplicated or offscreen present signal",
    )


def classify(commands, images, samples, target):
    actions = []
    touched = set()
    passes = draws = 0
    for op, *args in commands:
        if op == "barrier":
            image, layout = args
            if image in images:
                touched.add(image)
                require(layout == 1000001002, "unexpected surface transition")
        elif op in ("upload", "read"):
            require(args[0] not in images, "offscreen copy used surface")
            actions.append(op)
        elif op == "pass":
            passes += 1
            attachments = args[0]
            on_surface = images.intersection(attachments)
            touched.update(on_surface)
            if not on_surface:
                actions.append("thumbnail")
            elif attachments == [target]:
                actions.append("direct")
            else:
                require(
                    len(attachments) == 2
                    and attachments[1] == target
                    and samples[attachments[0]] == 4,
                    "wrong resolve target or samples",
                )
                actions.append("resolve")
        elif op == "draw":
            require(args == [3], "unexpected draw")
            draws += 1
        else:
            raise ValueError("unknown command " + op)
    require(passes == draws, "render pass missing draw")
    if touched:
        require(touched == {target}, "submission used the wrong image")
        if not actions:
            actions.append("barrier")
        require(
            actions in (["barrier"], ["direct"], ["resolve"]),
            "offscreen work touched swapchain",
        )
    return actions, bool(touched)


def audit(text, idle, transitions):
    chains, views, framebuffers, samples, buffers = {}, {}, {}, {}, {}
    extents = {}
    size = "160 128"
    frames = []
    queues = set()
    counts = Counter()
    target = None
    pending_resize = False
    stale = False
    results = {}
    for line in text.splitlines():
        if line.startswith("MIX resize "):
            require(not pending_resize, "second resize before recovery")
            pending_resize = True
        if line.startswith("MIX begin "):
            require(target is None, "unpresented image")
            size = transitions.get(len(frames), size)
            frames.append(dict(acquired=[], presented=[], submitted=[]))
        if not line.startswith("QTRACE "):
            continue
        event, *p = json.loads(line[7:])
        counts[event] += 1
        if event == "extent":
            require(p[0] and p[0] not in extents, "duplicate swapchain")
            extents[p[0]] = f"{p[1]} {p[2]}"
        elif event == "images":
            chain, handles = p
            require(chain and chain not in chains and handles, "invalid swapchain")
            chains[chain] = handles
        elif event == "destroy":
            require(target is None, "destroy while acquired")
            del chains[p[0]]
            del extents[p[0]]
        elif event == "view":
            views[p[0]] = p[1]
        elif event == "image":
            samples[p[0]] = p[1]
        elif event == "framebuffer":
            framebuffers[p[0]] = [views[v] for v in p[1]]
        elif event == "acquire":
            chain, index, sem, result = p
            require(
                target is None and result == 0 and sem and index >= 0,
                "failed or duplicate acquire",
            )
            target = chains[chain][index]
            require(
                extents[chain] == size, "surface size differs from acquired swapchain"
            )
            frames[-1]["acquired"].append([chain, index, sem])
        elif event == "begin":
            require(p[1] == 0 and p[0] not in buffers, "invalid command buffer begin")
            buffers[p[0]] = []
        elif event == "pass":
            buffers[p[0]].append(["pass", framebuffers[p[1]]])
        elif event == "dynamic":
            buffers[p[0]].append(["pass", [views[v] for v in p[1:] if v]])
        elif event in ("barrier", "read", "upload", "draw"):
            buffers[p[0]].append([event, *p[1:]])
        elif event == "submit":
            queue, handles, waits, signals, result = p
            queues.add(queue)
            require(
                queue and handles and not result and not frames[-1]["presented"],
                "invalid submit",
            )
            commands = [cmd for handle in handles for cmd in buffers.pop(handle)]
            images = {v for group in chains.values() for v in group}
            ops, surface = classify(commands, images, samples, target)
            frames[-1]["submitted"].append(
                dict(ops=ops, surface=surface, waits=waits or [], signals=signals or [])
            )
        elif event == "present":
            queue, handles, indices, waits, result = p
            queues.add(queue)
            require(
                target
                and (
                    result == 0
                    or (
                        pending_resize
                        and not stale
                        and result in (-1000001004, 1000001003)
                    )
                ),
                "missing acquisition or failed present",
            )
            results[len(frames) - 1] = result
            if result:
                stale = True
            if len(frames) - 1 in transitions:
                require(pending_resize and result == 0, "new extent was not presented")
                pending_resize = stale = False
            frames[-1]["presented"].append([handles, indices, waits])
            target = None
        else:
            raise ValueError("unhandled Vulkan event " + event)
    require(
        len(queues) == 1 and len(frames) == 18 and counts["images"] >= 3,
        "missing queue, frames or swapchain recreation",
    )
    require(
        not pending_resize
        and not extents
        and not chains
        and not buffers
        and target is None,
        "unfinished window work",
    )
    for i, frame in enumerate(frames):
        verify_frame(i, **frame)
    for before, after in zip((4, 10), transitions, strict=True):
        require(
            frames[before]["acquired"][0][0] != frames[after]["acquired"][0][0]
            and results[after] == 0,
            "resize did not recover on a new swapchain",
        )
    return dict(
        queues=list(queues),
        calls=dict(counts),
        sequence=frames,
        present_results=results,
    )


def assess(text, driver, instrument, idle):
    require(
        "--- PASS: TestMixedQueue " in text
        and "FAIL" not in text
        and "SKIP" not in text,
        "test did not pass",
    )
    require(
        "Khronos Validation Layer Active:" in text
        and "Current Enables: VK_VALIDATION_FEATURE_ENABLE_SYNCHRONIZATION_VALIDATION_EXT."
        in text
        and "Current Disables: None." in text,
        "missing synchronization validation",
    )
    require(
        not re.search(
            r"Validation (?:Error|Warning|Performance Warning)|SYNC-HAZARD|VUID-",
            text,
            re.I,
        ),
        "validation diagnostic",
    )
    adapters = [s for s in text.splitlines() if s.startswith("MIX adapter ")]
    require(
        len(adapters) == 1 and lifetime.ADAPTERS[driver] in adapters[0],
        "unexpected adapter",
    )
    report = dict(
        adapter=adapters[0].removeprefix("MIX adapter "), **workload(text, idle)
    )
    if instrument:
        report["trace"] = audit(text, idle, report["transitions"])
    return report


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("out", type=Path)
    p.add_argument(
        "--layer", type=Path, default=Path("/usr/share/vulkan/explicit_layer.d")
    )
    p.add_argument("--lib", type=Path)
    args = p.parse_args()
    run(
        args.out.resolve(),
        args.layer.resolve(),
        args.lib.resolve() if args.lib else None,
    )
