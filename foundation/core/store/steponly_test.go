package store_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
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

type ping struct{}

// pinging makes every play world but those in quiet emit a ping each tick, and
// spawn an entity for each ping it hears.
func pinging(heard map[string]int, quiet string) func(app *core.App) error {
	events := core.Types(core.T[ping]())
	return func(app *core.App) error {
		return app.MustResource[cw.Systems]().AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{Name: "game.ping", WritesRes: core.Types(core.T[*cw.CommandBuffer]()), Before: []string{"world.flush"},
				Emits: events, Consumes: events},
			Run: func(ctx *core.SystemCtx, w *core.World, _ cw.Store) {
				b := cw.Commands(ctx, w)
				for range ctx.Events[ping]() {
					heard[w.Name()]++
					b.Add(b.Spawn(), cw.TransformComponentID)
				}
				if w.Name() != quiet {
					ctx.Emit(ping{})
				}
			},
		})
	}
}

// TestStepOnlyWorldHearsItsOwnEvents: an event of a step-only world waits for
// that world's next tick, however many free ticks the App runs meanwhile.
func TestStepOnlyWorldHearsItsOwnEvents(t *testing.T) {
	run := func(free int) (uint64, int) {
		heard := map[string]int{}
		app := startApp(t, pinging(heard, ""))
		ws, err := app.CreateWorld(core.WorldConfig{Name: "ws", Mode: core.WorldPlay, Seed: 7, StepOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		for range 5 {
			if err := ws.RequestTicks(1); err != nil {
				t.Fatal(err)
			}
			for range 1 + free {
				frame(t, app)
			}
		}
		return ws.StateHash(), heard["ws"]
	}
	h0, n0 := run(0)
	h3, n3 := run(3)
	if n0 != 4 || n3 != 4 {
		t.Errorf("5 ticks heard %d events, and %d with free ticks between them, want 4", n0, n3)
	}
	if h0 != h3 {
		t.Errorf("the hash depends on the App's free ticks: %x and %x", h0, h3)
	}
}

// TestWorldsDoNotHearOthers: neither a step-only world nor a play world made
// later hears the events of a play world.
func TestWorldsDoNotHearOthers(t *testing.T) {
	t.Run("step-only", func(t *testing.T) {
		heard := map[string]int{}
		app := startApp(t, pinging(heard, "quiet"))
		createWorld(t, app, "pie", core.WorldPlay)
		ws, err := app.CreateWorld(core.WorldConfig{Name: "quiet", Mode: core.WorldPlay, StepOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := ws.RequestTicks(5); err != nil {
			t.Fatal(err)
		}
		for range 5 {
			frame(t, app)
		}
		if heard["quiet"] != 0 || heard["pie"] != 4 {
			t.Errorf("heard %v, want 4 in pie alone", heard)
		}
	})
	t.Run("next world", func(t *testing.T) {
		heard := map[string]int{}
		app := startApp(t, pinging(heard, "quiet"))
		pie, _ := createWorld(t, app, "pie", core.WorldPlay)
		frame(t, app)
		if err := app.DestroyWorld(pie); err != nil {
			t.Fatal(err)
		}
		createWorld(t, app, "quiet", core.WorldPlay)
		frame(t, app)
		if heard["quiet"] != 0 {
			t.Errorf("a new world heard %d events of the destroyed one", heard["quiet"])
		}
	})
}

// TestStepOnlyEventLimit: the limit a plugin set on the App's bus holds for a
// step-only world too.
func TestStepOnlyEventLimit(t *testing.T) {
	app := startApp(t, func(app *core.App) error {
		_, err := app.Events().Register[ping](core.EventOptions{Limit: 2})
		return err
	})
	ws, err := app.CreateWorld(core.WorldConfig{Name: "ws", Mode: core.WorldPlay, StepOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	bus := ws.Events()
	if bus == app.Events() {
		t.Fatal("a step-only world shares the App's events")
	}
	if !bus.Emit(ping{}) || !bus.Emit(ping{}) || bus.Emit(ping{}) {
		t.Errorf("limit %d, want 2", bus.Queue[ping]().Limit())
	}
}
