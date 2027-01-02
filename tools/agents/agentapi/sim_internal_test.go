//go:build agentapi

package agentapi

import (
	"fmt"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// A call that gives up takes back its own ticks only: those that were asked
// for before and after it run, and the later call waits for no more than that.
func TestEndWaitKeepsOtherTicks(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	w, err := app.CreateWorld(core.WorldConfig{Name: "w", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	p := &Plugin{app: app}
	first, second, third := p.requestTicks(w, 5), p.requestTicks(w, 100), p.requestTicks(w, 7)
	if n := p.endWait(second); n != 100 {
		t.Errorf("took %d ticks back, want 100", n)
	}
	clk := app.Clock()
	if first.target != 5 || third.target != 12 || clk.RequestedTicks() != 12 || p.stepsEnd != 12 {
		t.Errorf("targets %d and %d, %d ticks queued up to %d", first.target, third.target, clk.RequestedTicks(), p.stepsEnd)
	}
	for clk.RequestedTicks() > 0 {
		if err := app.Frame(0); err != nil {
			t.Fatal(err)
		}
	}
	if n := p.endWait(first) + p.endWait(third); n != 0 || clk.Tick() != 12 || len(p.steps) != 0 {
		t.Errorf("took %d ticks back at tick %d, %d waits left", n, clk.Tick(), len(p.steps))
	}
}

// A restore drops the ticks asked for. A call that waited for them takes none
// of those that another call asked for since.
func TestDroppedWaitTakesNoTicks(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	for _, stepOnly := range []bool{false, true} {
		w, err := app.CreateWorld(core.WorldConfig{Name: fmt.Sprint(stepOnly), Mode: core.WorldPlay, StepOnly: stepOnly})
		if err != nil {
			t.Fatal(err)
		}
		p := &Plugin{app: app}
		ws := &worldState{ents: newMemEntities(app.Schemas())}
		snap, err := p.checkpoint(w, ws, "snap")
		if err != nil {
			t.Fatal(err)
		}
		before := p.requestTicks(w, 100)
		if err := p.restore(&session{}, w, ws, snap); err != nil {
			t.Fatal(err)
		}
		since := p.requestTicks(w, 10)
		if n := p.endWait(before); n != 0 || since.target != 10 {
			t.Errorf("step-only %t: took %d ticks back, the later call waits for tick %d", stepOnly, n, since.target)
		}
		p.endWait(since)
	}
}
