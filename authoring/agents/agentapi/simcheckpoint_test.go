//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// TestSimSnapshotRestore: on the stand-in store, a run restored from a
// checkpoint gives the same state hashes as the straight run, through the
// RPC; the restore rewinds the tick, advances the revision, stamps the
// entities (an old precondition gets conflict), and asks a diff from
// before it to resync. sim.reset returns to the state before the first
// tick.
func TestSimSnapshotRestore(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	c := h.session("a", tokenA)
	const w = "ws:cp"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w, Seed: 9}, nil)
	var br agent.BatchResult
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: room()}, &br)
	var start agent.SimResult
	c.ok(agent.MethodSimStateHash, agent.WorldParams{World: w}, &start)

	// Resetting a world that never ran changes nothing.
	var r agent.SimResult
	c.ok(agent.MethodSimReset, agent.ResetParams{World: w}, &r)
	if r.StateHash != start.StateHash || r.Revision != br.Revision {
		t.Fatalf("reset before any tick: %+v, want %+v", r, start)
	}

	c.ok(agent.MethodSimStep, agent.StepParams{World: w, Ticks: 2}, nil)
	var snap agent.SimResult
	c.ok(agent.MethodSimSnapshot, agent.SnapshotParams{World: w}, &snap)
	if snap.Snapshot == "" || snap.Tick != 2 {
		t.Fatalf("snapshot: %+v", snap)
	}
	run := func() []string {
		var out []string
		for i := range 3 {
			c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
				{Op: agent.OpSet, Entity: id(6), Component: "test.transform", Field: "position", Value: raw([3]float32{float32(i), 2, 0})},
				{Op: agent.OpAdd, Entity: id(5), Component: "test.health", Values: map[string]json.RawMessage{"hp": raw(5 + i)}},
			}}, nil)
			var s agent.SimResult
			c.ok(agent.MethodSimStep, agent.StepParams{World: w, Ticks: 3}, &s)
			out = append(out, s.StateHash)
			c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
				{Op: agent.OpRemove, Entity: id(5), Component: "test.health"},
				{Op: agent.OpDespawn, Entity: id(4)},
				{Op: agent.OpSpawn, Entity: id(4), Parent: id(1), Name: "wall east again"},
			}}, nil)
			c.ok(agent.MethodSimStep, agent.StepParams{World: w, Ticks: 1}, &s)
			out = append(out, s.StateHash)
		}
		return out
	}
	straight := run()
	var before agent.WorldResult
	c.ok(agent.MethodWorldRevision, agent.WorldParams{World: w}, &before)

	var back agent.SimResult
	c.ok(agent.MethodSimRestore, agent.RestoreParams{World: w, Snapshot: snap.Snapshot}, &back)
	if back.Tick != snap.Tick || back.StateHash != snap.StateHash {
		t.Fatalf("restored to tick %d hash %s; the checkpoint was tick %d hash %s", back.Tick, back.StateHash, snap.Tick, snap.StateHash)
	}
	if back.Revision != before.World.Revision+1 {
		t.Errorf("revision after restore %d, before %d", back.Revision, before.World.Revision)
	}
	var diff agent.DiffResult
	c.ok(agent.MethodWorldDiff, agent.DiffParams{World: w, Since: before.World.Revision}, &diff)
	if !diff.ResyncRequired {
		t.Errorf("a diff from before the restore: %+v, want resync_required", diff)
	}
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: w, Preconditions: []agent.Precondition{{Entity: id(6), Rev: before.World.Revision}},
		Commands: []agent.BatchCommand{{Op: agent.OpSet, Entity: id(6), Component: "test.transform", Field: "position", Value: raw([3]float32{})}}},
		core.CodeConflict)

	if again := run(); !slices.Equal(again, straight) {
		t.Errorf("restored run hashes %q, straight run %q", again, straight)
	}
	// A checkpoint is kept after a restore.
	c.ok(agent.MethodSimRestore, agent.RestoreParams{World: w, Snapshot: snap.Snapshot}, &back)
	if back.StateHash != snap.StateHash {
		t.Errorf("second restore: hash %s, want %s", back.StateHash, snap.StateHash)
	}

	c.ok(agent.MethodSimReset, agent.ResetParams{World: w}, &r)
	if r.Tick != 0 || r.StateHash != start.StateHash {
		t.Errorf("reset: tick %d hash %s; before the first tick it was %s", r.Tick, r.StateHash, start.StateHash)
	}

	c.fail(agent.MethodSimRestore, agent.RestoreParams{World: w, Snapshot: "snap-99"}, core.CodeNotFound)
	c.fail(agent.MethodSimSnapshot, agent.SnapshotParams{World: "edit:doc"}, core.CodeInvalid)
	reader := h.session("reader", tokenR)
	reader.fail(agent.MethodSimSnapshot, agent.SnapshotParams{World: w}, core.CodeDenied)
	other := h.session("b", tokenB)
	other.fail(agent.MethodSimRestore, agent.RestoreParams{World: w, Snapshot: snap.Snapshot}, core.CodeDenied)
}

