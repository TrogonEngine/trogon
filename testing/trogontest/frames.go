// Package trogontest helps tests drive an [core.App] frame by frame while
// work finishes on other goroutines: asset loads, uploads and shader
// compiles.
//
// A test that runs a fixed number of frames and then expects loaded assets
// is flaky on a machine with one CPU. With GOMAXPROCS=1 a hundred frames
// can all run before the asset loader's goroutines are scheduled at all.
// [FrameUntil] and [Until] run frames until a condition holds, yield
// between them, and give up after a real-time [Timeout] rather than a frame
// count.
package trogontest

import (
	"fmt"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Timeout is how long [FrameUntil] and [Until] wait, in real time, unless the test's
// own deadline comes first.
const Timeout = 30 * time.Second

// pause is the sleep between frames. It parks the test's goroutine, so the
// loaders run even with GOMAXPROCS=1.
const pause = time.Millisecond

// FrameUntil runs frames of dt on app until done reports true, and returns
// the number of frames it ran. done is called after each frame, on the
// test's goroutine, so it may call t.Fatal. If done is still false after
// [Timeout], or close to the test's deadline, FrameUntil fails t with what
// it was waiting for and the number of assets still loading.
func FrameUntil(t testing.TB, app *core.App, dt time.Duration, what string, done func() bool) int {
	t.Helper()
	return until(t, what, func() bool {
		if err := app.Frame(dt); err != nil {
			t.Fatal(err)
		}
		return done()
	}, func() string { return fmt.Sprintf(", %d assets still loading", pending(app)) })
}

// Until calls step until it reports true, sleeping briefly between calls,
// and returns the number of calls. It is [FrameUntil] for a test whose own
// step function runs the frame, for example after requesting a tick. It
// fails t after [Timeout], or close to the test's deadline.
func Until(t testing.TB, what string, step func() bool) int {
	t.Helper()
	return until(t, what, step, func() string { return "" })
}

func until(t testing.TB, what string, step func() bool, detail func() string) int {
	t.Helper()
	start := time.Now()
	deadline := start.Add(Timeout)
	if d, ok := t.(interface{ Deadline() (time.Time, bool) }); ok {
		if end, ok := d.Deadline(); ok {
			// Leave a little of the test's time to report the failure.
			if end = end.Add(-time.Until(end) / 20); end.Before(deadline) {
				deadline = end
			}
		}
	}
	for n := 1; ; n++ {
		if step() {
			return n
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: not reached after %d frames in %v%s", what, n, time.Since(start).Round(time.Millisecond), detail())
		}
		time.Sleep(pause)
	}
}

// AssetsLoaded reports whether app's asset registry has finished every load
// it started. An app without an asset registry has nothing to load.
func AssetsLoaded(app *core.App) bool { return pending(app) == 0 }

func pending(app *core.App) int {
	reg, ok := app.Resource[assets.Registry]()
	if !ok || reg == nil {
		return 0
	}
	return reg.Pending()
}
