package core_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// The test component "test.body" and its fields, one per persistence class.
const (
	bodyID     core.ComponentID = 1
	fPosition  core.FieldID     = 1 // vec3, authored
	fHealth    core.FieldID     = 2 // float32, runtime, [0, 100]
	fLabel     core.FieldID     = 3 // uint, editor
	fWorldX    core.FieldID     = 4 // float32, derived
	fCollision core.FieldID     = 5 // bool, authored
)

func bodySchema() core.ComponentSchema {
	return core.ComponentSchema{
		ID: bodyID, Name: "test.body", Version: 1, Doc: "A test body.",
		Fields: []core.FieldSchema{
			{ID: fPosition, Name: "position", Kind: core.KindVec3, Class: core.Authored, Unit: "m"},
			{ID: fHealth, Name: "health", Kind: core.KindFloat32, Class: core.Runtime, Min: 0, Max: 100, HasMin: true, HasMax: true},
			{ID: fLabel, Name: "label_color", Kind: core.KindUint, Class: core.Editor},
			{ID: fWorldX, Name: "world_x", Kind: core.KindFloat32, Class: core.Derived},
			{ID: fCollision, Name: "collision", Kind: core.KindBool, Class: core.Authored},
		},
	}
}

// store is a CommandTarget over maps: every field of every entity it holds
// exists from the start. Writing an existing map key does not allocate, so
// the steady state of a bus over it allocates nothing.
type store struct {
	fields      map[core.FieldRef]core.Value
	revs        map[uuid.UUID]uint64
	failWrite   map[core.FieldRef]bool // WriteField fails for these
	failRestore bool                   // once a write failed, every later write fails too
	failed      bool
}

func newStore(entities ...uuid.UUID) *store {
	s := &store{fields: map[core.FieldRef]core.Value{}, revs: map[uuid.UUID]uint64{}, failWrite: map[core.FieldRef]bool{}}
	for _, e := range entities {
		s.revs[e] = 0
		s.fields[ref(e, fPosition)] = core.Vec3Value([3]float32{})
		s.fields[ref(e, fHealth)] = core.Float32Value(100)
		s.fields[ref(e, fLabel)] = core.UintValue(0)
		s.fields[ref(e, fWorldX)] = core.Float32Value(0)
		s.fields[ref(e, fCollision)] = core.BoolValue(true)
	}
	return s
}

func ref(e uuid.UUID, f core.FieldID) core.FieldRef {
	return core.FieldRef{Entity: e, Component: bodyID, Field: f}
}

func (s *store) ReadField(r core.FieldRef) (core.Value, error) {
	v, ok := s.fields[r]
	if !ok {
		return core.Value{}, core.Codef(core.CodeNotFound, "no field %s", r)
	}
	return v, nil
}

func (s *store) WriteField(r core.FieldRef, v core.Value) error {
	if s.failWrite[r] || (s.failRestore && s.failed) {
		s.failed = true
		return errors.New("store refuses the write")
	}
	if _, ok := s.fields[r]; !ok {
		return core.Codef(core.CodeNotFound, "no field %s", r)
	}
	s.fields[r] = v
	return nil
}

func (s *store) EntityRevision(e uuid.UUID) (uint64, error) {
	r, ok := s.revs[e]
	if !ok {
		return 0, core.Codef(core.CodeNotFound, "no entity %s", e)
	}
	return r, nil
}

func (s *store) SetEntityRevision(e uuid.UUID, rev uint64) error {
	if _, ok := s.revs[e]; !ok {
		return core.Codef(core.CodeNotFound, "no entity %s", e)
	}
	s.revs[e] = rev
	return nil
}

// snapshot copies the store's state for comparison.
func (s *store) snapshot() (map[core.FieldRef]core.Value, map[uuid.UUID]uint64) {
	f := make(map[core.FieldRef]core.Value, len(s.fields))
	for k, v := range s.fields {
		f[k] = v
	}
	r := make(map[uuid.UUID]uint64, len(s.revs))
	for k, v := range s.revs {
		r[k] = v
	}
	return f, r
}