// TestSimSnapshotLimit: a world keeps the last MaxSnapshots checkpoints;
// a new one beyond them drops the oldest and says so.
func TestSimSnapshotLimit(t *testing.T) {
	h := newHarness(t, agentapi.Config{Limits: agent.Limits{MaxSnapshots: 2}})
	c := h.session("a", tokenA)
	const w = "ws:lim"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)
	var ids []string
	for i := range 3 {
		var s agent.SimResult
		c.ok(agent.MethodSimSnapshot, agent.SnapshotParams{World: w}, &s)
		ids = append(ids, s.Snapshot)
		if want := ""; i == 2 {
			if s.Dropped != ids[0] {
				t.Errorf("third snapshot dropped %q, want %q", s.Dropped, ids[0])
			}
		} else if s.Dropped != want {
			t.Errorf("snapshot %d dropped %q", i, s.Dropped)
		}
	}
	c.fail(agent.MethodSimRestore, agent.RestoreParams{World: w, Snapshot: ids[0]}, core.CodeNotFound)
	c.ok(agent.MethodSimRestore, agent.RestoreParams{World: w, Snapshot: ids[1]}, nil)
}

// TestSimRunUntilAndQuery: predicates are checked against the schemas
// with every problem reported at once; run_until stops at once when its
// predicate already holds and runs max_ticks when it never does;
// sim.query reads masked fields and tests a predicate at one tick.
func TestSimRunUntilAndQuery(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	c := h.session("a", tokenA)
	const w = "ws:q"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: room()}, nil)

	lampY := func(op string, y float64) agent.Predicate {
		i := 1
		return agent.Predicate{Op: op, Entity: id(6), Component: "test.transform", Field: "position", Index: &i, Value: raw(y)}
	}
	var r agent.SimResult
	c.ok(agent.MethodSimRunUntil, agent.RunUntilParams{World: w, MaxTicks: 50, Until: lampY(agent.PredGt, 2)}, &r)
	if !r.Met || r.Ran != 0 || r.Tick != 0 {
		t.Errorf("a predicate that holds at once: %+v", r)
	}
	r = agent.SimResult{} // met is left out when false
	c.ok(agent.MethodSimRunUntil, agent.RunUntilParams{World: w, MaxTicks: 5, Until: agent.Predicate{Any: []agent.Predicate{
		lampY(agent.PredLt, 0), {Op: agent.PredMissing, Entity: id(1)},
	}}}, &r)
	if r.Met || r.Ran != 5 || r.Tick != 5 {
		t.Errorf("a predicate that never holds: %+v", r)
	}

	e := c.fail(agent.MethodSimRunUntil, agent.RunUntilParams{World: w, MaxTicks: 5, Until: agent.Predicate{All: []agent.Predicate{
		{Op: "between", Entity: id(6)},
		{Op: agent.PredLt, Entity: id(6), Component: "test.transform", Field: "position", Value: raw(1)},
		{Op: agent.PredEq, Entity: id(6), Component: "test.nope", Field: "x", Value: raw(1)},
		{Op: agent.PredExists},
		{Op: agent.PredEq, Entity: id(6), Component: "test.transform", Field: "position", Value: raw("up")},
		{Op: agent.PredExists, Entity: id(6), Not: &agent.Predicate{}},
	}}}, core.CodeInvalid)
	if len(e.Data.Details) != 6 {
		t.Errorf("details: %q", e.Data.Details)
	}
	c.fail(agent.MethodSimRunUntil, agent.RunUntilParams{World: w, MaxTicks: 0, Until: lampY(agent.PredGt, 2)}, core.CodeInvalid)
	c.fail(agent.MethodSimRunUntil, agent.RunUntilParams{World: w, MaxTicks: 1 << 30, Until: lampY(agent.PredGt, 2)}, core.CodeQuota)
	deep := lampY(agent.PredGt, 2)
	for range 20 {
		inner := deep
		deep = agent.Predicate{Not: &inner}
	}
	c.fail(agent.MethodSimRunUntil, agent.RunUntilParams{World: w, MaxTicks: 1, Until: deep}, core.CodeInvalid)
	var wide agent.Predicate
	for range 70 {
		wide.All = append(wide.All, lampY(agent.PredGt, 2))
	}
	e = c.fail(agent.MethodSimRunUntil, agent.RunUntilParams{World: w, MaxTicks: 1, Until: wide}, core.CodeInvalid)
	if !slices.ContainsFunc(e.Data.Details, func(d string) bool { return strings.Contains(d, "more than 64 terms") }) {
		t.Errorf("a predicate of 71 terms: %q", e.Data.Details)
	}

	var q agent.QueryResult
	c.ok(agent.MethodSimQuery, agent.QueryParams{World: w, IDs: []uuid.UUID{id(6), id(2)}, Components: []string{"test.transform"},
		Where: &agent.Predicate{All: []agent.Predicate{
			lampY(agent.PredEq, 2.5),
			{Op: agent.PredEq, Entity: id(2), Component: "test.transform", Field: "scale", Value: raw([3]float32{8, 3, 0.2})},
			{Op: agent.PredMissing, Entity: id(6), Component: "test.health"},
		}}}, &q)
	if q.Holds == nil || !*q.Holds || len(q.Entities) != 2 || q.Entities[0].ID != id(2) || q.Tick != 5 || len(q.StateHash) != 16 {
		t.Errorf("query: %+v", q)
	}
	if pos := string(q.Entities[1].Values["test.transform"]["position"]); pos != "[0,2.5,0]" {
		t.Errorf("lamp position %s", pos)
	}
	c.ok(agent.MethodSimQuery, agent.QueryParams{World: w, Where: &agent.Predicate{Not: ptr(lampY(agent.PredEq, 2.5))}}, &q)
	if q.Holds == nil || *q.Holds {
		t.Errorf("not: %+v", q)
	}
	c.fail(agent.MethodSimQuery, agent.QueryParams{World: w, IDs: []uuid.UUID{id(77)}}, core.CodeNotFound)
}

