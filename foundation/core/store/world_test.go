package store_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/foundation/core/tools/schemagen/schemalock"
)

// TestConformance runs the contracts/world conformance suite against the
// Ark store.
func TestConformance(t *testing.T) {
	worldtest.Run(t, func(types *cw.Types) cw.Store { return store.NewStore(types) })
}

// The store meets both contracts.
func TestInterfaces(t *testing.T) {
	var s any = store.NewStore(worldtest.NewTypes())
	if _, ok := s.(cw.Store); !ok {
		t.Fatal("*Store is not a world.Store")
	}
	if _, ok := s.(core.CommandTarget); !ok {
		t.Fatal("*Store is not a core.CommandTarget")
	}
}

// game is a test plugin that registers the suite's components and lets a
// test add systems in Build.
type game struct {
	core.BasePlugin
	build func(app *core.App) error
}

func (*game) ID() string                  { return "game" }
func (*game) Requires() []core.Capability { return []core.Capability{cw.Capability} }
func (g *game) Build(app *core.App) error {
	if err := cw.Register(app, worldtest.BodyType(), worldtest.MarkerType()); err != nil {
		return err
	}
	if g.build != nil {
		return g.build(app)
	}
	return nil
}

func startApp(t *testing.T, build func(app *core.App) error) *core.App {
	t.Helper()
	app := core.NewApp(store.NewPlugin(), &game{build: build})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	return app
}

