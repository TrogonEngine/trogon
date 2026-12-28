# Platform support

This matrix lists what has been checked on each platform, as of 13 December 2026. Every claim links to a recorded run or to a CI job that passes on `main`. A cell without such a link says **untested**, even when the code compiles or the backend exists.

Evidence levels:

- **Measured.** A recorded run with the machine, driver and result written down.
- **CI.** A GitHub-hosted job on `main`. Hosted runners have no physical GPU, display or audio device, so CI shows that code builds and its tests pass, not that a game runs.
- **Builds.** Cross-compiled with `CGO_ENABLED=0`, never run.
- **Upstream.** Checked on the GoGPU code that a TrogonEngine fork carries, not on a Trogon build.

Several CI rows come from the forks ([platform](https://github.com/TrogonEngine/platform), [gpu](https://github.com/TrogonEngine/gpu), [shader](https://github.com/TrogonEngine/shader), [audio](https://github.com/TrogonEngine/audio), [goffi](https://github.com/TrogonEngine/goffi)). They test the library, not the engine or a game.

## Summary

| Platform | Build | Launch and window system | Input | Rendering | Audio |
| --- | --- | --- | --- | --- | --- |
| Linux amd64 | CI: [SDK][trogon-ci] and [Waterworks][ww-ci] tests on ubuntu-24.04 | Measured: Wayland and XWayland on virtual KWin, Wayland on GNOME, Xvfb ([GNOME report][gnome-xwayland]). X11 on GNOME's XWayland fails before the first update | Measured: editor F5 and drag on Wayland and XWayland ([M4 checks][m3-m4]), Wayland input method on KWin ([M4-06][route]). Known X11 pointer-lock fault at 150% scale ([report][x11-lock]) | Measured: Vulkan on RTX 3070 Ti and on lavapipe, software in CI (see [graphics](#graphics)) | Measured: PulseAudio API on PipeWire ([soak][audio-soak]) |
| Linux arm64 | Builds: [SDK cross-build][trogon-check] | untested | untested | untested | untested |
| Windows amd64 | Builds: [SDK cross-build][trogon-check]. CI: platform, gpu, shader and audio on `windows-latest` | untested. Upstream: transparent Win32 windows on Windows 11 ([GoGPU check][win-transparency]) | untested | CI: DX12 on WARP ([gpu corpus][gpu-ci]) | CI: WASAPI driver tests ([audio][audio-ci]). Playback untested |
| Windows arm64 | Builds: [SDK cross-build][trogon-check] | untested | untested | untested | untested |
| macOS arm64 | Builds: [SDK cross-build][trogon-check]. CI: platform and gpu on `macos-26` | untested | untested | Measured on a hosted runner: Metal on the Apple Paravirtual device ([leak report][metal-leak]) | CI: Core Audio driver tests ([audio][audio-ci]). Playback untested |
| macOS amd64 | Builds: [SDK cross-build][trogon-check] | untested | untested | Measured on a hosted runner: Metal on the Apple Paravirtual device ([leak report][metal-leak]) | untested |
| Web (js/wasm) | Builds: [SDK cross-build][trogon-check]. CI: gpu tests under Node ([gpu][gpu-ci]) | untested | untested | untested | untested |

The SDK cross-build covers `linux/amd64`, `linux/arm64`, `windows/amd64`, `windows/arm64`, `darwin/amd64`, `darwin/arm64` and `js/wasm`, with and without the `agentapi` tag. [Waterworks][ww-check] repeats it. Both scripts run in CI on Linux amd64.

## Graphics

| Backend | OS and architecture | Device and driver | Level | Evidence |
| --- | --- | --- | --- | --- |
| Software | Linux amd64 | CPU | CI | Waterworks golden images always include the software backend ([golden test][golden], run by [CI][ww-ci]) |
| Vulkan | Linux amd64 | NVIDIA GeForce RTX 3070 Ti, driver 620.85.02 | Measured | Editor frame times on KWin Wayland ([editor motion][editor-motion]), skinning limit ([M3-05][route]), HUD text ([text][text]), room checks ([M4 checks][m3-m4]) |
| Vulkan | Linux, architecture not recorded | lavapipe, Mesa 26.2.8 (LLVM 22.1.8) | Measured | HUD text against software ([text][text]). The driver is pinned in [lavapipe.version][lavapipe] for `tools/check.sh -golden`, which runs locally, not in CI |
| Vulkan | Linux amd64 | lavapipe with the Khronos validation layer | CI | gpu readback corpus ([gpu][gpu-ci]) |
| OpenGL ES (EGL) | Linux amd64 | llvmpipe, surfaceless | CI | gpu readback corpus ([gpu][gpu-ci]). Not used by Trogon render |
| DX12 | Windows amd64 | WARP | CI | gpu readback corpus ([gpu][gpu-ci]) |
| Metal | macOS arm64 | Apple Paravirtual device (`macos-latest` runner) | Measured | Five-minute render loop with a Metal leak ([report][metal-leak]). Default limits are refused ([report][metal-limits]) |
| Metal | macOS amd64 | Apple Paravirtual device (`macos-15-intel` runner) | Measured | Same reports as arm64 |
| WebGPU | Browser | — | untested | — |

The [golden-image tolerances][golden] record one earlier comparison against the software backend: DX12 on WARP differed in 0 pixels, Vulkan on llvmpipe in 11, Metal on x86 in 30 and Metal on arm in 2. That comment names no driver version or date.

No Vulkan run on AMD or Intel GPUs, no DX12 or Metal run on physical hardware and no Vulkan run on Windows or macOS has been recorded.

## Window systems and input

| Window system | Compositor | Level | Evidence |
| --- | --- | --- | --- |
| Wayland | KWin (virtual) | Measured | Game menu and book ([M4 checks][m3-m4]), editor F5, Play, scroll and drag timings ([M4 checks][m3-m4], [editor motion][editor-motion]), text-input-v3 at scales 1 and 2 ([M4-06][route], [U7b][u7b]). `RequestSize` is reverted by the next configure ([report][wayland-size]) |
| Wayland | GNOME Shell (headless) | Measured | The game reaches its menu ([report][gnome-xwayland]) |
| XWayland | KWin (virtual) | Measured | Same game and editor checks as Wayland ([M4 checks][m3-m4]) |
| XWayland | GNOME Shell, Mutter 50.6 | Measured: fails | X11 connection setup fails before the first update ([report][gnome-xwayland]) |
| X11 | Xvfb | Measured | The game reaches its menu ([report][gnome-xwayland]). Pointer lock spins at 150% scale ([report][x11-lock]) |
| Win32 | Windows 11, NVIDIA GeForce RTX 4060, driver 591.86 | Upstream | Transparent windows with DX12, Vulkan and GLES ([GoGPU check][win-transparency]) |
| Cocoa | — | untested | — |
| Browser canvas | — | untested | — |

On X11, key labels do not follow a keyboard layout switch ([reproduction][u19]). Physical keyboards, game controllers and input methods on real hardware are untested on every platform.

## Audio

| Backend | OS and architecture | Level | Evidence |
| --- | --- | --- | --- |
| PulseAudio API on PipeWire 1.6.12, WirePlumber 0.5.19 | Linux amd64, Core i7-12700 | Measured | Ten minutes with no underruns and recovery after a server restart ([soak][audio-soak], [M3 checks][m3-m4]). Uses a private server and a virtual sink |
| WASAPI | Windows amd64 | CI | Driver tests on `windows-latest` ([audio][audio-ci]). No device playback |
| Core Audio | macOS | CI | Driver tests on `macos-latest` ([audio][audio-ci]). No device playback |
| WebAudio | Browser | untested | — |

Speaker output, device unplugging and audible quality are untested on every platform.

## FFI

[goffi][goffi-ci] runs its tests natively on Linux, Windows and macOS on amd64 and arm64, with and without cgo, plus FreeBSD and NetBSD. It is the foreign-function layer under the GPU, window and audio backends. Passing there shows only that the calling convention works on that target.

## Adding evidence

Record the date, OS and version, architecture, GPU, driver, window system and the exact command. Commit the record in the repository that owns the check, then link it here and replace **untested**. A build or a library test does not make a cell measured.

[trogon-ci]: https://github.com/TrogonEngine/trogon/blob/main/.github/workflows/ci.yml
[trogon-check]: https://github.com/TrogonEngine/trogon/blob/main/tools/check.sh
[ww-ci]: https://github.com/TrogonEngine/waterworks/blob/main/.github/workflows/ci.yml
[ww-check]: https://github.com/TrogonEngine/waterworks/blob/main/tools/check.sh
[golden]: https://github.com/TrogonEngine/waterworks/blob/main/cmd/headless/golden_test.go
[lavapipe]: https://github.com/TrogonEngine/waterworks/blob/main/tools/lavapipe.version
[m3-m4]: https://github.com/TrogonEngine/waterworks/blob/main/docs/m3-m4-validation.md
[route]: https://github.com/TrogonEngine/waterworks/blob/main/docs/route-and-recovery.md
[editor-motion]: https://github.com/TrogonEngine/waterworks/blob/main/docs/editor-motion.md
[text]: https://github.com/TrogonEngine/waterworks/blob/main/docs/text-rendering.md
[audio-soak]: https://github.com/TrogonEngine/waterworks/blob/main/docs/audio-soak.md
[gpu-ci]: https://github.com/TrogonEngine/gpu/blob/main/.github/workflows/ci.yml
[audio-ci]: https://github.com/TrogonEngine/audio/blob/main/.github/workflows/ci.yml
[goffi-ci]: https://github.com/TrogonEngine/goffi/blob/main/.github/workflows/ci.yml
[win-transparency]: https://github.com/TrogonEngine/platform/blob/main/docs/windows-transparency.md
[metal-leak]: ../upstream/1-metal-blockptr-leak.md
[metal-limits]: ../upstream/2-metal-default-limits.md
[wayland-size]: ../upstream/6-wayland-requestsize-undone.md
[gnome-xwayland]: ../upstream/gnome-xwayland.md
[x11-lock]: ../upstream/x11-scaled-lock.md
[u7b]: ../upstream/U7b-text-input-v3.md
[u19]: ../upstream/U19-key-labels.md
