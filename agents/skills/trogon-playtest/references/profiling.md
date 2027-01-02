# Measuring a Trogon change

Use the same executable configuration, SDK, backend, device, display size, preset, seed, route, warm-up and sample count across comparisons. Record adaptive resolution, frame limit, build tags and PGO settings. Keep startup separate from steady state. Report raw values, units, samples and variation.

## Select a measurement

- For a simulation hot path, start with a package benchmark from `docs/guides/engine-performance.md`. For example, at SDK root run `go test -tags nullbackend -pgo=off -run '^$' -bench '^BenchmarkPropagate' -benchmem -count=3 ./core/store` with the selected wrapper. Compare allocation counts and elapsed time and replay the affected route.
- To diagnose an app, register `diagnostics.NewPlugin` and read `perf.Source` after startup. The next update closes the preceding frame. Inspect hitch reports, frame history and draw counters. See `diagnostics/GUIDE.md` for watchdog and crash handling. Keep crash files local unless sharing is requested.
- In shared Studio Play, if offered by `play`, request `{"op":"profile","group_by":"frame","sort":"work"}`, then `{"op":"profile","group_by":"system","sort":"p95","query":"FixedUpdate"}`. For object costs sample normal ticks with `sample_ticks`. The profiler observes the game without advancing it. Avoid waiting on a paused game. See `docs/guides/studio-tools.md` for asset ownership and memory comparisons. Shared references may count the same asset more than once.
- Distinguish CPU and GPU timing, process Go heap, allocation rate, referenced asset storage, process RSS and tracked GPU bytes. For a tagged Go fork, system allocations include work on the same goroutine. Check `go_runtime` and remeasure without `trogonruntime` before reporting release performance.
- For supported hardware use `go run -tags trogon_rayquery ./cmd/framebudget`. This requires a physical Vulkan adapter. Inspect `NativeRays`, median, p95, p99, worst and over-budget counts. These samples wait for GPU completion and exclude compositor presentation. See `cmd/framebudget/README.md`. Measure the actual game separately.
- For startup use Studio's `-profile-dir` and `-profile-for` flags. For a trusted Go preview, `-train-pgo DIR` records game CPU work. Stop normally, inspect with `go tool pprof` and compare `-game-pgo FILE` on the same workload. See `editor/docs/live-go.md` for process and worker boundaries.