func createWorld(t *testing.T, app *core.App, name string, mode core.WorldMode) (*core.World, cw.Store) {
	t.Helper()
	w, err := app.CreateWorld(core.WorldConfig{Name: name, Mode: mode, Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	s, ok := cw.StoreOf(w)
	if !ok {
		t.Fatal("the world has no store")
	}
	return w, s
}

var agent = core.Author{Kind: core.AuthorAgent, ID: 1}

// frame runs one frame with exactly one tick.
func frame(t *testing.T, app *core.App) {
	t.Helper()
	app.Clock().RequestTicks(1)
	if err := app.Frame(time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

// TestCommandBusThroughStore: the world's command bus writes fields,
// bumps entity revisions in the store's revision column, checks
// preconditions, and rolls back atomically.
func TestCommandBusThroughStore(t *testing.T) {
	app := startApp(t, nil)
	w, s := createWorld(t, app, "edit:room", core.WorldEdit)
	id := worldtest.ID(1)
	e, _ := s.Spawn(id)
	if _, err := s.Add(e, worldtest.BodyComponentID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(e, cw.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	pos := core.Vec3Value([3]float32{1, 2, 3})
	if _, err := w.Commands().Apply(&core.Batch{Author: agent, Commands: []core.Command{
		core.SetField(id, worldtest.BodyComponentID, 1, pos),
		core.SetField(id, worldtest.BodyComponentID, 3, core.UintValue(9)),
	}}); err != nil {
		t.Fatal(err)
	}
	b := s.Get(e, worldtest.BodyComponentID).(*worldtest.Body)
	if b.Position != (mgl32.Vec3{1, 2, 3}) || b.Folder != 9 {
		t.Fatalf("batch not applied: %+v", *b)
	}
	if s.Revision(e) != 1 {
		t.Fatalf("revision %d, want 1", s.Revision(e))
	}
	// A stale precondition is a conflict; a failing write rolls back.
	_, err := w.Commands().Apply(&core.Batch{Author: agent,
		Commands:      []core.Command{core.SetField(id, worldtest.BodyComponentID, 1, core.Vec3Value([3]float32{}))},
		Preconditions: []core.Precondition{{Entity: id, Revision: 0}}})
	if core.CodeOf(err) != core.CodeConflict {
		t.Fatalf("stale precondition: %v", err)
	}
	_, err = w.Commands().Apply(&core.Batch{Author: agent, Commands: []core.Command{
		core.SetField(id, worldtest.BodyComponentID, 1, core.Vec3Value([3]float32{5, 5, 5})),
		core.SetField(worldtest.ID(2), worldtest.BodyComponentID, 1, pos), // no such entity
	}})
	if core.CodeOf(err) != core.CodeNotFound {
		t.Fatalf("missing entity: %v", err)
	}
	if b.Position != (mgl32.Vec3{1, 2, 3}) || s.Revision(e) != 1 {
		t.Fatal("a failed batch was not rolled back")
	}
	// Reparenting through a command is seen by the hierarchy at the next
	// propagation (the edit world propagates in PostUpdate).
	p, _ := s.Spawn(worldtest.ID(3))
	tr, _ := s.Add(p, cw.TransformComponentID)
	tr.(*cw.Transform).Position = mgl32.Vec3{10, 0, 0}
	if _, err := s.Add(e, cw.ParentComponentID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Commands().Apply(&core.Batch{Author: agent, Commands: []core.Command{
		core.SetField(id, cw.ParentComponentID, 1, core.UUIDValue(worldtest.ID(3))),
	}}); err != nil {
		t.Fatal(err)
	}
	frame(t, app)
	if g := s.Get(e, cw.GlobalTransformComponentID).(*cw.GlobalTransform); g.Position != (mgl32.Vec3{10, 0, 0}) {
		t.Fatalf("edit world not propagated after a reparent command: %v", g.Position)
	}
}

// TestSystemsPerWorld: gameplay systems run on play worlds only; derived
// systems also run on edit worlds; FixedUpdate never touches an edit
// world.
func TestSystemsPerWorld(t *testing.T) {
	var gameplay, derived []string
	app := startApp(t, func(app *core.App) error {
		sys := app.MustResource[cw.Systems]()
		if err := sys.AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{Name: "game.move", Writes: core.Types(core.T[worldtest.Body]())},
			Run:  func(_ *core.SystemCtx, w *core.World, _ cw.Store) { gameplay = append(gameplay, w.Name()) },
		}); err != nil {
			return err
		}
		return sys.AddSystem(core.Update, cw.System{
			Decl:    core.System{Name: "game.bounds", Reads: core.Types(core.T[cw.GlobalTransform]())},
			Derived: true,
			Run:     func(_ *core.SystemCtx, w *core.World, _ cw.Store) { derived = append(derived, w.Name()) },
		})
	})
	createWorld(t, app, "edit:a", core.WorldEdit)
	createWorld(t, app, "pie", core.WorldPlay)
	frame(t, app)
	if len(gameplay) != 1 || gameplay[0] != "pie" {
		t.Fatalf("gameplay system ran on %v, want only pie", gameplay)
	}
	if len(derived) != 2 || derived[0] != "edit:a" || derived[1] != "pie" {
		t.Fatalf("derived system ran on %v, want edit:a then pie", derived)
	}
}

// TestComponentAccessChecks: a system that reaches a component through a
// view without declaring it panics with an AccessError; declared access
// passes.
func TestComponentAccessChecks(t *testing.T) {
	var caught any
	app := startApp(t, func(app *core.App) error {
		sys := app.MustResource[cw.Systems]()
		if err := sys.AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{Name: "game.ok", Reads: core.Types(core.T[worldtest.Body]()), Writes: core.Types(core.T[worldtest.Marker]())},
			Run: func(ctx *core.SystemCtx, _ *core.World, s cw.Store) {
				cw.Read[worldtest.Body](ctx, s)
				cw.Write[worldtest.Marker](ctx, s)
			},
		}); err != nil {
			return err
		}
		return sys.AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{Name: "game.sneaky", After: []string{"game.ok"}, Reads: core.Types(core.T[worldtest.Body]())},
			Run: func(ctx *core.SystemCtx, _ *core.World, s cw.Store) {
				defer func() { caught = recover() }()
				cw.Write[worldtest.Body](ctx, s) // declared a read only
			},
		})
	})
	createWorld(t, app, "pie", core.WorldPlay)
	frame(t, app)
	err, ok := caught.(error)
	if !ok || !errors.Is(err, core.ErrUndeclaredAccess) {
		t.Fatalf("undeclared write: recovered %v, want an AccessError", caught)
	}
}

// TestFlushOrdering: a system that queues commands declares the buffer
// write, so it must be ordered against world.flush; unordered, the App
// refuses to start. Ordered, its commands apply in the same tick, with
// derived IDs.
func TestFlushOrdering(t *testing.T) {
	queue := func(after bool) func(app *core.App) error {
		return func(app *core.App) error {
			decl := core.System{Name: "game.spawner", WritesRes: core.Types(core.T[*cw.CommandBuffer]())}
			if after {
				decl.Before = []string{"world.flush"}
			}
			return app.MustResource[cw.Systems]().AddSystem(core.FixedUpdate, cw.System{
				Decl: decl,
				Run: func(ctx *core.SystemCtx, w *core.World, _ cw.Store) {
					b := cw.Commands(ctx, w)
					r := b.Spawn()
					b.Add(r, cw.TransformComponentID)
				},
			})
		}
	}
	bad := core.NewApp(store.NewPlugin(), &game{build: queue(false)})
	if err := bad.Start(); err == nil || !strings.Contains(err.Error(), "world.flush") {
		if err == nil {
			_ = bad.Shutdown()
		}
		t.Fatalf("an unordered command-queueing system did not fail startup over world.flush: %v", err)
	}
	app := startApp(t, queue(true))
	_, s := createWorld(t, app, "pie", core.WorldPlay)
	for range 3 {
		frame(t, app)
	}
	if s.Len() != 3 {
		t.Fatalf("%d entities after 3 ticks, want 3", s.Len())
	}
	for n := range uint64(3) {
		e, ok := s.Lookup(cw.DeriveID(7, n))
		if !ok || !s.Has(e, cw.GlobalTransformComponentID) {
			t.Fatalf("spawn %d missing or without a global transform", n)
		}
	}
}

// TestStateHashSource: the world's state hash covers its entities, in
// stable-ID order: two play worlds filled in different orders hash alike,
// and a runtime write changes the hash.
func TestStateHashSource(t *testing.T) {
	app := startApp(t, nil)
	wa, a := createWorld(t, app, "a", core.WorldPlay)
	wb, b := createWorld(t, app, "b", core.WorldPlay)
	fill := func(s cw.Store, order []int) {
		for _, n := range order {
			e, _ := s.Spawn(worldtest.ID(n))
			p, _ := s.Add(e, worldtest.BodyComponentID)
			p.(*worldtest.Body).Count = int32(n)
		}
	}
	fill(a, []int{0, 1, 2, 3})
	fill(b, []int{3, 1, 0, 2})
	if wa.StateHash() != wb.StateHash() {
		t.Fatal("equal worlds hash differently")
	}
	e, _ := a.Lookup(worldtest.ID(2))
	a.Get(e, worldtest.BodyComponentID).(*worldtest.Body).Count++
	if wa.StateHash() == wb.StateHash() {
		t.Fatal("a runtime change did not change the world's state hash")
	}
}

// TestSaveLoadSaveGate is the M2 exit gate "save -> load -> save is
// byte-identical", through the plugin: a play world is played for a while,
// saved, loaded into a fresh world, and saved again. Both saves are
// equal byte for byte and both worlds hash alike; then both run on and
// stay equal (restore equivalence).
func TestSaveLoadSaveGate(t *testing.T) {
	app := startApp(t, func(app *core.App) error {
		return app.MustResource[cw.Systems]().AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{Name: "game.tick", Writes: core.Types(core.T[worldtest.Body](), core.T[cw.Transform]()),
				WritesRes: core.Types(core.T[*cw.CommandBuffer]()), Before: []string{"world.flush", "world.propagate"}},
			Run: func(ctx *core.SystemCtx, w *core.World, s cw.Store) {
				tick := ctx.Time().Tick
				bodies := cw.Write[worldtest.Body](ctx, s)
				xf := cw.Write[cw.Transform](ctx, s)
				for i := range s.Len() {
					e := s.At(i)
					if b := bodies.Get(e); b != nil {
						b.Count++
						b.Health = float32(int(tick)*7%100) + 0.25
					}
					if x := xf.Get(e); x != nil {
						x.Position[0] = float32(x.Position[0] + 0.1)
					}
				}
				if tick%4 == 0 {
					b := cw.Commands(ctx, w)
					r := b.Spawn()
					b.Add(r, worldtest.BodyComponentID)
					b.Add(r, cw.TransformComponentID)
					b.Add(r, cw.ParentComponentID)
					b.Set(r, cw.ParentComponentID, 1, core.UUIDValue(worldtest.ID(0)))
				}
			},
		})
	})
	w, s := createWorld(t, app, "pie", core.WorldPlay)
	for n := range 5 {
		e, _ := s.Spawn(worldtest.ID(n))
		if _, err := s.Add(e, cw.TransformComponentID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Add(e, worldtest.BodyComponentID); err != nil {
			t.Fatal(err)
		}
	}
	for range 30 {
		frame(t, app)
	}
	save := cw.AppendWorld(nil, s, core.SavePersist)
	w2, s2 := createWorld(t, app, "restored", core.WorldPlay)
	if err := cw.LoadWorld(s2, save, core.SavePersist); err != nil {
		t.Fatal(err)
	}
	again := cw.AppendWorld(nil, s2, core.SavePersist)
	if !bytes.Equal(save, again) {
		t.Fatalf("save -> load -> save differs (%d vs %d bytes)", len(save), len(again))
	}
	if w.StateHash() != w2.StateHash() {
		t.Fatal("the restored world hashes differently")
	}
	for range 30 {
		frame(t, app)
		if w.StateHash() != w2.StateHash() {
			t.Fatalf("tick %d: restored world diverged", app.Clock().Tick())
		}
	}
	if s.Len() <= 5 {
		t.Fatal("the game system spawned nothing")
	}
}

