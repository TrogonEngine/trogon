package layout_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/layout"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// open returns an empty scene in a new project.
func open(t *testing.T) *project.Scene {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), map2d.Plugin{})
	must(t, a.Start())
	t.Cleanup(func() { _ = a.Shutdown() })
	root := t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "level.scene"), []byte(`{"schema_version": 1, "entities": []}`+"\n"), 0600))
	must(t, os.WriteFile(filepath.Join(root, "level.scene.meta"), []byte(`{"schema_version": 1, "guid": "5d6e2f40-6a0b-4c1e-9f3a-2b7c8d9e0f12", "importer": "world.scene"}`+"\n"), 0600))
	s, err := project.Open(a, root, "level.scene", document.Recovery{})
	must(t, err)
	return s
}

// walk plays the layout's route through projection p on a copy of the
// scene and returns the result. The authored scene must not change.
func walk(t *testing.T, s *project.Scene, p layout.Projection, edit func(world.Store)) layout.Result {
	t.Helper()
	before, err := s.Document.Snapshot()
	must(t, err)
	host, l, err := layout.Find(s.Document)
	must(t, err)
	run, err := layout.NewRun(l, host, p)
	must(t, err)
	pv, err := s.StartPreview(run.Step)
	must(t, err)
	if edit != nil {
		edit(pv.Store())
	}
	route, _ := l.Route()
	for range layout.ScriptFor(route, l.Config.RoomSize).Len() + 1 {
		if run.Done() {
			break
		}
		must(t, pv.Step())
	}
	must(t, pv.Stop())
	if after, err := s.Document.Snapshot(); err != nil || !bytes.Equal(before, after) {
		t.Fatal("the run changed the authored scene", err)
	}
	return run.Result()
}

// checkWalks proves that both projections visit the layout's logical
// checkpoints in the solver's order and reach the objective.
func checkWalks(t *testing.T, s *project.Scene) []string {
	t.Helper()
	host, l, err := layout.Find(s.Document)
	must(t, err)
	route, err := l.Route()
	must(t, err)
	want := l.Checkpoints(route)
	if want[len(want)-1] != "objective" || len(want) < 3 {
		t.Fatal("checkpoints", want)
	}
	flat, space := walk(t, s, layout.Flat, nil), walk(t, s, layout.Space, nil)
	for _, r := range []layout.Result{flat, space} {
		if !r.Reached || !slices.Equal(r.Checkpoints, want) {
			t.Fatalf("seed %d %s: %v\n want %v", l.Seed, r, r.Checkpoints, want)
		}
		checkIsolated(t, s, l.Pieces(host), r)
	}
	if same, diff := layout.Same(flat, space); !same {
		t.Fatal(diff)
	}
	// Converting between XY and XZ can round the last few bits. Allow one millimetre.
	if !flat.Done || !space.Done || flat.Ticks != space.Ticks || math.Abs(float64(flat.X-space.X)) > .001 || math.Abs(float64(flat.Z-space.Z)) > .001 {
		t.Fatalf("different final states: %#v and %#v", flat, space)
	}
	return want
}