// A number that the API returned is equal to the field it came from, although
// a float32 holds something next to it.
func TestPredicateRoundsToTheField(t *testing.T) {
	c := newHarness(t, agentapi.Config{}).session("a", tokenA)
	const w = "ws:q"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{box(6, "lamp", [3]float32{0.7, 0.1, 0}, [3]float32{1, 1, 1}, uuid.UUID{})}}, nil)
	for i, x := range []float64{0.7, 0.1} { // float32 rounds one down and the other up
		for op, want := range map[string]bool{agent.PredEq: true, agent.PredNe: false, agent.PredLt: false, agent.PredLe: true, agent.PredGt: false, agent.PredGe: true} {
			var r agent.SimResult
			c.ok(agent.MethodSimRunUntil, agent.RunUntilParams{World: w, MaxTicks: 1, Until: agent.Predicate{Op: op, Entity: id(6), Component: "test.transform", Field: "position", Index: &i, Value: raw(x)}}, &r)
			if r.Met != want {
				t.Errorf("position[%d] %s %g: %v, want %v", i, op, x, r.Met, want)
			}
		}
	}
}

func ptr[T any](v T) *T { return &v }

// TestSimRestoreOwnTick: a workspace is step-only and counts its own
// ticks, so restoring one rewinds only it: another workspace keeps its
// tick and hash, and stepping the first does not move the second.
func TestSimRestoreOwnTick(t *testing.T) {
	h := newHarness(t, agentapi.Config{Limits: agent.Limits{MaxPlayWorlds: 2, MaxWorkspaces: 2}})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:one"}, nil)
	var s, r, two, after agent.SimResult
	c.ok(agent.MethodSimSnapshot, agent.SnapshotParams{World: "ws:one"}, &s)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:two"}, nil)
	c.ok(agent.MethodSimStep, agent.StepParams{World: "ws:two", Ticks: 4}, &two)
	c.ok(agent.MethodSimStep, agent.StepParams{World: "ws:one", Ticks: 3}, nil)
	c.ok(agent.MethodSimRestore, agent.RestoreParams{World: "ws:one", Snapshot: s.Snapshot}, &r)
	if r.Tick != s.Tick || r.StateHash != s.StateHash {
		t.Errorf("restore: tick %d hash %s, want the snapshot's %d %s", r.Tick, r.StateHash, s.Tick, s.StateHash)
	}
	c.ok(agent.MethodSimStateHash, agent.WorldParams{World: "ws:two"}, &after)
	if two.Tick != 4 || after.Tick != 4 || after.StateHash != two.StateHash {
		t.Errorf("ws:two moved: stepped to %d (%s), now %d (%s)", two.Tick, two.StateHash, after.Tick, after.StateHash)
	}
}