// TestDestroyWorldReleasesStore: destroying a world removes its store and
// stops its systems.
func TestDestroyWorldReleasesStore(t *testing.T) {
	runs := 0
	app := startApp(t, func(app *core.App) error {
		return app.MustResource[cw.Systems]().AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{Name: "game.count"},
			Run:  func(*core.SystemCtx, *core.World, cw.Store) { runs++ },
		})
	})
	w, _ := createWorld(t, app, "pie", core.WorldPlay)
	frame(t, app)
	if err := app.DestroyWorld(w); err != nil {
		t.Fatal(err)
	}
	if _, ok := cw.StoreOf(w); ok {
		t.Fatal("a destroyed world still has a store")
	}
	frame(t, app)
	if runs != 1 {
		t.Fatalf("system ran %d times, want 1", runs)
	}
}

// TestPlayFromEdit is Play-in-Editor in small: the play world is a clone
// of the edit world through the snapshot path; editor data stays behind.
func TestPlayFromEdit(t *testing.T) {
	app := startApp(t, nil)
	_, edit := createWorld(t, app, "edit:room", core.WorldEdit)
	for n := range 3 {
		e, _ := edit.Spawn(worldtest.ID(n))
		if _, err := edit.Add(e, cw.TransformComponentID); err != nil {
			t.Fatal(err)
		}
		info, _ := edit.Add(e, cw.EditorInfoComponentID)
		info.(*cw.EditorInfo).Locked = true
	}
	_, play := createWorld(t, app, "pie", core.WorldPlay)
	if _, err := cw.Clone(play, edit, core.SnapshotPersist, nil); err != nil {
		t.Fatal(err)
	}
	if play.Len() != 3 {
		t.Fatalf("play world has %d entities", play.Len())
	}
	e, _ := play.Lookup(worldtest.ID(1))
	if play.Has(e, cw.EditorInfoComponentID) {
		t.Fatal("editor data reached the play world")
	}
	if !play.Has(e, cw.GlobalTransformComponentID) {
		t.Fatal("derived data was not recreated")
	}
}