// Compare the mixed scene to a copy with the opposite projection removed
// by piece ID, independently of the component used by the reader.
func checkIsolated(t *testing.T, s *project.Scene, pieces []layout.Piece, mixed layout.Result) {
	t.Helper()
	p := mixed.Projection
	isolated := walk(t, s, p, func(st world.Store) {
		obstacles := func() []uuid.UUID {
			var ids []uuid.UUID
			for i := range st.Len() {
				e := st.At(i)
				if c, ok := st.Get(e, physics.ColliderComponentID).(*physics.Collider); ok && !c.Trigger && p.View().Includes(st, e) {
					ids = append(ids, st.ID(e))
				}
			}
			return ids
		}
		before := obstacles()
		xy, err := map2d.Read(st)
		must(t, err)
		if err := map2d.NewRun(map2d.DefaultRoute).Step(st, 1); !errors.Is(err, map2d.ErrNoPlayer) {
			t.Fatalf("gravity route selected a layout player: %v", err)
		}
		want := 0
		for _, pc := range pieces {
			if pc.Projection != p {
				e, _ := st.Lookup(pc.ID)
				must(t, st.Destroy(e))
			} else if pc.Role == layout.Wall || pc.Role == layout.Gate || pc.Role == layout.Floor {
				want++
			}
		}
		if len(before) != want || !slices.Equal(before, obstacles()) {
			t.Fatalf("%s: %d obstacles, want %d in both scenes", p, len(before), want)
		}
		if p == layout.Flat {
			onlyXY, err := map2d.Read(st)
			must(t, err)
			if !reflect.DeepEqual(xy, onlyXY) || len(xy.Solids) != want {
				t.Fatal("3D projection changed the XY map")
			}
		} else if _, err := map2d.Read(st); !errors.Is(err, map2d.ErrNoPlayer) {
			t.Fatalf("3D player selected by XY reader: %v", err)
		}
	})
	if !reflect.DeepEqual(mixed, isolated) {
		t.Fatalf("%s mixed %+v, isolated %+v", p, mixed, isolated)
	}
}

// entities returns each entity of a snapshot as saved, by ID.
func entities(t *testing.T, s *project.Scene) map[uuid.UUID]string {
	t.Helper()
	data, err := s.Document.Snapshot()
	must(t, err)
	var sc struct {
		Entities []struct {
			ID         uuid.UUID
			Components json.RawMessage
		}
	}
	must(t, json.Unmarshal(data, &sc))
	out := map[uuid.UUID]string{}
	for _, e := range sc.Entities {
		out[e.ID] = string(e.Components)
	}
	return out
}

// TestProjectionsVisitSameCheckpoints generates layouts for several fixed
// seeds and sizes. The scripted route walks each projection's colliders
// on a Play copy; both record the solver's rooms, keys and objective in
// the same order. Taking a key away in the copy stops both at its gate.
func TestProjectionsVisitSameCheckpoints(t *testing.T) {
	s := open(t)
	configs := []layout.Config{layout.DefaultConfig(), {Width: 4, Depth: 6, RoomSize: 4, Locks: 3, Loops: 0}, {Width: 7, Depth: 3, RoomSize: 8, Locks: 1, Loops: 6}}
	for _, cfg := range configs {
		for seed := range uint64(5) {
			_, err := layout.Regenerate(context.Background(), s.Document, seed+1, cfg)
			must(t, err)
			checkWalks(t, s)
		}
	}

	// The 2D projection is a map2d map: tiles, goals and one player.
	host, l, err := layout.Find(s.Document)
	must(t, err)
	st, _ := world.StoreOf(s.Document.World())
	st.Propagate()
	for _, p := range l.Pieces(host) {
		e, ok := st.Lookup(p.ID)
		if !ok {
			t.Fatal("missing piece", p.Name)
		}
		if p.Projection != layout.Flat {
			continue
		}
		b, role := map2d.Bounds(st, e)
		want := map[layout.Role]map2d.Role{layout.Wall: map2d.Solid, layout.Gate: map2d.Solid, layout.Room: map2d.Goal,
			layout.Key: map2d.Goal, layout.Objective: map2d.Goal, layout.Player: map2d.Player}[p.Role]
		near := func(a, b float32) bool { return a-b < 1e-4 && b-a < 1e-4 }
		if role != want || !near(b.MinX, p.Min[0]) || !near(b.MinY, p.Min[1]) || !near(b.MaxX, p.Max[0]) || !near(b.MaxY, p.Max[1]) {
			t.Fatal(p.Name, role, b, p.Min, p.Max)
		}
	}

	// Without key 0 the route stops at gate 0 in both projections.
	if l.Config.Locks == 0 {
		t.Fatal("expected a lock")
	}
	hide := func(p layout.Projection) func(world.Store) {
		return func(st world.Store) {
			for _, pc := range l.Pieces(host) {
				if pc.Projection == p && pc.Role == layout.Key && pc.N == 0 {
					e, _ := st.Lookup(pc.ID)
					st.Get(e, world.TransformComponentID).(*world.Transform).Position[0] += 1000
					st.Touch()
				}
			}
		}
	}
	flat, space := walk(t, s, layout.Flat, hide(layout.Flat)), walk(t, s, layout.Space, hide(layout.Space))
	if flat.Reached || space.Reached || slices.Contains(flat.Checkpoints, "key 0") {
		t.Fatal("a gate let the route through", flat, space)
	}
	if same, diff := layout.Same(flat, space); !same {
		t.Fatal(diff)
	}
}

