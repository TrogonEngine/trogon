# Vulkan restarts, ownership and reference images

See [mixed queues, resize recovery and adapter checks](QUEUE.md) for the current integration. The historical results below apply to [dd5651082a0d](../output/integration/Vulkan/selection.json) on Linux amd64, 18 December 2026. The window trials used private X11 displays at scale 1. Physical monitor transitions, suspend, native Windows and macOS remain unverified.

## Reproduce

From the repository root, use the recorded Go toolchain and populated module cache, including wgpu v0.35.6. The probes need Python 3, NumPy, Pillow, Xvfb, xauth, libX11, timeout and both nvidia_icd.x86_64.json and lvp_icd.x86_64.json in /usr/share/vulkan/icd.d. They create fresh directories and restrict each Vulkan process to one ICD.

```sh
work=$(mktemp -d)
export GOCACHE="$work/cache" GOENV=off CGO_ENABLED=0 GOPROXY=off GOFLAGS=-buildvcs=false
python3 -B plano-trogon/integrate.py integrated --verify
python3 -B plano-trogon/waterworks.py integrated --verify
python3 -B plano-trogon/lifetime.py "$work/lifetime"
python3 -B plano-trogon/visual_regressions.py "$work/images"
python3 -B plano-trogon/device_factory.py "$work/factory"
python3 -B plano-trogon/allocator.py "$work/allocator"
```

Inspect each result.json. A successful lifetime investigation can include the known NVIDIA loader failure in the original control. The candidate must complete all 32 requests on each driver. An interrupted run leaves partial evidence.

The packaged suite also needs the three reference files under no-replace/gpu/tools/apigolden/testdata. Go's GPU archive omits the nested tools module. The [suite runner](validate.py) checks these files against SHA-256 digests from GPU commit 169006460ea63ba2e81eda8169deaac39525053d. It gives the disposable GPU copy a separate Git index so the import graph includes new files. The [initial run](../output/integration/Vulkan/suites/gpu-test.log) lacked a Git index. The [next run](../output/integration/Vulkan/graph-test.log) exposed the missing references. The [complete layout check](../output/integration/Vulkan/graph-replay.log) passed with the original graph floors and public API checks.

## B26 · Adapter lifetime

The [smallest reproducer](probes/lifetime/main.go) requests and releases adapters in one process. The [old fork](../output/integration/Lifetime/first/nvidia-candidate.jsonl) and [wgpu v0.35.6](../output/integration/Vulkan/verified/nvidia-original.log) both failed on request 19. The [loader](../output/integration/Lifetime/first/loader.log) reported that it could no longer allocate static thread-local storage for libnvidia-tls.so.620.85.02. The same upstream build completed all 32 requests on lavapipe.

The [Linux GPU backend](../integrated/gpu/internal/hal/vulkan/driver_linux.go) takes one process-lifetime reference to the already mapped NVIDIA TLS helper while the first matching Vulkan adapter is alive. It accepts only a numeric NVIDIA version and uses RTLD_NOLOAD. It holds no Vulkan instances, devices or surfaces. The hook is restricted to Linux amd64 and arm64 builds with the dynamic loader, excluding Android. A missing symbol or helper leaves the ordinary loader path intact. A renderer-only prototype missed direct requests. Moving this into the fork also keeps native loading out of Render and passes the [architecture tests](../output/integration/Vulkan/arch.log).

[Direct requests](../output/integration/Vulkan/verified/nvidia-candidate.log), headless and windowed trials each finished 32 cycles on both drivers, once normally and once with temporary trace instrumentation. The [report](../output/integration/Vulkan/verified/result.json) retains the original failure, build inputs, adapter data, per-cycle memory, object counts and queue results. [The trace checker](lifetime.py) pairs selected Vulkan creates and destroys by type and handle, including Platform's direct device destruction. It requires successful device idle after the last submission or present, with no tracked objects left at each instance release. This covers the instrumented handles only.

**Open memory finding.** In the ordinary window runs RSS after close grew from 35,552 to 128,832 KiB on NVIDIA and from 77,480 to 247,296 KiB on lavapipe. Both endpoints showed seven file descriptors and two goroutines. Earlier tests using two glibc arenas and a 128 KiB trim threshold reduced final RSS on [NVIDIA](../output/integration/Lifetime/nvidia-trimmed.log) and [lavapipe](../output/integration/Lifetime/lvp-trimmed.log) relative to [NVIDIA baseline](../output/integration/Lifetime/nvidia-baseline.log) and [lavapipe baseline](../output/integration/Lifetime/lvp-baseline.log). These were temporary process settings on a prototype. No allocator policy ships with the fix. Native allocation retention still needs attribution before closing B26.

### Which pages can be returned?

The [longer trial](allocator.py) ran 96 windows in one fresh process per driver. The [test overlay](probes/lifetime/allocator.go.in) called glibc malloc_stats at intervals. After closing window 96 it invoked Go debug.FreeOSMemory once, then glibc malloc_trim(0) once. This diagnostic requires glibc on Linux amd64. Production code does neither.

| RSS in KiB | After window 1 | After window 96 | After Go release | After glibc trim |
| --- | ---: | ---: | ---: | ---: |
| [NVIDIA](../output/integration/Vulkan/allocator/nvidia.log) | 37,484 | 188,724 | 186,996 | 53,392 |
| [lavapipe](../output/integration/Vulkan/allocator/lvp.log) | 101,484 | 381,784 | 380,244 | 101,492 |

The [measurements](../output/integration/Vulkan/allocator/result.json) attribute most of the observed rise to pages glibc could return. Trimming alone recovered 133,604 KiB and 278,752 KiB respectively. The in-use totals were unchanged by trimming. They grew over 96 cycles from 612,992 to 7,137,504 bytes on NVIDIA and from 811,792 to 3,268,176 bytes on lavapipe. These totals include allocator caches. They do not establish that every live allocation belongs to a driver. The remaining increase needs allocation-level tracing.