// bell rings in tick 2 of a play world, which counts what it hears.
type bell struct{ core.BasePlugin }

type (
	ring  struct{}
	rings struct{ n int }
)

func (bell) ID() string { return "test.bell" }

func (bell) Build(app *core.App) error {
	if err := app.AddWorldHooks(core.WorldHooks{Owner: "test.bell", Create: func(w *core.World) error {
		heard := &rings{}
		w.SetCheckpointResource[*rings](heard, func() (func() error, error) {
			saved := *heard
			return func() error { *heard = saved; return nil }, nil
		})
		return w.AddStateHashSource("test.bell", func(h *core.StateHasher) { h.Int64(int64(heard.n)) })
	}}); err != nil {
		return err
	}
	events := core.Types(core.T[ring]())
	return app.AddSystem(core.FixedUpdate, core.System{Name: "test.bell", Alone: true, Emits: events, Consumes: events, Run: func(ctx *core.SystemCtx) {
		for _, w := range app.Worlds() {
			if !w.Ticking() {
				continue
			}
			ctx.SetWorld(w)
			w.MustResource[*rings]().n += len(ctx.Events[ring]())
			if w.Tick() == 2 {
				ctx.Emit(ring{})
			}
		}
		ctx.SetWorld(nil)
	}})
}

// TestSimRestoreEvents: an event on its way to the next tick is part of a
// checkpoint, and one from after the checkpoint does not reach the past.
func TestSimRestoreEvents(t *testing.T) {
	for _, w := range []string{"pie", "ws:bell"} {
		t.Run(w, func(t *testing.T) { restoreEvents(t, w) })
	}
}

func restoreEvents(t *testing.T, w string) {
	c := newHarness(t, agentapi.Config{}, bell{}).session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)
	stepTo := func() string {
		t.Helper()
		var r agent.SimResult
		c.ok(agent.MethodSimStep, agent.StepParams{World: w, Ticks: 1}, &r)
		return r.StateHash
	}
	snapshot := func() string {
		t.Helper()
		var r agent.SimResult
		c.ok(agent.MethodSimSnapshot, agent.SnapshotParams{World: w}, &r)
		return r.Snapshot
	}
	hashes := []string{stepTo()}
	one := snapshot()
	hashes = append(hashes, stepTo())
	two := snapshot()
	hashes = append(hashes, stepTo(), stepTo())
	check := func(what string, from, to int) {
		t.Helper()
		for i := from; i < to; i++ {
			if got := stepTo(); got != hashes[i] {
				t.Errorf("%s: tick %d has hash %s, want %s", what, i+1, got, hashes[i])
			}
		}
	}
	for range 2 {
		c.ok(agent.MethodSimRestore, agent.RestoreParams{World: w, Snapshot: two}, nil)
		check("restored to tick 2", 2, 4)
	}
	for range 2 { // the second time with the ring of tick 2 under way
		c.ok(agent.MethodSimRestore, agent.RestoreParams{World: w, Snapshot: one}, nil)
		check("restored to tick 1", 1, 2)
	}
	c.ok(agent.MethodSimReset, agent.ResetParams{World: w}, nil)
	check("reset", 0, 4)
}