// TestLockedRoomSurvivesRegeneration edits a room by hand in both
// projections and locks it. Regeneration with new seeds and parameters
// leaves its entities byte-identical, replaces the others, and keeps the
// objective solvable in both projections; each regeneration is one undo
// step. When the solver finds no way, Regenerate returns its diagnostic
// and the scene does not change.
func TestLockedRoomSurvivesRegeneration(t *testing.T) {
	s := open(t)
	doc := s.Document
	cfg := layout.DefaultConfig()
	l, err := layout.Regenerate(context.Background(), doc, 1, cfg)
	must(t, err)
	host, _, err := layout.Find(doc)
	must(t, err)

	// Lock the room of key 0, after moving its key and widening a wall.
	room := l.Keys[0]
	exits := func(plan *layout.Layout) []layout.Door {
		var out []layout.Door
		for _, door := range plan.Doors {
			if door.A == room || door.B == room {
				out = append(out, door)
			}
		}
		return out
	}
	original := exits(l)
	if len(original) == 0 {
		t.Fatal("locked room has no exits")
	}
	var mine []uuid.UUID
	for _, p := range l.Pieces(host) {
		if p.Room != room {
			continue
		}
		mine = append(mine, p.ID)
		switch p.Role {
		case layout.Key:
			at := [3]float32{(p.Min[0] + p.Max[0]) / 2, (p.Min[1] + p.Max[1]) / 2, (p.Min[2] + p.Max[2]) / 2}
			at[0] += .25
			must(t, doc.Edit("Move key", core.SetField(p.ID, world.TransformComponentID, 1, core.Vec3Value(at))))
		case layout.Wall:
			must(t, doc.Edit("Thicken wall", core.SetField(p.ID, world.TransformComponentID, 3,
				core.Vec3Value([3]float32{max(p.Max[0]-p.Min[0], .25), max(p.Max[1]-p.Min[1], 1), max(p.Max[2]-p.Min[2], .25)}))))
		}
	}
	must(t, layout.SetLocked(doc, room, true))
	checkWalks(t, s)
	locked := entities(t, s)

	regenerated, diagnosed := 0, 0
	changedParams := false
	variants := []layout.Config{cfg, {Width: 5, Depth: 5, RoomSize: 6, Locks: 2, Loops: 0}, {Width: 6, Depth: 7, RoomSize: 6, Locks: 1, Loops: 5}}
	for seed := uint64(2); seed < 40 && (regenerated < 6 || !changedParams); seed++ {
		c := variants[seed%uint64(len(variants))]
		before := entities(t, s)
		snap, err := doc.Snapshot()
		must(t, err)
		rev := doc.Revision()
		next, err := layout.Regenerate(context.Background(), doc, seed, c)
		if d, ok := errors.AsType[*worlds.Diagnostic](err); ok {
			diagnosed++
			if d.Seed != seed {
				t.Fatal("diagnostic seed", d)
			}
			if now, _ := doc.Snapshot(); !bytes.Equal(now, snap) || doc.Revision() != rev {
				t.Fatal("a failed regeneration changed the scene")
			}
			continue
		}
		must(t, err)
		regenerated++
		changedParams = changedParams || c != cfg
		after := entities(t, s)
		for _, id := range mine {
			if after[id] != locked[id] {
				t.Fatalf("seed %d changed locked entity %s:\n%s\n%s", seed, id, locked[id], after[id])
			}
		}
		if got := exits(next); !slices.Equal(got, original) {
			t.Fatalf("seed %d changed the locked room exits %v to %v", seed, original, got)
		}
		changed := 0
		for id, v := range after {
			if before[id] != v {
				changed++
			}
		}
		if changed == 0 || !next.IsLocked(room) {
			t.Fatal("seed", seed, "regenerated nothing")
		}
		walks := checkWalks(t, s)
		if !slices.Contains(walks, "key 0") {
			t.Fatal("key 0 not picked up", walks)
		}
		// One undo step: undo restores the scene before, redo after.
		after2, _ := doc.Snapshot()
		must(t, doc.Undo())
		if now, _ := doc.Snapshot(); !bytes.Equal(now, snap) {
			t.Fatal("one undo must restore the layout before seed", seed)
		}
		must(t, doc.Redo())
		if now, _ := doc.Snapshot(); !bytes.Equal(now, after2) {
			t.Fatal("redo")
		}
	}
	t.Logf("%d regenerated, %d diagnosed", regenerated, diagnosed)
	if regenerated < 6 || !changedParams {
		t.Fatal("too few regenerations", regenerated, changedParams)
	}

	if diagnosed == 0 {
		t.Fatal("expected a seed without a solution around the locked room")
	}

	// A grid without the locked room is refused.
	snap, err := doc.Snapshot()
	must(t, err)
	small := layout.Config{Width: 5, Depth: 5, RoomSize: 6, Locks: 1}
	if room.X > 0 {
		small.Width = room.X
	} else {
		small.Depth = max(room.Z, 1)
	}
	if room.X == 0 && room.Z == 0 {
		t.Fatal("pick another room") // the seed is fixed: never happens
	}
	if _, err = layout.Regenerate(context.Background(), doc, 3, small); err == nil {
		t.Fatal("dropped a locked room")
	}
	if now, _ := doc.Snapshot(); !bytes.Equal(now, snap) {
		t.Fatal("a refused regeneration changed the scene")
	}
}

