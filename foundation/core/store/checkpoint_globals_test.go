package store_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// TestCheckpointKeepsStaleGlobals: a hull driven after propagation carries a
// muzzle, and a system before propagation records where the muzzle is, as
// one that fires a shot does. At the checkpoint the poses are a tick
// behind, and a replay from it must read the same ones.
func TestCheckpointKeepsStaleGlobals(t *testing.T) {
	hull, muzzle, spare := worldtest.ID(1), worldtest.ID(2), worldtest.ID(3)
	app := startApp(t, func(app *core.App) error {
		sys := app.MustResource[cw.Systems]()
		if err := sys.AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{
				Name: "fire", Before: []string{"world.propagate"},
				Reads: core.Types(core.T[cw.GlobalTransform]()), Writes: core.Types(core.T[worldtest.Body]()),
			},
			Run: func(ctx *core.SystemCtx, _ *core.World, s cw.Store) {
				m, _ := s.Lookup(muzzle)
				h, _ := s.Lookup(hull)
				cw.Write[worldtest.Body](ctx, s).Get(h).Position = cw.Read[cw.GlobalTransform](ctx, s).Get(m).Position
			},
		}); err != nil {
			return err
		}
		return sys.AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{Name: "drive", After: []string{"world.propagate"}, Writes: core.Types(core.T[cw.Transform]())},
			Run: func(ctx *core.SystemCtx, _ *core.World, s cw.Store) {
				h, _ := s.Lookup(hull)
				cw.Write[cw.Transform](ctx, s).Get(h).Position[0]++
			},
		})
	})
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, StepOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := cw.StoreOf(w)
	step := func() {
		t.Helper()
		if err := w.RequestTicks(1); err != nil {
			t.Fatal(err)
		}
		frame(t, app)
	}
	h := spawnWith(t, s, 1, cw.TransformComponentID, worldtest.BodyComponentID)
	m := spawnWith(t, s, 2, cw.TransformComponentID, cw.ParentComponentID)
	s.Get(m, cw.ParentComponentID).(*cw.Parent).Entity = hull
	s.HierarchyChanged()
	for range 3 {
		step()
	}
	// New since the last propagate, jumped, or with only one half of the
	// pair of transforms.
	n := spawnWith(t, s, 3, cw.TransformComponentID)
	s.Get(n, cw.TransformComponentID).(*cw.Transform).Position[1] = 9
	if err := s.Teleport(h); err != nil {
		t.Fatal(err)
	}
	only := spawnWith(t, s, 4, cw.GlobalTransformComponentID)
	s.Get(only, cw.GlobalTransformComponentID).(*cw.GlobalTransform).Position[2] = 5
	bare := spawnWith(t, s, 5, cw.TransformComponentID)
	if err := s.Remove(bare, cw.GlobalTransformComponentID); err != nil {
		t.Fatal(err)
	}

	poses := func() (out [5]cw.GlobalTransform) {
		for i := range out {
			e, _ := s.Lookup(worldtest.ID(i + 1))
			if g, ok := s.Get(e, cw.GlobalTransformComponentID).(*cw.GlobalTransform); ok {
				out[i] = *g
			}
		}
		return out
	}
	previous := func() (out [3]cw.GlobalTransform) {
		for i := range out {
			e, _ := s.Lookup(worldtest.ID(i + 1))
			out[i], _ = s.Previous(e)
		}
		return out
	}
	cp, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	tick, hash, at := w.Tick(), w.StateHash(), poses()
	step()
	wantHash, want, wantPrev := w.StateHash(), poses(), previous()
	for range 2 { // a checkpoint restores as often as asked
		if err := w.RestoreResources(cp); err != nil {
			t.Fatal(err)
		}
		if err := w.SetTick(tick); err != nil {
			t.Fatal(err)
		}
		if w.StateHash() != hash || poses() != at {
			t.Fatalf("restored hash %x, poses %v, want %x, %v", w.StateHash(), poses(), hash, at)
		}
		step()
		if w.StateHash() != wantHash || poses() != want {
			t.Errorf("the same tick again: hash %x, poses %v, want %x, %v", w.StateHash(), poses(), wantHash, want)
		}
		if got := previous(); got != wantPrev {
			t.Errorf("the same tick again blends from %v, want %v", got, wantPrev)
		}
	}
	if e, _ := s.Lookup(spare); s.Get(e, cw.GlobalTransformComponentID).(*cw.GlobalTransform).Position[1] != 9 {
		t.Error("the new entity was not propagated")
	}
}

// TestCheckpointGlobalWithoutTransforms: a world where no entity has a
// world.transform keeps its global transforms too.
func TestCheckpointGlobalWithoutTransforms(t *testing.T) {
	app := startApp(t, func(*core.App) error { return nil })
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, StepOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := cw.StoreOf(w)
	s.Propagate()
	e := spawnWith(t, s, 1, cw.GlobalTransformComponentID)
	s.Get(e, cw.GlobalTransformComponentID).(*cw.GlobalTransform).Position[2] = 5
	cp, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.RestoreResources(cp); err != nil {
		t.Fatal(err)
	}
	e, _ = s.Lookup(worldtest.ID(1))
	if g, ok := s.Get(e, cw.GlobalTransformComponentID).(*cw.GlobalTransform); !ok || g.Position[2] != 5 {
		t.Errorf("restored %+v, want z 5", g)
	}
}

func spawnWith(t *testing.T, s cw.Store, id int, comps ...core.ComponentID) cw.Entity {
	t.Helper()
	e, err := s.Spawn(worldtest.ID(id))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range comps {
		if _, err := s.Add(e, c); err != nil {
			t.Fatal(err)
		}
	}
	return e
}
