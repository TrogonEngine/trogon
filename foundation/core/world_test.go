package core_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// TestWorldHooks checks the world factory: Create hooks run in plugin
// order, Destroy hooks in reverse, a failed Create unwinds the hooks that
// ran, and Shutdown destroys live worlds before any plugin shuts down.
func TestWorldHooks(t *testing.T) {
	j := &journal{}
	failCreate := ""
	hooks := func(id string) func(*core.App) error {
		return func(app *core.App) error {
			return app.AddWorldHooks(core.WorldHooks{
				Owner: id,
				Create: func(w *core.World) error {
					j.add("create:" + id + ":" + w.Name())
					if failCreate == id {
						return errors.New("boom")
					}
					w.SetResource(id + "-state")
					return nil
				},
				Destroy: func(w *core.World) error {
					j.add("destroy:" + id + ":" + w.Name())
					return nil
				},
			})
		}
	}
	a := &fake{id: "a", provides: caps("a"), j: j, onBuild: hooks("a")}
	b := &fake{id: "b", requires: caps("a"), j: j, onBuild: hooks("b")}
	app := core.NewApp(b, a)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateWorld(core.WorldConfig{Name: "edit:room", Mode: core.WorldEdit}); err != nil {
		t.Fatal(err)
	}
	play, err := app.CreateWorld(core.WorldConfig{Name: "pie", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := play.Resource[string](); s != "b-state" {
		t.Errorf("resource %q: the last hook to set it should win", s)
	}
	if _, err := app.CreateWorld(core.WorldConfig{Name: "pie", Mode: core.WorldPlay}); !errors.Is(err, core.ErrWorld) {
		t.Errorf("duplicate name: %v", err)
	}
	failCreate = "b"
	if _, err := app.CreateWorld(core.WorldConfig{Name: "ws", Mode: core.WorldPlay}); err == nil {
		t.Error("failing Create hook: no error")
	}
	if _, ok := app.World("ws"); ok {
		t.Error("a world whose creation failed is live")
	}
	if got := len(app.Worlds()); got != 2 {
		t.Errorf("%d live worlds, want 2", got)
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"build:a", "build:b", "init:a", "init:b",
		"create:a:edit:room", "create:b:edit:room",
		"create:a:pie", "create:b:pie",
		"create:a:ws", "create:b:ws", "destroy:a:ws",
		"destroy:b:pie", "destroy:a:pie",
		"destroy:b:edit:room", "destroy:a:edit:room",
		"shutdown:b", "shutdown:a",
	}
	if !slices.Equal(j.events, want) {
		t.Errorf("journal\n got %q\nwant %q", j.events, want)
	}
}

// TestWorldResourcesAreScoped checks that two worlds of one App keep
// separate resources and that App resources are a different scope.
func TestWorldResourcesAreScoped(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	edit, _ := app.CreateWorld(core.WorldConfig{Name: "edit", Mode: core.WorldEdit})
	play, _ := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	type grid struct{ cells int }
	edit.SetResource(&grid{cells: 1})
	play.SetResource(&grid{cells: 2})
	if g := edit.MustResource[*grid](); g.cells != 1 {
		t.Errorf("edit grid %d", g.cells)
	}
	if g := play.MustResource[*grid](); g.cells != 2 {
		t.Errorf("play grid %d", g.cells)
	}
	if app.HasResource[*grid]() {
		t.Error("a world resource leaked into the App")
	}
	if !play.RemoveResource[*grid]() || play.HasResource[*grid]() || !edit.HasResource[*grid]() {
		t.Error("RemoveResource on one world")
	}
}

func TestWorldErrors(t *testing.T) {
	app := core.NewApp()
	if _, err := app.CreateWorld(core.WorldConfig{Name: "w", Mode: core.WorldPlay}); !errors.Is(err, core.ErrLifecycle) {
		t.Errorf("CreateWorld before Start: %v", err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	if err := app.AddWorldHooks(core.WorldHooks{}); !errors.Is(err, core.ErrLifecycle) {
		t.Errorf("AddWorldHooks after Start: %v", err)
	}
	for _, cfg := range []core.WorldConfig{{Mode: core.WorldPlay}, {Name: "x"}, {Name: "x", Mode: 9}} {
		if _, err := app.CreateWorld(cfg); !errors.Is(err, core.ErrWorld) {
			t.Errorf("CreateWorld(%+v): %v", cfg, err)
		}
	}
	w, _ := app.CreateWorld(core.WorldConfig{Name: "w", Mode: core.WorldPlay})
	if err := app.DestroyWorld(w); err != nil {
		t.Fatal(err)
	}
	if err := app.DestroyWorld(w); !errors.Is(err, core.ErrWorld) {
		t.Errorf("second DestroyWorld: %v", err)
	}
	if _, err := w.Commands().Submit(&core.Batch{}); core.CodeOf(err) != core.CodeNotFound {
		t.Errorf("Submit to a destroyed world: %v", err)
	}
}

// TestStateHashCadence checks decision 0023 option A: an automatic hash at
// the end of every tick whose number is a multiple of the interval, the
// default interval, changing it at run time, and turning it off.
func TestStateHashCadence(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	def, _ := app.CreateWorld(core.WorldConfig{Name: "default", Mode: core.WorldPlay})
	every3, _ := app.CreateWorld(core.WorldConfig{Name: "every3", Mode: core.WorldPlay, StateHashInterval: 3})
	off, _ := app.CreateWorld(core.WorldConfig{Name: "off", Mode: core.WorldPlay, StateHashInterval: -1})
	edit, _ := app.CreateWorld(core.WorldConfig{Name: "edit", Mode: core.WorldEdit, StateHashInterval: 1})
	if def.StateHashInterval() != core.DefaultStateHashInterval || off.StateHashInterval() != 0 {
		t.Fatalf("intervals %d, %d", def.StateHashInterval(), off.StateHashInterval())
	}
	ticks := map[string][]uint64{}
	for _, w := range []*core.World{def, every3, off, edit} {
		w.OnStateHash(func(r core.StateHashRecord) {
			ticks[w.Name()] = append(ticks[w.Name()], r.Tick)
			if r.Hash != w.StateHash() {
				t.Errorf("%s: recorded hash differs from StateHash at the same point", w.Name())
			}
		})
	}
	step := func(n int) {
		for range n {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
		}
	}
	step(60)
	every3.SetStateHashInterval(20)
	step(60)
	if got, want := ticks["default"], []uint64{60, 120}; !slices.Equal(got, want) {
		t.Errorf("default interval hashed at %v, want %v", got, want)
	}
	if got := ticks["every3"]; len(got) != 20+3 || got[0] != 3 || got[19] != 60 || got[20] != 80 {
		t.Errorf("interval 3 then 20 hashed at %v", got)
	}
	if len(ticks["off"]) != 0 || len(ticks["edit"]) != 0 {
		t.Errorf("hashes from a world with hashing off or an edit world: %v", ticks)
	}
	if r, ok := def.LastStateHash(); !ok || r.Tick != 120 {
		t.Errorf("LastStateHash %+v %v", r, ok)
	}
}

// TestStateHashSources checks that the hash covers tick, seed and sources,
// and does not depend on the order sources were added in.
func TestStateHashSources(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	mk := func(name string, seed uint64, order ...string) *core.World {
		w, err := app.CreateWorld(core.WorldConfig{Name: name, Mode: core.WorldPlay, Seed: seed})
		if err != nil {
			t.Fatal(err)
		}
		for _, src := range order {
			v := uint64(len(src))
			if err := w.AddStateHashSource(src, func(h *core.StateHasher) { h.Uint64(v) }); err != nil {
				t.Fatal(err)
			}
		}
		return w
	}
	a := mk("a", 1, "physics", "rng", "components")
	b := mk("b", 1, "components", "physics", "rng")
	c := mk("c", 2, "components", "physics", "rng")
	d := mk("d", 1, "components", "physics")
	if a.StateHash() != b.StateHash() {
		t.Error("source order changed the hash")
	}
	if a.StateHash() == c.StateHash() || a.StateHash() == d.StateHash() {
		t.Error("seed or source set did not change the hash")
	}
	before := a.StateHash()
	if err := (core.ManualDriver{}).Step(app); err != nil {
		t.Fatal(err)
	}
	if a.StateHash() == before {
		t.Error("the tick is not in the hash")
	}
	if err := a.AddStateHashSource("rng", func(*core.StateHasher) {}); !errors.Is(err, core.ErrWorld) {
		t.Errorf("duplicate source: %v", err)
	}
}

func TestSystemShutdownStopsStageBeforeTeardown(t *testing.T) {
	for _, standalone := range []bool{false, true} {
		app := core.NewApp()
		var w *core.World
		if err := app.AddSystem(core.FixedUpdate, core.System{Name: "finish", Run: func(*core.SystemCtx) {
			if err := app.Shutdown(); err != nil {
				t.Fatal(err)
			}
			if !w.Alive() {
				t.Error("world torn down inside its current system")
			}
		}}); err != nil {
			t.Fatal(err)
		}
		if err := app.AddSystem(core.FixedUpdate, core.System{Name: "later", After: []string{"finish"}, Run: func(*core.SystemCtx) { t.Error("ran after shutdown") }}); err != nil {
			t.Fatal(err)
		}
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		var err error
		w, err = app.CreateWorld(core.WorldConfig{Name: "room", Mode: core.WorldPlay})
		if err != nil {
			t.Fatal(err)
		}
		if standalone {
			err = app.RunStage(core.FixedUpdate)
		} else {
			err = (core.ManualDriver{}).Step(app)
		}
		if !errors.Is(err, core.ErrLifecycle) || w.Alive() {
			t.Fatalf("step=%v, world alive=%v", err, w.Alive())
		}
	}
}

func TestHashCallbackRefusesTeardown(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	a, err := app.CreateWorld(core.WorldConfig{Name: "a", Mode: core.WorldPlay, StateHashInterval: 1})
	if err != nil {
		t.Fatal(err)
	}
	b, err := app.CreateWorld(core.WorldConfig{Name: "b", Mode: core.WorldPlay, StateHashInterval: 1})
	if err != nil {
		t.Fatal(err)
	}
	hashes := 0
	a.OnStateHash(func(core.StateHashRecord) {
		hashes++
		if err := app.Shutdown(); !errors.Is(err, core.ErrLifecycle) {
			t.Errorf("Shutdown during hash dispatch: %v", err)
		}
		for _, w := range []*core.World{a, b} {
			if err := app.DestroyWorld(w); !errors.Is(err, core.ErrLifecycle) {
				t.Fatalf("destroy %s: %v", w.Name(), err)
			}
		}
	})
	stepApp(t, app, 1)
	if _, ok := b.LastStateHash(); !ok || hashes != 1 {
		t.Fatal("dispatch did not complete")
	}
	if err := app.DestroyWorld(a); err != nil {
		t.Fatal(err)
	}
}