// TestDiagnosticPublishesNothing asks for more locks than the way to the
// objective has doors: Regenerate returns worlds' diagnostic and the
// scene, its layout included, stays as it was.
func TestDiagnosticPublishesNothing(t *testing.T) {
	s := open(t)
	_, err := layout.Regenerate(context.Background(), s.Document, 1, layout.DefaultConfig())
	must(t, err)
	snap, err := s.Document.Snapshot()
	must(t, err)
	_, err = layout.Regenerate(context.Background(), s.Document, 3, layout.Config{Width: 7, Depth: 1, RoomSize: 6, Locks: 7})
	if d, ok := errors.AsType[*worlds.Diagnostic](err); !ok || d.Rule != worlds.RuleLockCount || d.Seed != 3 {
		t.Fatal("expected a lock-count diagnostic", err)
	}
	if now, _ := s.Document.Snapshot(); !bytes.Equal(now, snap) {
		t.Fatal("a diagnostic changed the scene")
	}
	checkWalks(t, s)
}

// TestLockedSpawnAndObjective locks the spawn and objective rooms: new
// seeds keep both there, and items the generator puts in a locked room
// move out of it.
func TestLockedSpawnAndObjective(t *testing.T) {
	s := open(t)
	l, err := layout.Regenerate(context.Background(), s.Document, 7, layout.DefaultConfig())
	must(t, err)
	must(t, layout.SetLocked(s.Document, l.Spawn, true))
	must(t, layout.SetLocked(s.Document, l.Objective, true))
	ok := 0
	for seed := uint64(8); seed < 40 && ok < 3; seed++ {
		next, err := layout.Regenerate(context.Background(), s.Document, seed, layout.DefaultConfig())
		if _, diag := errors.AsType[*worlds.Diagnostic](err); diag {
			continue
		}
		must(t, err)
		ok++
		if next.Spawn != l.Spawn || next.Objective != l.Objective {
			t.Fatal("moved a locked spawn or objective")
		}
		for k, at := range next.Keys {
			if next.IsLocked(at) && !slices.Contains(l.Keys, at) {
				t.Fatal("key", k, "generated into a locked room")
			}
		}
		checkWalks(t, s)
	}
	if ok < 3 {
		t.Fatal("too few regenerations", ok)
	}
}