func (s *store) equal(f map[core.FieldRef]core.Value, r map[uuid.UUID]uint64) bool {
	if len(f) != len(s.fields) || len(r) != len(s.revs) {
		return false
	}
	for k, v := range f {
		if s.fields[k] != v {
			return false
		}
	}
	for k, v := range r {
		if s.revs[k] != v {
			return false
		}
	}
	return true
}

var (
	entA = uuid.MustParse("00000000-0000-7000-8000-00000000000a")
	entB = uuid.MustParse("00000000-0000-7000-8000-00000000000b")
	entX = uuid.MustParse("00000000-0000-7000-8000-0000000000ff") // not in any store
)

var agent = core.Author{Kind: core.AuthorAgent, ID: 7}

// worldApp starts an App whose single plugin registers the test schema
// and a world hook that attaches st as the command target, then creates
// one world of the given mode.
func worldApp(t testing.TB, mode core.WorldMode, st *store, configure ...func(*core.App) error) (*core.App, *core.World) {
	t.Helper()
	p := &fake{id: "world", onBuild: func(app *core.App) error {
		if err := app.Schemas().Register(bodySchema()); err != nil {
			return err
		}
		for _, c := range configure {
			if err := c(app); err != nil {
				return err
			}
		}
		return app.AddWorldHooks(core.WorldHooks{Owner: "world", Create: func(w *core.World) error {
			w.Commands().SetTarget(st)
			return nil
		}})
	}}
	app := core.NewApp(p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	w, err := app.CreateWorld(core.WorldConfig{Name: "w", Mode: mode, Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	return app, w
}

// results collects every BatchResult a bus reports, with copied changes.
type results struct{ list []core.BatchResult }

func (r *results) attach(w *core.World) {
	w.Commands().OnResult(func(br *core.BatchResult) {
		c := *br
		c.Changes = append([]core.FieldChange(nil), br.Changes...)
		r.list = append(r.list, c)
	})
}

// TestBatchRollback is the M0 exit gate "atomic batch rollback": a batch
// whose validation or application fails leaves the world as if it never
// ran. Fields, entity revisions and the world revision are compared with a
// copy taken before, for each way a batch can fail.
func TestBatchRollback(t *testing.T) {
	good := func() core.Command {
		return core.SetField(entA, bodyID, fPosition, core.Vec3Value([3]float32{1, 2, 3}))
	}
	tests := []struct {
		name    string
		mode    core.WorldMode
		batch   core.Batch
		setup   func(*store)
		code    core.ErrorCode
		applied bool // reaches the apply point (validation passed at Submit)
	}{
		{
			name: "third write fails", mode: core.WorldPlay,
			batch: core.Batch{Commands: []core.Command{
				good(),
				core.SetField(entB, bodyID, fHealth, core.Float32Value(50)),
				core.SetField(entB, bodyID, fPosition, core.Vec3Value([3]float32{9, 9, 9})),
			}},
			setup:   func(s *store) { s.failWrite[ref(entB, fPosition)] = true },
			code:    core.CodeInvalid,
			applied: true,
		},
		{
			name: "unknown entity after writes", mode: core.WorldEdit,
			batch: core.Batch{Commands: []core.Command{
				good(),
				core.SetField(entA, bodyID, fLabel, core.UintValue(3)),
				core.SetField(entB, bodyID, fPosition, core.Vec3Value([3]float32{4, 5, 6})),
				core.SetField(entX, bodyID, fPosition, core.Vec3Value([3]float32{1, 1, 1})),
			}},
			code:    core.CodeNotFound,
			applied: true,
		},
		{
			name: "same field written twice, then a failure", mode: core.WorldEdit,
			batch: core.Batch{Commands: []core.Command{
				good(),
				core.SetField(entA, bodyID, fPosition, core.Vec3Value([3]float32{7, 7, 7})),
				core.SetField(entA, bodyID, fCollision, core.BoolValue(false)),
			}},
			setup:   func(s *store) { s.failWrite[ref(entA, fCollision)] = true },
			code:    core.CodeInvalid,
			applied: true,
		},
		{
			name: "stale precondition", mode: core.WorldEdit,
			batch: core.Batch{
				Commands:      []core.Command{good()},
				Preconditions: []core.Precondition{{Entity: entA, Revision: 0}, {Entity: entB, Revision: 99}},
			},
			code:    core.CodeConflict,
			applied: true,
		},
		{
			name: "validation: wrong kind, out of range, NaN, derived", mode: core.WorldPlay,
			batch: core.Batch{Commands: []core.Command{
				good(),
				core.SetField(entA, bodyID, fPosition, core.Float32Value(1)),
				core.SetField(entA, bodyID, fHealth, core.Float32Value(101)),
				core.SetField(entB, bodyID, fPosition, core.Vec3Value([3]float32{float32(nan()), 0, 0})),
				core.SetField(entB, bodyID, fWorldX, core.Float32Value(1)),
				core.SetField(entB, 99, 1, core.Float32Value(1)),
			}},
			code: core.CodeInvalid,
		},
		{
			name: "validation: runtime field in an edit world", mode: core.WorldEdit,
			batch: core.Batch{Commands: []core.Command{good(), core.SetField(entA, bodyID, fHealth, core.Float32Value(1))}},
			code:  core.CodeInvalid,
		},
		{
			name: "validation: editor field in a play world", mode: core.WorldPlay,
			batch: core.Batch{Commands: []core.Command{good(), core.SetField(entA, bodyID, fLabel, core.UintValue(1))}},
			code:  core.CodeInvalid,
		},
		{
			name: "validation: no author", mode: core.WorldPlay,
			batch: core.Batch{Commands: []core.Command{good()}},
			code:  core.CodeInvalid,
		},
	}
	for _, tt := range tests {
		for _, path := range []string{"Apply", "Submit"} {
			t.Run(tt.name+"/"+path, func(t *testing.T) {
				st := newStore(entA, entB)
				if tt.setup != nil {
					tt.setup(st)
				}
				app, w := worldApp(t, tt.mode, st)
				var res results
				res.attach(w)

				// One good batch first, so there is a revision to keep.
				if _, err := w.Commands().Apply(&core.Batch{Author: agent, Commands: []core.Command{
					core.SetField(entB, bodyID, fCollision, core.BoolValue(false)),
				}}); err != nil {
					t.Fatal(err)
				}
				fields, revs := st.snapshot()
				rev := w.Commands().Revision()
				res.list = nil

				b := tt.batch
				if tt.name != "validation: no author" {
					b.Author = agent
				}
				var err error
				if path == "Apply" {
					_, err = w.Commands().Apply(&b)
				} else {
					_, err = w.Commands().Submit(&b)
					if err == nil {
						if ferr := app.Frame(20 * ms); ferr != nil { // one tick, and the safe point
							t.Fatal(ferr)
						}
						if len(res.list) != 1 {
							t.Fatalf("%d results, want 1", len(res.list))
						}
						err = res.list[0].Err
					}
				}
				if err == nil {
					t.Fatal("the batch succeeded")
				}
				if got := core.CodeOf(err); got != tt.code {
					t.Errorf("code %q, want %q (%v)", got, tt.code, err)
				}
				if !st.equal(fields, revs) {
					t.Errorf("the store changed:\n got %v %v\nwant %v %v", st.fields, st.revs, fields, revs)
				}
				if got := w.Commands().Revision(); got != rev {
					t.Errorf("world revision %d, want %d", got, rev)
				}
				if tt.applied {
					if len(res.list) != 1 || res.list[0].Err == nil || res.list[0].Changes != nil || res.list[0].Author != agent {
						t.Errorf("results %+v, want one rejection by %v with no changes", res.list, agent)
					}
				} else if len(res.list) != 0 {
					t.Errorf("a batch refused by validation reached the handlers: %+v", res.list)
				}
				if tt.code == core.CodeInvalid && !tt.applied && strings.Contains(tt.name, "range") {
					// Every problem is reported at once.
					for _, want := range []string{"command 1", "command 2", "command 3", "command 4", "command 5"} {
						if !strings.Contains(err.Error(), want) {
							t.Errorf("error does not mention %s: %v", want, err)
						}
					}
				}
			})
		}
	}
}

func nan() float64 { var z float64; return z / z }

// TestBatchApplies checks a successful batch: the writes, the changes it
// reports with author and label, and the revisions of the entities it
// touched through authored fields only.
func TestBatchApplies(t *testing.T) {
	st := newStore(entA, entB)
	_, w := worldApp(t, core.WorldPlay, st)
	var res results
	res.attach(w)
	id, err := w.Commands().Apply(&core.Batch{Author: agent, Label: "move", Commands: []core.Command{
		core.SetField(entA, bodyID, fPosition, core.Vec3Value([3]float32{1, 2, 3})),
		core.SetField(entB, bodyID, fHealth, core.Float32Value(5)),
	}, Preconditions: []core.Precondition{{Entity: entA}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := st.fields[ref(entA, fPosition)]; got != core.Vec3Value([3]float32{1, 2, 3}) {
		t.Errorf("position %v", got)
	}
	if st.revs[entA] != 1 || st.revs[entB] != 0 {
		t.Errorf("revisions %v: entA (authored write) should be 1, entB (runtime write) 0", st.revs)
	}
	if len(res.list) != 1 {
		t.Fatalf("%d results", len(res.list))
	}
	r := res.list[0]
	if r.ID != id || r.Author != agent || r.Label != "move" || r.Revision != 1 || r.Err != nil || r.Tick != 1 {
		t.Errorf("result %+v", r)
	}
	want := []core.FieldChange{
		{Field: ref(entA, fPosition), Class: core.Authored, Before: core.Vec3Value([3]float32{}), After: core.Vec3Value([3]float32{1, 2, 3})},
		{Field: ref(entB, fHealth), Class: core.Runtime, Before: core.Float32Value(100), After: core.Float32Value(5)},
	}
	if len(r.Changes) != len(want) || r.Changes[0] != want[0] || r.Changes[1] != want[1] {
		t.Errorf("changes %+v, want %+v", r.Changes, want)
	}
	// The precondition now fails: entA is at revision 1.
	_, err = w.Commands().Apply(&core.Batch{Author: agent, Commands: []core.Command{
		core.SetField(entA, bodyID, fCollision, core.BoolValue(false)),
	}, Preconditions: []core.Precondition{{Entity: entA, Revision: 0}}})
	if core.CodeOf(err) != core.CodeConflict {
		t.Errorf("stale precondition: %v", err)
	}
}

// TestBatchAppliesAtTickStart checks the apply point of a play world: a
// batch for tick N is visible to the FixedUpdate systems of tick N and not
// before, however the ticks group into frames.
func TestBatchAppliesAtTickStart(t *testing.T) {
	st := newStore(entA)
	seen := map[uint64]float32{} // tick -> health the system saw
	_, w := worldApp(t, core.WorldPlay, st, func(app *core.App) error {
		return app.AddSystem(core.FixedUpdate, core.System{Name: "probe", Run: func(c *core.SystemCtx) {
			seen[c.Time().Tick] = st.fields[ref(entA, fHealth)].Float32()
		}})
	})
	app := w.App()
	w.Commands().OnResult(func(r *core.BatchResult) {
		if r.Tick != w.Tick() {
			t.Errorf("batch reported tick %d during tick %d", r.Tick, w.Tick())
		}
	})
	for tick, hp := range map[uint64]float32{3: 30, 5: 50, 4: 40} {
		if _, err := w.Commands().Submit(&core.Batch{Author: agent, Tick: tick, Commands: []core.Command{
			core.SetField(entA, bodyID, fHealth, core.Float32Value(hp)),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.Frame(70 * ms); err != nil { // ticks 1 to 4 (the cap)
		t.Fatal(err)
	}
	if err := app.Frame(20 * ms); err != nil { // tick 5
		t.Fatal(err)
	}
	want := map[uint64]float32{1: 100, 2: 100, 3: 30, 4: 40, 5: 50}
	for tick, hp := range want {
		if seen[tick] != hp {
			t.Errorf("tick %d saw health %v, want %v (all: %v)", tick, seen[tick], hp, seen)
		}
	}
	// A tick that has run cannot be targeted.
	_, err := w.Commands().Submit(&core.Batch{Author: agent, Tick: 5, Commands: []core.Command{
		core.SetField(entA, bodyID, fHealth, core.Float32Value(1)),
	}})
	if core.CodeOf(err) != core.CodeInvalid {
		t.Errorf("batch for a past tick: %v", err)
	}
}

// TestEditWorldAppliesAtSafePoint checks that an edit world, which does
// not tick, applies its queued batches at the next safe point.
func TestEditWorldAppliesAtSafePoint(t *testing.T) {
	st := newStore(entA)
	app, w := worldApp(t, core.WorldEdit, st)
	app.Clock().SetPaused(true)
	if _, err := w.Commands().Submit(&core.Batch{Author: core.Author{Kind: core.AuthorEditor}, Commands: []core.Command{
		core.SetField(entA, bodyID, fLabel, core.UintValue(4)),
	}}); err != nil {
		t.Fatal(err)
	}
	if w.Commands().Pending() != 1 || st.fields[ref(entA, fLabel)] != core.UintValue(0) {
		t.Fatal("the batch applied before the safe point")
	}
	if err := app.Frame(20 * ms); err != nil {
		t.Fatal(err)
	}
	if w.Commands().Pending() != 0 || st.fields[ref(entA, fLabel)] != core.UintValue(4) || st.revs[entA] != 1 {
		t.Errorf("after the safe point: pending %d, label %v, revision %d", w.Commands().Pending(), st.fields[ref(entA, fLabel)], st.revs[entA])
	}
	if _, err := w.Commands().Submit(&core.Batch{Author: agent, Tick: 9, Commands: []core.Command{
		core.SetField(entA, bodyID, fLabel, core.UintValue(4)),
	}}); core.CodeOf(err) != core.CodeInvalid {
		t.Errorf("a tick on an edit-world batch: %v", err)
	}
}

func TestReadOnlyWorldDenies(t *testing.T) {
	_, w := worldApp(t, core.WorldEdit, newStore(entA))
	w.SetReadOnly(true)
	_, err := w.Commands().Apply(&core.Batch{Author: agent, Commands: []core.Command{
		core.SetField(entA, bodyID, fLabel, core.UintValue(4)),
	}})
	if core.CodeOf(err) != core.CodeDenied {
		t.Errorf("read-only world: %v", err)
	}
}

func TestApplyFromSystemFails(t *testing.T) {
	st := newStore(entA)
	var w *core.World
	var got error
	app, w := worldApp(t, core.WorldPlay, st, func(app *core.App) error {
		return app.AddSystem(core.FixedUpdate, core.System{Name: "bad", Run: func(*core.SystemCtx) {
			_, got = w.Commands().Apply(&core.Batch{Author: agent, Commands: []core.Command{
				core.SetField(entA, bodyID, fHealth, core.Float32Value(1)),
			}})
		}})
	})
	if err := app.Frame(20 * ms); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(got, core.ErrLifecycle) {
		t.Errorf("Apply from a system: %v", got)
	}
}

// TestTornWorldPanics checks the error policy: a batch whose rollback
// cannot restore the world panics instead of running on with a torn world.
func TestTornWorldPanics(t *testing.T) {
	st := newStore(entA, entB)
	st.failWrite[ref(entB, fPosition)] = true
	st.failRestore = true
	_, w := worldApp(t, core.WorldPlay, st)
	defer func() {
		r := recover()
		if s, _ := r.(string); !strings.Contains(s, "torn") {
			t.Errorf("recovered %v, want a torn-world panic", r)
		}
	}()
	_, _ = w.Commands().Apply(&core.Batch{Author: agent, Commands: []core.Command{
		core.SetField(entA, bodyID, fPosition, core.Vec3Value([3]float32{1, 1, 1})),
		core.SetField(entB, bodyID, fPosition, core.Vec3Value([3]float32{1, 1, 1})),
	}})
	t.Error("no panic")
}

// TestCommandBusZeroAllocs is the allocation gate for command application:
// a warmed-up frame that submits a batch and applies it at the start of its
// tick allocates nothing, and neither does Apply.
func TestCommandBusZeroAllocs(t *testing.T) {
	st := newStore(entA, entB)
	app, w := worldApp(t, core.WorldPlay, st)
	var applied int
	w.Commands().OnResult(func(r *core.BatchResult) {
		if r.Err == nil {
			applied++
		}
	})
	if err := w.AddStateHashSource("store", func(h *core.StateHasher) { h.Value(st.fields[ref(entA, fHealth)]) }); err != nil {
		t.Fatal(err)
	}
	w.SetStateHashInterval(1)
	cmds := []core.Command{
		core.SetField(entA, bodyID, fHealth, core.Float32Value(1)),
		core.SetField(entB, bodyID, fPosition, core.Vec3Value([3]float32{1, 2, 3})),
	}
	pre := []core.Precondition{{Entity: entB}}
	batch := core.Batch{Author: agent, Commands: cmds}
	frame := func() {
		if _, err := w.Commands().Submit(&batch); err != nil {
			panic(err)
		}
		if err := app.Frame(20 * ms); err != nil {
			panic(err)
		}
	}
	if allocs := testing.AllocsPerRun(100, frame); allocs != 0 {
		t.Errorf("submit and frame: %v allocs, want 0", allocs)
	}
	if applied != 101 {
		t.Errorf("%d batches applied, want 101", applied)
	}
	pre[0].Revision = st.revs[entB]
	apply := core.Batch{Author: agent, Commands: cmds[:1], Preconditions: pre}
	if allocs := testing.AllocsPerRun(100, func() {
		if _, err := w.Commands().Apply(&apply); err != nil {
			panic(err)
		}
	}); allocs != 0 {
		t.Errorf("Apply: %v allocs, want 0", allocs)
	}
}

// sink is a CommandTarget that costs next to nothing.
type sink struct{}

func (sink) ReadField(core.FieldRef) (core.Value, error) { return core.Value{}, nil }
func (sink) WriteField(core.FieldRef, core.Value) error  { return nil }
func (sink) EntityRevision(uuid.UUID) (uint64, error)    { return 0, nil }
func (sink) SetEntityRevision(uuid.UUID, uint64) error   { return nil }

// setMany sets one authored field of n entities.
func setMany(n int) []core.Command {
	cmds := make([]core.Command, n)
	for i := range cmds {
		cmds[i] = core.SetField(uuid.UUID{0: 1, 14: byte(i >> 8), 15: byte(i)}, bodyID, fCollision, core.BoolValue(false))
	}
	return cmds
}

// TestBatchOverManyEntities: the time of a batch grows with its entities and
// not with their square.
func TestBatchOverManyEntities(t *testing.T) {
	_, w := worldApp(t, core.WorldEdit, newStore())
	w.Commands().SetTarget(sink{})
	fastest := func(n int) time.Duration {
		batch := core.Batch{Author: agent, Commands: setMany(n)}
		best := time.Hour
		for range 5 {
			start := time.Now()
			if _, err := w.Commands().Apply(&batch); err != nil {
				t.Fatal(err)
			}
			best = min(best, time.Since(start))
		}
		return best
	}
	few, many := fastest(core.MaxBatchCommands/16), fastest(core.MaxBatchCommands)
	if many > 64*few { // 16 times the entities
		t.Errorf("%d entities took %v, %d took %v", core.MaxBatchCommands/16, few, core.MaxBatchCommands, many)
	}
}

// TestWideBatchRevisions: a batch over many entities stamps each of them once,
// puts every revision back when it fails, and allocates nothing once warm.
func TestWideBatchRevisions(t *testing.T) {
	cmds := setMany(100)
	entities := make([]uuid.UUID, len(cmds))
	for i := range cmds {
		entities[i] = cmds[i].Field.Entity
	}
	st := newStore(entities...)
	_, w := worldApp(t, core.WorldEdit, st)
	batch := core.Batch{Author: agent, Commands: append(cmds, cmds...)}
	apply := func() {
		if _, err := w.Commands().Apply(&batch); err != nil {
			panic(err)
		}
	}
	apply()
	fields, revs := st.snapshot()
	last := entities[len(entities)-1]
	bad := core.SetField(last, bodyID, fPosition, core.Vec3Value([3]float32{}))
	st.failWrite[bad.Field] = true
	if _, err := w.Commands().Apply(&core.Batch{Author: agent, Commands: append(batch.Commands, bad)}); err == nil {
		t.Fatal("the batch did not fail")
	}
	if !st.equal(fields, revs) {
		t.Error("a batch that failed left something behind")
	}
	if allocs := testing.AllocsPerRun(20, apply); allocs != 0 {
		t.Errorf("%v allocs, want 0", allocs)
	}
	for _, e := range entities {
		if st.revs[e] != w.Commands().Revision() {
			t.Fatalf("entity %s is at revision %d, want %d", e, st.revs[e], w.Commands().Revision())
		}
	}
}

// TestBatchSubmissionOrder is the regression test for compaction: batches
// for later ticks submitted before earlier ones must keep their own
// commands when the queue is compacted after a drain. Every order of
// three batches is tried, one tick per frame.
func TestBatchSubmissionOrder(t *testing.T) {
	orders := [][]uint64{{3, 4, 5}, {3, 5, 4}, {4, 3, 5}, {4, 5, 3}, {5, 3, 4}, {5, 4, 3}}
	for _, order := range orders {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			st := newStore(entA)
			seen := map[uint64]float32{}
			_, w := worldApp(t, core.WorldPlay, st, func(app *core.App) error {
				return app.AddSystem(core.FixedUpdate, core.System{Name: "probe", Run: func(c *core.SystemCtx) {
					seen[c.Time().Tick] = st.fields[ref(entA, fHealth)].Float32()
				}})
			})
			for _, tick := range order {
				if _, err := w.Commands().Submit(&core.Batch{Author: agent, Tick: tick, Commands: []core.Command{
					core.SetField(entA, bodyID, fHealth, core.Float32Value(float32(10*tick))),
				}}); err != nil {
					t.Fatal(err)
				}
			}
			for range 5 {
				if err := (core.ManualDriver{}).Step(w.App()); err != nil {
					t.Fatal(err)
				}
			}
			for tick, hp := range map[uint64]float32{1: 100, 2: 100, 3: 30, 4: 40, 5: 50} {
				if seen[tick] != hp {
					t.Errorf("tick %d saw health %v, want %v", tick, seen[tick], hp)
				}
			}
		})
	}
}

func TestExternalReplacementGuards(t *testing.T) {
	app, w := worldApp(t, core.WorldEdit, newStore(entA))
	bus := w.Commands()
	forbidden := func(uint64) { t.Fatal("ran an invalid replacement") }
	w.SetReadOnly(true)
	if err := bus.ReplaceDocument(forbidden); core.CodeOf(err) != core.CodeDenied {
		t.Fatal(err)
	}
	w.SetReadOnly(false)
	batch := core.Batch{Author: core.Author{Kind: core.AuthorExternal}, Commands: []core.Command{core.SetField(entA, bodyID, fLabel, core.UintValue(4))}}
	if _, err := bus.Apply(&batch); core.CodeOf(err) != core.CodeDenied {
		t.Fatal("external field write", err)
	}
	batch.Author.Kind = core.AuthorEditor
	if _, err := bus.Submit(&batch); err != nil {
		t.Fatal(err)
	}
	if err := bus.ReplaceDocument(forbidden); core.CodeOf(err) != core.CodeConflict {
		t.Fatal(err)
	}
	if err := app.Frame(20 * ms); err != nil {
		t.Fatal(err)
	}
	if err := bus.ReplaceDocument(func(revision uint64) {
		if revision != 2 || bus.CheckReplacement() == nil {
			t.Fatal("revision or re-entry")
		}
	}); err != nil {
		t.Fatal(err)
	}
	if bus.Applied() != 2 || bus.Revision() != 2 {
		t.Fatal("missing replacement")
	}
}
