# Dynamic resolution

A game can lower scene resolution when rendering takes too long and recover
detail when load drops. Output dimensions stay fixed, including the HUD.
The opt-in controller uses nine scales from 50% to 100% in steps of
6.25 percentage points per dimension. At 50% the scene has roughly one
quarter of the output pixels. Intermediate viewports round up to whole
pixels. Backing allocations round up to eight-pixel tiles within output bounds.

## Use a measured frame budget

Create one controller per renderer on the render thread. For example, this
sets a budget of 16.67 ms.

```go
quality, err := render.NewDynamicResolution(renderer, time.Second/60)
if err != nil {
    return err
}
```

Call `Update` once per measured frame, between draws and **after** any
readback of the finished frame. Use the elapsed GPU work for the whole
frame when available. Supply a positive `time.Duration` from your own
timing source.

```go
changed, err := quality.Update(frameCost)
if err != nil {
    return err
}
if changed {
    log.Printf("Next scene scale %.0f%%", quality.Scale()*100)
}
```

Exclude intentional sleeps, frame pacing and presentation waits. Skip
measurements during pauses, loading or shader warmup. Timing a call that
only queues commands measures CPU submission and can miss GPU load. Frame
intervals can also include simulation or CPU stalls. Reducing resolution
helps most when pixel work dominates. It cannot guarantee a frame rate.

## Policy and recovery

- A manual resolution scale is the ceiling. With automatic settings the
  ceiling follows the preset, including 75% on Low. Changing the manual
  setting to a different value resets the controller's measurements.
- Each new measurement contributes one eighth of the smoothed cost.
  Samples are capped at twice the budget. Eight consecutive over-budget
  readings with a smoothed cost above 101% trigger a decrease. The controller
  estimates the pixel area that would cost 98% of budget. At 145% or
  above it uses the maximum drop of 25 percentage points.
- Raising the scale needs 30 consecutive readings where projected cost at
  a larger pixel count is below 95% of budget. Each increase is limited
  to 25 percentage points. After each transition the
  next 30 samples are ignored while new targets settle.
- The next draw recreates input-sized targets. Built-in temporal AA can
  reuse submitted output-resolution colour and depth at an unchanged output
  size. Initial confidence scales by the ratio of the smaller scale to the
  larger. Reprojection still rejects disocclusions and cuts. A previous
  layered transparency pass or an external provider requires a fresh start.
  A native post pass that requires the scene depth at presentation
  resolution prevents scaling. Such passes should own their own targets.
- An upscale checks active compute limits against allocated view sizes.
  A rejected change returns an error and preserves existing targets.
  The normal draw checks any new sizes, scene features and allocations.
  If allocation fails on a later draw, skip that timing sample and retry
  after reducing load. See [render pass limits](limits.md).
- To stop adapting, call `quality.Restore()`, check its error and stop
  supplying samples. This restores the preset or explicit ceiling. If the
  device is rebuilt, create a controller for the replacement renderer. That
  renderer starts at the scale you chose, not at the temporary one.

Run `go test -count=1 -run '^TestDynamicResolution' .` from the render
module. Set `GOD3_GFX_BACKEND=vulkan` to run the image test on Vulkan.
The tests supply synthetic frame timings and check actual pixel output
before, during and after scaling. They do not benchmark frame rate.

## Automatic timing in the render loop

Use `render.Config{AdaptiveFrameBudget: time.Second / 60}` when constructing
a renderer directly or through `render.NewPlugin`. Leave the field at zero
for fixed resolution. Give the controller sole ownership of automatic scale
changes. A player can still choose a lower manual ceiling.

Native WGPU writes two timestamps spanning the first through last GPU
pass of one draw submission. A later frame polls the result without
waiting. The renderer starts after eight submitted frames, samples at
most every four frames and keeps one frame sample in flight. Pending shader
compilation, explicit profiling captures, multi-view packets, skipped
or incomplete draws and stale resize results are excluded. Unsupported
devices keep their configured scale. When automatic GI dispatches probes, a second timestamp pair measures
that submission. The controller waits for both intervals, then adds them.
`LastGI` reports probe time and `LastGPU` includes it. Idle probes add
zero. The interval excludes
external compute, simulation, presentation and frame pacing.

