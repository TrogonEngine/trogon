# Window device without multi-draw indirect

Found on Linux on 2026-12-12 during M4a.9 with Go 1.27.1, CGO disabled,
gogpu v0.56.0, wgpu v0.35.6, gputypes v0.9.2, KWin XWayland and the NVIDIA
RTX 3070 Ti (Vulkan 1.4.357). The cause is the one in
[window-bc.md](window-bc.md): `Renderer.initAdapterDevice` calls
`adapter.RequestDevice(nil)` (renderer.go, line 473), so the device the
window plugin adopts has none of the optional features the adapter
offers. The existing [gogpu PR 510](https://github.com/gogpu/gogpu/pull/510),
still open, adds `Config.RequiredFeatures` and covers this request too.
Nothing is filed. No duplicate is needed.

## What it costs here

The headless device opens its own device with every feature in
`wantedFeatures` (plugins/render/wgpu/convert.go) that the adapter has. On
the RTX 3070 Ti and on lavapipe that includes `IndirectFirstInstance` and
`MultiDrawIndirect`, so GPU meshlet culling draws each culled batch with one
`MultiDrawIndexedIndirect`. Down aisle 6 of the sample store, with about four
meshlets per bottle, 94.9% of 36,000 bottle meshlets are culled and the image
matches an unculled render.

The adopted window device reports neither feature (`Adopt` takes
`dev.Features()`). `cullState` then falls back to one indirect draw per
instance. In the windowed `refgame.r5.find` bench that meant about 27,200
draws a frame and a frame p99 of 32 to 85 ms (informal, one session). The
renderer now skips per-instance culling for batches over 32 instances
without multi-draw (`maxSingleCulled` in plugins/render/lod.go). The window
keeps its draw budget, but its bottles are not cluster-culled.

## What Trogon needs from the change

With PR 510 as written, the window plugin would set
`gogpu.DefaultConfig().WithRequiredFeatures(...)` (plugins/window/window.go,
line 198). Two points matter for us, and are worth a comment on the PR if the
owner approves:

1. **Optional, not required.** `RequiredFeatures` makes `RequestDevice` fail
   when the adapter lacks a feature. The config is built before the adapter
   exists, so the window cannot list only what the adapter has. Trogon
   wants `IndirectFirstInstance`, `MultiDrawIndirect`, `Float32Filterable`
   and BC when available and must still open a device on adapters without
   them (llvmpipe through GLES, older mobile GPUs). An `OptionalFeatures`
   field, intersected with `adapter.Features()` before `RequestDevice`,
   would serve both. Without it Trogon could retry without the features
   after a failure, at the cost of a second device request on such adapters.
2. **Reporting.** `Adopt` already reads `dev.Features()`, so the render
   plugin picks up whatever the device has, and `cullState` turns multi-draw
   on by itself (lod.go, line 357). No Trogon API change is needed beyond the
   window config.

## Check after an upstream release

Run the windowed bench and the headless culling test on both Vulkan drivers:

```sh
export CGO_ENABLED=0 GOGPU_GRAPHICS_API=vulkan GOD3_GOLDEN_BACKENDS=vulkan GOD3_GOLDEN_REQUIRE=1
go test -count=1 -v ./cmd/headless -run '^TestGoldenStoreMeshletCulling$'   # in waterworks
go run -tags dev ./cmd/game -bench=refgame.r5.find                             # in waterworks, in a window
```

The adopted device's `Caps().Features` should include both features, the
bench's `draws_p99` should stay near the headless count, and no frame should
exceed 33.3 ms while the store loads.
Remove `maxSingleCulled` only if a device without multi-draw is no longer
supported.

*Written with AI-assisted tools.*
