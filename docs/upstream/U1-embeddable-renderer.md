# Embeddable renderer (U1, local carry)

TrogonEngine/ui branch `feat/u1-embeddable-renderer` carries 28148e7 on 588d65e. gogpu/ui `main` has no equivalent: `desktop.Run` owns the window, the surface and the present.

## Patch

`desktop.NewRenderer(provider, app)` draws an App with the host's device. `Draw(Target)` takes a BGRA8Unorm (not sRGB) view and its physical size, `LoadOpLoad` to keep the scene or `LoadOpClear` with a color, and an optional command encoder. With an encoder the host submits it before the next `Draw`; without one `Draw` submits, so the host's scene must already be submitted. The host always presents. The theme background is never painted. Size and scale come from the App's window provider.

gg's accelerator is process-wide, so every Renderer must use the same device.

## gg behaviour it works around

- A context that has drawn no shape drops its texture blits, and the flush then clears the target.
- gg loads a view it did not draw itself only on its blit-only path, so the modal scrim gets a texture of its own.

Neither is filed upstream.

## Tests

Patch coverage is 200 of 226 lines on the software device. Five pixel tests in `internal/gputest` passed on an RTX 3070 Ti with Vulkan: over host content, scale 2 into the host's encoder, the modal scrim, a gpuview on the host device, and two renderers on one device. They skip without a hardware adapter. A live swapchain is untested.