// FuzzLoadWorld: no input makes the decoder panic, and whatever it accepts
// reaches a fixed point: encode, load, encode gives the same bytes. (An
// accepted input need not be canonical itself: a varint may be padded, a
// NaN not the canonical one. What the engine writes is canonical.)
func FuzzLoadWorld(f *testing.F) {
	types := worldtest.NewTypes()
	s := store.NewStore(types)
	for n := range 3 {
		e, _ := s.Spawn(worldtest.ID(n))
		_, _ = s.Add(e, worldtest.BodyComponentID)
		_, _ = s.Add(e, cw.TransformComponentID)
	}
	f.Add(cw.AppendWorld(nil, s, core.SavePersist))
	f.Fuzz(func(t *testing.T, data []byte) {
		r := store.NewStore(types)
		if err := cw.LoadWorld(r, data, core.SavePersist); err != nil {
			return
		}
		out := cw.AppendWorld(nil, r, core.SavePersist)
		r2 := store.NewStore(types)
		if err := cw.LoadWorld(r2, out, core.SavePersist); err != nil {
			t.Fatalf("re-encoded data does not load: %v", err)
		}
		if again := cw.AppendWorld(nil, r2, core.SavePersist); !bytes.Equal(out, again) {
			t.Fatalf("encode, load, encode is not stable:\n%x\n%x", out, again)
		}
	})
}

// TestEngineSchemaLock: the engine components the plugin registers match
// the module-root schema.lock, which records their IDs from now on.
func TestEngineSchemaLock(t *testing.T) {
	lf, err := schemalock.Load("../schema.lock")
	if err != nil {
		t.Fatal(err)
	}
	app := startApp(t, nil)
	var engine []core.ComponentSchema
	for _, s := range app.Schemas().Components() {
		if strings.HasPrefix(s.Name, "world.") {
			engine = append(engine, s)
		}
	}
	if len(engine) != 6 {
		t.Fatalf("%d engine components registered, want 6", len(engine))
	}
	if err := lf.Check(engine); err != nil {
		t.Fatal(err)
	}
}

