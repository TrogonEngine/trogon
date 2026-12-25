package world_test

import (
	"testing"

	"github.com/trogonengine/trogon/core"
	cw "github.com/trogonengine/trogon/core/contracts/world"
)

// TestStepOnlyWorldSkipsFreeTicks: a per-world FixedUpdate system runs on
// a step-only world only on the ticks requested of it, while a free play
// world beside it runs every tick; the same requested ticks give the same
// entities and state hash as in an App whose clock ran much further.
func TestStepOnlyWorldSkipsFreeTicks(t *testing.T) {
	spawner := func(app *core.App) error {
		return app.MustResource[cw.Systems]().AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{Name: "game.spawner", WritesRes: core.Types(core.T[*cw.CommandBuffer]()), Before: []string{"world.flush"}},
			Run: func(ctx *core.SystemCtx, w *core.World, _ cw.Store) {
				b := cw.Commands(ctx, w)
				b.Add(b.Spawn(), cw.TransformComponentID)
			},
		})
	}
	run := func(free int) (uint64, int, int) {
		app := startApp(t, spawner)
		_, pie := createWorld(t, app, "pie", core.WorldPlay)
		ws, err := app.CreateWorld(core.WorldConfig{Name: "ws:a", Mode: core.WorldPlay, Seed: 7, StepOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		s, _ := cw.StoreOf(ws)
		for range free {
			frame(t, app)
		}
		if s.Len() != 0 {
			t.Fatalf("free ticks ran the step-only world's systems: %d entities", s.Len())
		}
		if err := ws.RequestTicks(2); err != nil {
			t.Fatal(err)
		}
		for range 4 {
			frame(t, app)
		}
		return ws.StateHash(), s.Len(), pie.Len()
	}
	h1, n1, p1 := run(1)
	h2, n2, p2 := run(25)
	if n1 != 2 || n2 != 2 {
		t.Fatalf("step-only world has %d and %d entities after 2 requested ticks, want 2", n1, n2)
	}
	if p1 != 5 || p2 != 29 {
		t.Errorf("free play world: %d and %d entities, want 5 and 29", p1, p2)
	}
	if h1 != h2 {
		t.Errorf("the step-only world's hash depends on the App's free ticks: %x vs %x", h1, h2)
	}
}
