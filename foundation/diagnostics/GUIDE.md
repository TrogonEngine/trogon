# Inspect frames and diagnose crashes

Find out why a frame was slow. This plugin times every frame, reports hitches, notices when the game hangs and writes crash reports.

[Documentation](https://trogonengine.github.io/docs/diagnostics/) · [All modules](https://trogonengine.github.io/docs/modules/) · [Changelog](https://trogonengine.github.io/docs/changelogs/diagnostics/)

## Install

```sh
go get github.com/trogonengine/trogon@latest
```

Needs Go 1.27 or later.

## Add it to a game

This headless example keeps a two-frame history. Register the plugin when creating the app and read its `perf.Source` after startup.

```go
package main

import (
	"context"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/diagnostics"
)

func main() {
	diag := diagnostics.NewPlugin(diagnostics.Config{Dir: "reports", RingFrames: 2})
	app := core.NewApp(diag)
	if err := app.Start(); err != nil {
		panic(err)
	}
	defer app.Shutdown()
	defer diag.ReportPanic()

	driver := core.ManualDriver{Frames: 4}
	if err := driver.Drive(context.Background(), app); err != nil {
		panic(err)
	}
	src, ok := app.Resource[perf.Source]()
	if !ok {
		panic("missing diagnostics source")
	}
	fmt.Println(src.Stats().Frames, "completed")
	for _, frame := range src.Frames(nil) {
		fmt.Println("frame", frame.Frame)
	}
}
```

The program prints `3 completed`, then `frame 2` and `frame 3`. An update closes the previous frame, including any redraws. The fourth frame is still open. Renderer counters include the first draw and exclude startup work.

`Stats().Frames` counts every completed frame, while `Stats().Recent` covers only the retained history (300 frames by default). `Frames(dst)` appends a copy to `dst`, oldest first. [The snapshot test](source_test.go) checks that earlier copies survive when the history wraps.

## Interpret a slow frame

- `Period` includes time between updates. Hitch detection compares `Update + Draw` to `HitchThreshold`, which defaults to twice the frame budget. A frame that changes app state is exempt. A negative threshold disables detection.
- `Stats().Hitches` counts slow frames even when the writer is busy or the report limit or cooldown suppresses a file. Check `LastHitchReport` for the latest saved JSON. Enable `FlightTrace` to include an execution trace when available.
- The watchdog checks individual update and draw halves. `HangLimit` defaults to five seconds. A negative value disables the watchdog. Enable `StallLimit` only for a host that continuously drives frames, since it also checks the gaps between halves.

## Diagnose a scene inside a running game

Keep a reference to the diagnostics plugin. Call `diag.BeginScene("garden")` on the frame thread after entering a scene or restoring a checkpoint. Use a display label safe for reports. This starts a new analysis window and leaves the full frame history and lifetime totals intact.

Read `src.Stats().Diagnosis` from Go, `stats.diagnosis` from `perf.stats`, or `diagnosis` from a saved hitch report. No MCP connection is needed for local diagnosis. The report identifies the worst frame and its longest measured stage. It also counts how often slow frames coincided with a GC pause or shader pipeline compilation. Check those events in context before assigning a cause. Render-stage time measures host work and can include waits.

| Status | Evidence |
| --- | --- |
| `no_data` | No completed active frames for the current scene. Transitions and hidden frames are excluded. |
| `ok` | The frames in this window stayed within the configured limits. |
| `spike` | Work exceeded `FrameBudget` at least once. |
| `recurring` | At least 30 frames were observed and at least 10% exceeded the frame budget. |
| `dropped_time` | The simulation clock dropped time outside an application state transition. |
| `heap_growth` | Four or more consecutive post-GC samples increased by at least 8 MiB in total. Loading a scene can cause this. Repeat with the same content before investigating a leak. |
| `heap_budget` | Live Go heap after collection exceeded `Config.HeapBudget` in bytes. Zero disables this check. |
| `vram_budget` | Renderer memory exceeded the device budget. |

Memory warnings take priority over dropped time and frame warnings. The underlying counters stay available. The live heap and renderer memory reflect the entire process and device. Changing scenes clears the timing window but does not free those allocations.

### Investigate simulation time loss

The clock consumes the interval since the last update before running the current ticks. A loss at frame 13 may follow slow work at frame 12. `drop_frames` counts affected frames. `dropped_ns` adds their lost simulation time. `largest_drop` records the largest event, preferring the most recent on a tie. A deliberate one-tick clamp on a focus or visibility change stays in raw frame and lifetime totals and is excluded from this alert.

- Compare `input_ns` and `accepted_ns` before applying `time_scale`. At 60 ticks per second and a limit of four ticks per frame the clock can accept about 66.67 ms of real time. Accelerated simulation can exceed the tick limit even with no input clamp.
- When the preceding active frame is still in the same scene window, compare `previous_work_ns` with `outside_work_ns`. Their sum is the interval between update starts. A host can supply a different delta, for example during manual playback or display pacing.
- An instrumented window also reports `window.elapsed_ns` before pacing and may report waits for the FPS limiter, idle sleeps and `after_draw_ns`. The latter spans the end of the last presented draw callback through the next update, including event delivery. It does not isolate GPU execution. These intervals overlap the previous period.
- `signal` selects a check for this event. A scaled tick overflow takes priority. A window wait longer than half its interval points to `fps_limit`, `idle` or `after_draw`. Otherwise inspect the supplied delta, previous frame work or time outside the stages. Missing adjacent frames leave only the clock evidence.
- `drop_signal` names the most frequent observation across all affected frames. `signal_frames` counts its occurrences. On a tie, the largest loss wins if its signal is among the tied observations. The recommendation for `dropped_time` follows this frequency so one spike cannot hide a repeating wait.

Saved hitch reports still use update and draw work as the trigger. An idle wait by itself will not write a report. Read the rolling diagnosis or use `-diagnose` for loss alerts.

To inspect object costs, import `github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile` and call `sceneprofile.Capture(store, registry)` on the frame thread outside simulation systems. Supply the current `world.Store` and an `assets.Registry`, or nil for a headless world. The snapshot lists all entities, including non-spatial graph hosts, and the full sizes of their referenced assets. `SceneRAM` counts component slots at the registered Go type size, interned text and array element bytes, and the union of reachable byte ranges for loaded assets. This includes strings, pointed-to structures and slice capacities, with nested references followed through initialized elements. Aliased ranges count once. Each object shows the full referenced bytes, split into exclusive and shared regions within this scene. The scene total equals the sum of exclusive bytes plus `SharedBytes`. Opaque data such as map storage sets `Partial` on the asset. Missing assets are identified separately. The count excludes allocator overhead, caches, registry tables and physical page residency. Capture on demand because the operation scans the scene and allocates an owned snapshot. Missing assets stay unloaded.

Scene snapshots report decimal MB alongside byte counts. One byte equals 0.000001 MB. With the [Trogon Go extension](../../tools/forks/go/README.md), `sceneprofile.HeapBlocksEnabled` is true and `Snapshot.Heap` and `Object.Heap` also report distinct allocator slots. Block totals include unused capacity, allocator rounding and possible metadata. A shared block contributes its full size to every referring object and only once to the scene.

To compare two points in one scene, keep `before := sceneprofile.Capture(store, registry).Baseline()`. Later, call `now := sceneprofile.Capture(store, registry)` and `changes := now.Compare(before)` before sorting or filtering. Sum `ExclusiveChange` across all current rows, subtract `changes.RemovedRAM` and add `changes.SharedChange` to obtain the scene delta. Each object's `RAMChange` describes its own full references. Discard the baseline when reloading or rewinding. It retains IDs and counts only.

Games built with `authoring/editor/starter` accept `-diagnose` to log changes and save hitch reports locally. The built-in provider uses the project's FPS cap or 60 FPS and warns above 512 MiB of live Go heap. Sharing with `-agent` alone exposes in-memory diagnostics without enabling file reports. A custom statistics provider keeps its own settings.

In a standalone window, `-diagnose` logs **Game startup** after the first image. Timing starts before reading project settings. `window_setup` covers opening the window and obtaining a usable graphics device. `app_start` includes plugin initialization and loading the initial scene. An opaque menu can appear before simulation. Transparent menus and HUDs wait for the normal composite. The largest stage and a suggested check describe the first image only.

If the simulation runs without an image, `waiting_for_view` means the latest frame packet contains no view for the window. Check for an active camera or a custom view producer. A window view with no confirmed presentation reports `waiting_for_present`. Neither state invents an elapsed time for an image that has yet to appear.

**Game scene drawn** records the first presentation of the launch scene with no renderer omissions. Unrelated background builds can still be pending. Both times are observed at the next update, so they include event loop delays. A scene switch or restore cancels unfinished measurement. The [MCP guide](../../docs/guides/studio-tools.md#inspect-game-startup) lists the same measurements in nanoseconds.

When `-diagnose` finds recurring slow frames with `FixedUpdate` as the worst stage, it observes the next 60 simulation ticks. It also starts this check if the largest simulation loss follows a frame dominated by simulation work, or if fixed updates alone exceed the whole frame budget in at least 10% of 30 or more frames. The latter count, `fixed_over_budget_frames`, remains visible when another warning takes priority. An ongoing or completed sample prevents automatic replacement until the scene changes or is restored. A manual MCP request can replace a completed sample.

The game logs **Game logic sample** and up to three **Scene handler time** records. Compare the combined `handler_ns` against `tick_ns`. If the measured handlers take at most half the time, check other simulation systems before optimizing the highest-ranked script. The interval follows the warning and cannot establish what caused an earlier spike. The observer uses the normal game clock, with no extra simulation steps. See [profiling through MCP](../../docs/guides/studio-tools.md#diagnose-the-running-engine) for fields and requests.

On the first memory warning in each scene visit, `-diagnose` also logs up to three objects and the largest referenced resident asset, including its owner count. Heap warnings rank referenced data. VRAM warnings rank upload source bytes, which exclude driver overhead and render targets. Look up the logged IDs in the Studio profiler or with `play.profile`. A large object is a lead to investigate. Its current cost alone cannot explain an earlier spike or establish a leak.

The scan runs on the frame thread and allocates a snapshot. Its duration appears as `scan_time`. A scene change or checkpoint restore allows another scan. Frame time warnings alone never trigger a scan.

## Record CPU and heap profiles

In Studio open **Performance profiler → Overview → CPU and heap**. To record startup in the Studio command or a standalone starter game, pass `-profile-dir` with a local directory and optionally `-profile-for` with a duration. Recording ends after ten seconds by default or on clean shutdown. Each run creates its own folder. The CPU profiler is process-wide and accepts one recording at a time. Treat the files as private because native profiles can include source paths. MCP clients cannot start a native capture or choose its destination.

```sh
./trogon-player -project ./game -profile-dir ./profiles -profile-for 10s
```

Run these commands inside the new recording folder. Keep the matching unstripped binary and source for line-level inspection.

```sh
go tool pprof -top cpu.pprof
go tool pprof -tags cpu.pprof
go tool pprof -top -sample_index=inuse_space -base before.pprof after.pprof
go tool pprof -top -sample_index=alloc_space -base before.pprof after.pprof
```

- `cpu.pprof` samples CPU use across all threads. The labels `trogon.plugin` and `trogon.system` identify work inside scheduled systems. Waiting can increase wall time with very few CPU samples. Use the interactive `go tool pprof cpu.pprof` commands `top -cum` and `list` to follow callers and source lines.
- `before.pprof` and `after.pprof` describe the Go heap after a forced collection at each boundary. Compare live memory with `inuse_space` and allocation volume with `alloc_space`. A retained difference can include caches and profiling work. Repeat the same workload before concluding that memory leaks.
- `process.json` records elapsed time and differences in process-wide Go allocation, free and GC counters. These include background work and recording overhead. The heap profiles attribute blocks to allocation stacks by sampling. For a separate, slower run with every Go heap block recorded from process start, set `GODEBUG=memprofilerate=1` in the process environment. Check `heap_sample_rate_bytes` in the result. Neither method assigns exact RSS or device memory to individual scene objects.
- `systems.json` groups complete active frames by scene visit. Each window includes frame work percentiles, system timings and a timeline. Captures skip transitions and frames that straddle the capture boundaries. They preserve the first frames up to `capacity_frames`, bounded by the requested duration, system count and a 4,096-frame maximum. Check `omitted_frames` for overflow. CPU and heap profiles still cover the requested interval unless shutdown interrupts it.

The Studio and starter profilers use exact allocation counters by default. Reading them at frame boundaries briefly pauses Go execution. The starter keeps profiling off in ordinary games. Explicitly passing `-exact-allocs` enables diagnosis in the game. For timing benchmarks pass `-exact-allocs=false` to use cheaper, approximate frame counts. The heap sampling rate and per-frame counting are independent. In custom hosts set `Config.ExactAllocs` to opt in.

Custom hosts can enable `diagnostics.Config.MeasureSystems`, assert `perf.SystemSource` on the statistics provider and request `SystemProfile()`. The returned snapshot is independent of later frames. The system timer excludes the diagnostic systems themselves. The summary uses nearest ranks over active frames. A system's distribution counts only frames where the system ran. Repeated draws and catch-up ticks contribute multiple calls to that frame. Avoid summing parallel durations. For an explicit local recording call `Plugin.Record` and poll `Capture.Result`.

## Reports

Reports go to `Config.Dir`, which defaults to `trogon-diag` in the system temporary directory. Defer [`ReportPanic`](crash.go) directly on the goroutine running the frame loop. It writes a report and rethrows the panic. `FatalOutput` separately enables process-wide runtime crash output.

Enable [`Bundles`](bundle.go) to keep each crash, error, hang or stall report with its build information and any configured log tail, replay header and trace. The plugin keeps the ten newest bundles by default. With `Redact` on, the text in them names neither the home directory nor the user. The runtime writes its own crash output while the process dies, so the plugin redacts that file at the next start, or when the game calls `Upload`. Hitch reports remain separate.

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test ./...
```

One test starts a process that panics on purpose, to check the crash report.

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. The engine modules share one [version](../../VERSION) and tag. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

[GPL v3](../../LICENSE).