// Seed 3 puts the room saved from seed 1 behind its own lock.
// Rejection must leave both projections of the last good scene playable.
func TestLockedKeyPublication(t *testing.T) {
	s := open(t)
	doc := s.Document
	cfg := layout.DefaultConfig()
	l, err := layout.Regenerate(t.Context(), doc, 1, cfg)
	must(t, err)
	must(t, layout.SetLocked(doc, l.Keys[0], true))
	want := checkWalks(t, s)
	before, err := doc.Snapshot()
	must(t, err)
	rev := doc.Revision()
	next, err := layout.Regenerate(t.Context(), doc, 3, cfg)
	d, ok := errors.AsType[*worlds.Diagnostic](err)
	if next != nil || !ok || d.Seed != 3 || d.Target != "key 0" || d.At != l.Keys[0] || d.Lock != 0 || d.Rule != worlds.RuleKeyOrder || d.Blocked != (layout.Cell{X: 3, Z: 4}) {
		t.Fatalf("unexpected generation result %v, %v", next, err)
	}
	t.Log(d)
	after, err := doc.Snapshot()
	must(t, err)
	if !bytes.Equal(before, after) || doc.Revision() != rev {
		t.Fatal("rejected key placement changed the document")
	}
	if got := checkWalks(t, s); !slices.Equal(got, want) {
		t.Fatal("last good route changed", got, want)
	}
}

// TestLockedRoomsCutNothingOff lays out random levels around rooms locked by
// hand. The player reaches every room and key, and the level does not end
// where it starts.
func TestLockedRoomsCutNothingOff(t *testing.T) {
	check := func(l *layout.Layout) {
		t.Helper()
		seen, held := map[layout.Cell]bool{l.Spawn: true}, map[int]bool{-1: true}
		for range len(l.Doors) + len(l.Keys) + 1 {
			for k, c := range l.Keys {
				held[k] = held[k] || seen[c]
			}
			for _, d := range l.Doors {
				if held[d.Lock] && (seen[d.A] || seen[d.B]) {
					seen[d.A], seen[d.B] = true, true
				}
			}
		}
		for k, c := range l.Keys {
			if !seen[c] {
				t.Errorf("seed %d, locked %v: nobody can reach key %d", l.Seed, l.Locked, k)
			}
		}
		if rooms := int(l.Config.Width * l.Config.Depth); len(seen) != rooms || l.Spawn == l.Objective {
			t.Errorf("seed %d, locked %v: %d of %d rooms can be reached, spawn %v, objective %v", l.Seed, l.Locked, len(seen), rooms, l.Spawn, l.Objective)
		}
	}
	first, err := layout.Generate(t.Context(), nil, 1, layout.DefaultConfig())
	must(t, err)
	must(t, first.SetLocked(layout.Cell{}, true))
	for seed := range uint64(40) {
		if l, err := layout.Generate(t.Context(), first, 2+seed, first.Config); err == nil {
			check(l)
		} else if _, ok := errors.AsType[*worlds.Diagnostic](err); !ok {
			t.Fatal(err)
		}
	}
	r, made := rand.New(rand.NewPCG(1, 2)), 0
	for range 400 {
		cfg := layout.Config{Width: 2 + r.Int32N(5), Depth: 2 + r.Int32N(5), RoomSize: 6, Locks: r.IntN(4), Loops: r.IntN(6)}
		l, err := layout.Generate(t.Context(), nil, r.Uint64(), cfg)
		if err != nil {
			continue
		}
		for range r.IntN(5) {
			must(t, l.SetLocked(layout.Cell{X: r.Int32N(cfg.Width), Z: r.Int32N(cfg.Depth)}, true))
		}
		if l, err = layout.Generate(t.Context(), l, r.Uint64(), cfg); err == nil {
			made++
			check(l)
		}
	}
	if made < 200 {
		t.Error("only", made, "levels")
	}
}
