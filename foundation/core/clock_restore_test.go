package core_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// TestClockRestore: Restore moves the tick counter, drops requested ticks
// and the accumulator's remainder, keeps the pause, and the next tick is
// the one after the restored tick.
func TestClockRestore(t *testing.T) {
	app, ran := tickApp(t, core.FrameConfig{TickRate: 100, MaxTicksPerFrame: 10})
	clk := app.Clock()
	if err := app.Frame(55 * ms); err != nil { // 5 ticks and half a tick left over
		t.Fatal(err)
	}
	if clk.Tick() != 5 || *ran != 5 {
		t.Fatalf("tick %d, ran %d; want 5", clk.Tick(), *ran)
	}
	clk.SetPaused(true)
	clk.RequestTicks(7)
	clk.Restore(2)
	if clk.Tick() != 2 || clk.RequestedTicks() != 0 || clk.Alpha() != 1 || !clk.Paused() {
		t.Fatalf("after Restore(2): tick %d, requested %d, alpha %v, paused %v", clk.Tick(), clk.RequestedTicks(), clk.Alpha(), clk.Paused())
	}
	clk.RequestTicks(1)
	if err := app.Frame(0); err != nil {
		t.Fatal(err)
	}
	if clk.Tick() != 3 || *ran != 6 {
		t.Fatalf("one step after Restore(2): tick %d, ran %d; want 3 and 6", clk.Tick(), *ran)
	}
	// The half tick was dropped: resumed, 5 ms is not enough for a tick.
	clk.SetPaused(false)
	if err := app.Frame(5 * ms); err != nil {
		t.Fatal(err)
	}
	if clk.Tick() != 3 {
		t.Fatalf("tick %d after 5 ms; the accumulator kept time across Restore", clk.Tick())
	}
}