func TestSiblingOrderRollback(t *testing.T) {
	app := startApp(t, nil)
	w, s := createWorld(t, app, "edit:room", core.WorldEdit)
	id := worldtest.ID(1)
	e, err := s.Spawn(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(e, cw.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(e, cw.SiblingOrderComponentID); err != nil {
		t.Fatal(err)
	}
	before := cw.AppendWorld(nil, s, core.ScenePersist)
	sim := cw.AppendWorld(nil, s, core.SnapshotPersist)
	hash := w.StateHash()
	apply := func(key string) error {
		txt, err := core.NewText(key)
		if err != nil {
			t.Fatal(err)
		}
		_, err = w.Commands().Apply(&core.Batch{Author: agent, Commands: []core.Command{
			core.SetField(id, cw.TransformComponentID, 1, core.Vec3Value([3]float32{2, 0, 0})),
			core.SetField(id, cw.SiblingOrderComponentID, 1, core.TextValue(txt)),
		}})
		return err
	}
	if err := apply("80"); core.CodeOf(err) != core.CodeInvalid || s.Revision(e) != 0 || !bytes.Equal(before, cw.AppendWorld(nil, s, core.ScenePersist)) {
		t.Fatalf("bad key failed to roll back: %v", err)
	}
	txt, err := core.NewText("8")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Commands().Apply(&core.Batch{Author: agent, Commands: []core.Command{core.SetField(id, cw.SiblingOrderComponentID, 1, core.TextValue(txt))}}); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before, cw.AppendWorld(nil, s, core.ScenePersist)) || !bytes.Equal(sim, cw.AppendWorld(nil, s, core.SnapshotPersist)) || w.StateHash() != hash {
		t.Fatal("order change should affect only editor data")
	}
	// Even a corrupt binary editor fork must fail before the first spawn.
	bad, err := core.NewText("80")
	if err != nil {
		t.Fatal(err)
	}
	s.Get(e, cw.SiblingOrderComponentID).(*cw.SiblingOrder).Key = bad
	dst := store.NewStore(s.Types())
	if err := cw.LoadWorld(dst, cw.AppendWorld(nil, s, core.ScenePersist), core.ScenePersist); !errors.Is(err, cw.ErrSnapshot) || dst.Len() != 0 {
		t.Fatal("bad key in binary editor scene", err)
	}
}

// TestEditPropagationSettles: the per-frame propagation of an edit world
// stops once a pass finds nothing to change, and resumes at the next
// counted change. A pointer write is seen after Touch.
func TestEditPropagationSettles(t *testing.T) {
	app := startApp(t, nil)
	_, s := createWorld(t, app, "edit:room", core.WorldEdit)
	e, _ := s.Spawn(worldtest.ID(1))
	if _, err := s.Add(e, cw.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	global := func() mgl32.Vec3 { return s.Get(e, cw.GlobalTransformComponentID).(*cw.GlobalTransform).Position }
	tr := s.Get(e, cw.TransformComponentID).(*cw.Transform)
	tr.Position = mgl32.Vec3{1, 0, 0}
	s.Touch()
	frame(t, app)
	frame(t, app)
	if global() != (mgl32.Vec3{1, 0, 0}) {
		t.Fatal("touched write not propagated", global())
	}
	settled := s.Changes()
	frame(t, app)
	if s.Changes() != settled {
		t.Fatal("an unchanged world still propagated")
	}
	// Untouched pointer writes wait for the next counted change.
	tr.Position = mgl32.Vec3{2, 0, 0}
	frame(t, app)
	if global() != (mgl32.Vec3{1, 0, 0}) {
		t.Fatal("settled world propagated without a change")
	}
	s.Touch()
	frame(t, app)
	if global() != (mgl32.Vec3{2, 0, 0}) {
		t.Fatal("Touch did not resume propagation", global())
	}
	// An explicit Propagate still finds an untouched write at once.
	frame(t, app)
	tr.Position = mgl32.Vec3{3, 0, 0}
	s.Propagate()
	if global() != (mgl32.Vec3{3, 0, 0}) {
		t.Fatal("explicit Propagate", global())
	}
}
