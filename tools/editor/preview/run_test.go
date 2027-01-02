package preview

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestPreviewClockStartupAndHitch(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	var clock previewClock
	now := time.Unix(1, 0)
	const delay = 5 * time.Second
	const pipe = 3 * time.Millisecond
	for i, want := range []time.Duration{nominalFrame, nominalFrame + pipe, delay + pipe} {
		if err := app.Frame(clock.begin(now, 1)); err != nil {
			t.Fatal(err)
		}
		if dt, _, _ := app.ClockInput(); dt != want {
			t.Fatalf("frame %d input %v, want %v", i+1, dt, want)
		}
		if i < 2 && (app.Time().Ticks != 1 || app.Clock().Dropped() != 0) {
			t.Fatalf("startup frame %d: %d ticks, dropped %v", i+1, app.Time().Ticks, app.Clock().Dropped())
		}
		// Give the startup picture and the first live draw the same cost.
		// Only the latter should produce a real catch-up loss.
		now = now.Add(delay)
		clock.complete(now)
		now = now.Add(pipe)
	}
	if app.Time().Ticks != app.Clock().MaxTicksPerFrame() || app.Clock().Drops() != 1 {
		t.Fatalf("live draw hitch: %d ticks, %d drops", app.Time().Ticks, app.Clock().Drops())
	}
}

func TestPreviewClockSlowAndPaused(t *testing.T) {
	var clock previewClock
	now := time.Unix(1, 0)
	step := func(draw, wait time.Duration, slow int, want time.Duration) {
		t.Helper()
		if dt := clock.begin(now, slow); dt != want {
			t.Fatalf("delta %v at 1/%d speed, want %v", dt, slow, want)
		}
		clock.complete(now.Add(draw))
		now = now.Add(draw + wait)
	}
	const ms = time.Millisecond
	step(3*ms, 5*ms, 1, nominalFrame)
	step(20*ms, 4*ms, 4, 2*ms) // A fast first picture keeps its true duration.
	step(2*ms, time.Second, 4, 6*ms)
	step(6*ms, 2*ms, 4, nominalFrame) // A paused step still advances one frame.
	step(5*ms, 3*ms, 4, 2*ms)
	step(0, 0, 1, 8*ms)
}