Read `renderer.AdaptiveStats()` for the active scale, last valid GPU
interval, sample count, transitions and failures. A timing readback
failure does not resubmit a draw. Verify the asynchronous path with
`GOD3_GFX_BACKEND=vulkan go test -run 'TestAdaptive|TestVulkanAdaptive' .`.

## Delayed timings and pass budgets

Use `SetFrameMonitor` between frames on the render thread. This example
targets 60 Hz for the primary camera and reserves a separate two milliseconds
for a video feed visible in a 320×192 area.

```go
err := renderer.SetFrameMonitor(render.MonitorConfig{
    History:     120,
    Interval:    1,
    FrameBudget: time.Second / 60,
    Views: []render.ViewBudget{
        {},
        {Target: 2 * time.Millisecond, VisiblePixels: 320 * 192, Importance: 1},
    },
})
if err != nil {
    return err
}
```

`FrameTimings()` returns an owned copy of completed frames in chronological
order. Use `Frame` to correlate it with packet IDs. The maximum history is
4,096 entries. The monitor polls up to three pending timestamp batches,
skipping samples when the queue is full. Explicit captures take priority.
A device without per-pass timestamp support or a submission with more than
1,024 intervals gives CPU samples only. A zero GPU duration can also mean
the interval is shorter than the timestamp resolution. Inspect
`GPUIntervals` and `TimingError` alongside durations. The dominant category
is a heuristic based on the longest observed stage, synchronous builds,
queue waits, upload bytes and simulation stages.

Set `FrameBudget` to zero for diagnostics without automatic main-view
changes. With a positive budget the controller excludes secondary view
time. Four over-budget samples with the same dominant adjustable pass,
costing at least one eighth of the budget, enable one reduction. Clouds
skip dense sampling, shadows use one cascade and at most four local layers,
and liquid reflections use one sample. `PassReductions()` reports the
three switches in that order. The controller can lower the scene scale
once there is no qualifying pass left. Twenty samples below 70% of budget
can restore one reduction after cooldown.

View policies follow packet indices. Leave index zero empty for the main
camera. `Importance` multiplies both the time allowance and projected
area. The default is one. An explicit footprint caps scale from half to
full, rounded up in sixteenths. Changing the main scale leaves independent
targets intact. `ViewScale(index, width, height)` returns the planned
fraction. Use the built-in scaler for independent views. Pass an empty
`render.MonitorConfig{}` to disable monitoring and restore the scale.

For hybrid ray tracing, enable `render.Config.GazeRays` and supply
`gfx.View.Foveation`. The center uses normalized viewport coordinates.
Radius and transition are fractions of the shorter dimension. The
periphery uses fewer occlusion and glossy reflection samples and a smaller
reconstruction kernel. Clear the foveation value on loss of tracking.

## Pipeline replay and scratch memory

Call `BeginPrewarmRecording()` before a representative traversal and save
the slice returned by `EndPrewarmRecording()` with `encoding/json`. On
the next load register the same programs and call
`stale, err := renderer.PrewarmManifest(entries)` before the first frame.
A missing program or changed shader, feature map or binding layout counts
as stale and is skipped. Re-record the level after changes. This captures
graphics pipelines bound through the renderer cache. Compute pipelines
and driver binaries are outside the manifest.

`render.Config.ReuseTransientTargets` lets the defocus blur borrow the
first bloom texture for an internal output view when dimensions and format
match. Defocus completes before bloom overwrites that texture. History
buffers and external targets retain their own allocations.

## Stereo

Provide two equal-sized offscreen views in left-to-right order and call
`renderer.RenderStereo(packet)`. A loading screen can call
`renderer.PrewarmStereo()` first. Read each result with `ReadView`.
`StereoStats()` reports shared indexed draws and the number of instances
visible to each eye.

At native resolution with `AAOff`, the paired pass tests both frusta in one
walk, packs visible eye instances and rasterizes compatible rigid opaque
unlit surfaces into adjacent color and depth regions. Each camera resolves
its own region before local draws. Lit materials, deforming surfaces,
fades, indirect geometry and transparency keep per-eye processing.
Incompatible setups including portals, material tables and unequal views
use ordinary rendering. The extra atlas and four fullscreen draws cost
memory and GPU time. Measure the tradeoff in the intended scene.