## R07 · Window and headless parity

[TestVulkanWindowMatchesHeadless](../integrated/trogon/cmd/internal/integration/vulkan_linux_test.go) passed without skips on [NVIDIA](../output/integration/Vulkan/verified/nvidia-parity.log) and [lavapipe](../output/integration/Vulkan/verified/lvp-parity.log). The [reopen tests](../integrated/trogon/cmd/internal/integration/lifetime_linux_test.go) compared adapter identity, driver, limits and optional features with fallback disabled. Each window used a new surface. The first and last windows moved to (85, 93) and grew from 160 × 128 to 240 × 156 before resuming presentation.

| Adapter | Vendor / device (decimal) | Driver | Present mode | Surfaces / swapchains | Successful presents |
| --- | --- | --- | --- | --- | --- |
| [RTX 3070 Ti](../output/integration/Vulkan/verified/nvidia-window-trace.log) | 4318 / 9346 | 620.85.02 | FIFO (2) | 32 / 36 | 126 |
| [llvmpipe](../output/integration/Vulkan/verified/lvp-window-trace.log) | 65541 / 0 | Mesa 26.2.8, LLVM 22.1.8 | FIFO relaxed (3) | 32 / 34 | 128 |

NVIDIA also returned VK_ERROR_OUT_OF_DATE_KHR twice while resizing. Both events preceded a replacement swapchain and a successful present. Unexpected stale results or closure before recovery fail the check. [Injected device loss](../output/integration/Vulkan/nvidia-lost.log) and [surface adoption](../output/integration/Vulkan/nvidia-surface.log) passed separately. R11 still needs actual device and monitor transitions.

## R06 · Keep Platform in charge of window devices

**Decision.** Keep the existing window adoption API. Platform owns the window, display connection, surface, adapter selection, requested limits, device and queue, swapchain and instance. Render borrows the device and queue, validates the granted limits and owns its draw resources. Render drains its work and releases those resources on close. Platform destroys device and surface resources, closes the X display while the NVIDIA close callback is still mapped, then releases the instance. In a headless Render session, Render owns its device, adapter and instance.

The [experimental factory](probes/factory/hook.go.in) accepts a borrowed adapter and descriptor synchronously on the render thread. Ownership of any returned device passes to Platform even when the factory also returns an error. The [runner](device_factory.py) injects it into a temporary copy of Platform fbe4ac4a9646 and uses a private workspace. No released API was changed. The first on-demand window stopped after a single draw. The [exercise](probes/factory/main.go) now requests continuous rendering and the runner bounds its runtime.

Each driver exercised startup, rejection before allocation, rejection after allocation and successful recovery on both paths. The [results](../output/integration/Vulkan/factory/result.json) show eight instance releases, six device releases, four surface releases and six successful presentations per driver. Successful creation, draw and close ran on one thread. Headless readback checked a red pixel and repeated both destruction calls. The integrated window tests also closed the adopted wrapper again after teardown. The hook cannot change adapter selection or ownership order and introduces an additional partial-failure contract. The existing API meets the demonstrated needs.

## B25 · Four historical Waterworks images

The [runner](visual_regressions.py) uses separate processes, checks reference digests and compares ordinary output with a diagnostic readback. Diagnostic runs retain depth, ambient occlusion, HDR and final images. Differences are magnified 4× with 8× gain. The historical thresholds remain at most 36 pixels with a channel delta above 8 and SSIM at least 0.990. No reference was regenerated.

| Scene | Earlier RTX / lavapipe over threshold | Current RTX pixels / SSIM | Current lavapipe pixels / SSIM |
| --- | --- | --- | --- |
| [Room, probe](../output/integration/Vulkan/final/regular/nvidia/room/current.png) | 990 / 953 | 1 / 0.99858 | 2 / 0.99851 |
| [Room, no probe](../output/integration/Vulkan/final/regular/nvidia/room-noprobe/current.png) | 1009 / 971 | 0 / 0.99991 | 1 / 0.99991 |
| [Indirect light](../output/integration/Vulkan/final/regular/nvidia/gi/current.png) | 1292 / 1253 | 0 / 0.99986 | 0 / 0.99995 |
| [Repaired material](../output/integration/Vulkan/final/regular/nvidia/error/current.png) | 62 / 0 | 0 / 0.99985 | 0 / 0.99997 |

The [first capture](../output/integration/Lifetime/capture/result.json) isolated the room change at ambient occlusion with identical depth when switching the edge policy. Clamping alone left 72, 79 and 137 outliers on RTX. The [shader](../integrated/render/shaders/ssao.wgsl) now chooses inward neighbors by pixel coordinates at the image boundary. Closed interiors opt into ClampToEdge. Outdoor views retain open edges. [Cloud shadows](../output/integration/Vulkan/nvidia-newcloud.log) also passed on [lavapipe](../output/integration/Vulkan/lvp-newcloud.log).

The [bright gaps](../output/integration/Lifetime/capture/regular/nvidia/error/difference.png) on the central sphere appeared in HDR with unchanged depth coverage. Matching invariant clip positions across depth and custom material passes removed the gaps in the [new difference image](../output/integration/Vulkan/final/regular/nvidia/error/difference.png). The [current report](../output/integration/Vulkan/final/result.json) records zero cross-driver HDR outliers there. Minor edge differences remain visible in the [room comparison](../output/integration/Vulkan/final/regular/lvp/room/difference.png). [Software](../output/integration/Vulkan/software.log) also passed all four comparisons with 5, 0, 0 and 0 outliers.
