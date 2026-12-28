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

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/perf"
	"github.com/trogonengine/trogon/diagnostics"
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

## Reports

Reports go to `Config.Dir`, which defaults to `trogon-diag` in the system temporary directory. Defer [`ReportPanic`](crash.go) directly on the goroutine running the frame loop. It writes a report and rethrows the panic. `FatalOutput` separately enables process-wide runtime crash output.

Enable [`Bundles`](bundle.go) to keep each crash, error, hang or stall report with its build information and any configured log tail, replay header and trace. The plugin keeps the ten newest bundles by default. With `Redact` on, the text in them names neither the home directory nor the user. The runtime writes its own crash output while the process dies, so the plugin redacts that file at the next start, or when the game calls `Upload`. Hitch reports remain separate.

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test ./...
```

One test starts a process that panics on purpose, to check the crash report.

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. The engine modules share one [version](../VERSION) and tag. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

[GPL v3](../LICENSE).
