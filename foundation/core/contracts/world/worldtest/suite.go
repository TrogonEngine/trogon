// Package worldtest is the conformance suite of contracts/world: behaviour
// tests written against the world.Store contract only (blueprint §7).
// Every storage backend runs it from its own tests:
//
//	func TestConformance(t *testing.T) {
//	    worldtest.Run(t, func(types *world.Types) world.Store { return NewStore(types) })
//	}
//
// The Ark store of plugins/world passes it in Stage A. A replacement
// (decision 0016) must pass it, and the restore-equivalence gate, before
// it is swapped in. The suite covers the behaviours the Ark review
// (docs/reviews/2026-12-08-ark-benchmark.md) found the engine relies on:
// storage-order iteration with swap-remove, last-removed-first slot reuse
// with a generation bump, a panic on structural change during iteration,
// and stale handles reading as dead; plus the engine's own: stable IDs,
// revisions, the hierarchy, keep-world reparenting, deletes through the
// reference index with each on_refs policy, the one serializer and its
// byte identity,
// canonical JSON, the deferred command buffer's merge rules, the state
// hash, and zero allocations on the per-tick paths.
package worldtest

import (
	"bytes"
	"errors"
	"maps"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Factory returns a new, empty store for the given component types.
type Factory func(types *world.Types) world.Store

// NewTypes returns the component types the suite uses: the engine's and
// the suite's own (worldtest.body, worldtest.marker).
func NewTypes() *world.Types {
	t := world.NewTypes()
	for _, ct := range append(world.EngineTypes(), BodyType(), MarkerType()) {
		if err := t.Add(ct); err != nil {
			panic(err)
		}
	}
	return t
}

// BodyType is the ComponentType of Body. A new Body has mass 1 and full
// health.
func BodyType() world.ComponentType { return world.Define[Body](Body{Health: 100, Mass: 1}) }

// MarkerType is the ComponentType of Marker.
func MarkerType() world.ComponentType { return world.Define[Marker](Marker{}) }

// ID returns a fixed stable ID for test entity n. IDs are spread so that
// stable-ID order differs from n order.
func ID(n int) uuid.UUID {
	return world.DeriveID(0x5EED, uint64(n))
}

// Run runs the whole suite against stores made by newStore.
func Run(t *testing.T, newStore Factory) {
	h := &harness{newStore: newStore}
	tests := []struct {
		name string
		fn   func(*testing.T, *harness)
	}{
		{"StableIDs", testStableIDs},
		{"StaleHandles", testStaleHandles},
		{"SlotReuse", testSlotReuse},
		{"StorageOrder", testStorageOrder},
		{"StructuralChangeDuringEachPanics", testStructuralPanics},
		{"Components", testComponents},
		{"Each", testEach},
		{"Revisions", testRevisions},
		{"Changes", testChanges},
		{"Hierarchy", testHierarchy},
		{"HierarchyCycles", testHierarchyCycles},
		{"KeepWorldReparent", testKeepWorldReparent},
		{"DeleteWithRefs", testDeleteWithRefs},
		{"Interpolation", testInterpolation},
		{"SaveLoadSaveByteIdentical", testSaveLoadSave},
		{"PersistenceClasses", testPersistenceClasses},
		{"CorruptData", testCorruptData},
		{"CanonicalJSON", testCanonicalJSON},
		{"CommandBufferMerge", testCommandBufferMerge},
		{"CommandBufferAddAgain", testCommandBufferAddAgain},
		{"DerivedIDs", testDerivedIDs},
		{"StateHash", testStateHash},
		{"RestoreEquivalence", testRestoreEquivalence},
		{"ZeroAllocs", testZeroAllocs},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) { tc.fn(t, h) })
	}
}

type harness struct{ newStore Factory }

func (h *harness) store(t *testing.T) world.Store {
	t.Helper()
	s := h.newStore(NewTypes())
	if s.Len() != 0 {
		t.Fatalf("a new store holds %d entities", s.Len())
	}
	return s
}

func spawn(t *testing.T, s world.Store, id uuid.UUID) world.Entity {
	t.Helper()
	e, err := s.Spawn(id)
	if err != nil {
		t.Fatalf("Spawn(%s): %v", id, err)
	}
	return e
}

func add(t *testing.T, s world.Store, e world.Entity, c core.ComponentID) any {
	t.Helper()
	p, err := s.Add(e, c)
	if err != nil {
		t.Fatalf("Add(%d): %v", c, err)
	}
	return p
}

func body(s world.Store, e world.Entity) *Body {
	p := s.Get(e, BodyComponentID)
	if p == nil {
		return nil
	}
	return p.(*Body)
}

func code(t *testing.T, err error, want core.ErrorCode) {
	t.Helper()
	if err == nil {
		t.Fatalf("got no error, want %s", want)
	}
	if got := core.CodeOf(err); got != want {
		t.Fatalf("error %v has code %s, want %s", err, got, want)
	}
}

// populate builds a small world with every kind of data: a hierarchy,
// bodies with every class set, markers, editor info.
func populate(t *testing.T, s world.Store) {
	t.Helper()
	for n := range 8 {
		e := spawn(t, s, ID(n))
		tr := add(t, s, e, world.TransformComponentID).(*world.Transform)
		tr.Position = mgl32.Vec3{float32(n), 0.1 * float32(n), -1.5}
		tr.Rotation = mgl32.QuatRotate(0.25*float32(n), mgl32.Vec3{0, 1, 0})
		tr.Scale = mgl32.Vec3{1, 2, 1}
		if n > 0 {
			add(t, s, e, world.ParentComponentID).(*world.Parent).Entity = ID((n - 1) / 2)
		}
		b := add(t, s, e, BodyComponentID).(*Body)
		b.Position = mgl32.Vec3{1.0 / 3, -0.0, 1e-7 * float32(n)}
		b.Health = float32(10 * n)
		b.Folder = uint32(n)
		b.Speed = 99
		b.Target = ID(n + 1)
		b.Count = int32(-n)
		b.Mass = 0.1 * float64(n)
		b.Awake = n%2 == 0
		if n%3 == 0 {
			add(t, s, e, MarkerComponentID)
			add(t, s, e, world.EditorInfoComponentID).(*world.EditorInfo).Locked = true
		}
	}
	s.HierarchyChanged()
	s.Propagate()
}

func testStableIDs(t *testing.T, h *harness) {
	s := h.store(t)
	_, err := s.Spawn(uuid.UUID{})
	code(t, err, core.CodeInvalid)
	ids := []uuid.UUID{ID(3), ID(1), ID(2), ID(0)}
	for _, id := range ids {
		e := spawn(t, s, id)
		if got := s.ID(e); got != id {
			t.Fatalf("ID = %s, want %s", got, id)
		}
		if got, ok := s.Lookup(id); !ok || got != e {
			t.Fatalf("Lookup(%s) = %v, %t", id, got, ok)
		}
	}
	_, err = s.Spawn(ID(1))
	code(t, err, core.CodeConflict)
	if s.Len() != len(ids) {
		t.Fatalf("Len = %d", s.Len())
	}
	sorted := slices.SortedFunc(slices.Values(ids), uuid.UUID.Compare)
	for i := range s.Len() {
		if got := s.ID(s.At(i)); got != sorted[i] {
			t.Fatalf("At(%d) = %s, want %s (ascending stable ID)", i, got, sorted[i])
		}
	}
	e, _ := s.Lookup(ID(2))
	if err := s.Destroy(e); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Lookup(ID(2)); ok {
		t.Fatal("Lookup finds a destroyed entity")
	}
	if s.ID(e) != (uuid.UUID{}) {
		t.Fatal("ID of a destroyed entity is not nil")
	}
	// The ID may be used again once its entity is gone.
	spawn(t, s, ID(2))
}

func testStaleHandles(t *testing.T, h *harness) {
	s := h.store(t)
	a := spawn(t, s, ID(1))
	add(t, s, a, BodyComponentID)
	if err := s.Destroy(a); err != nil {
		t.Fatal(err)
	}
	if s.Alive(a) || s.Has(a, BodyComponentID) || s.Get(a, BodyComponentID) != nil || s.Revision(a) != 0 {
		t.Fatal("a destroyed handle does not read as dead")
	}
	code(t, s.Destroy(a), core.CodeNotFound)
	_, err := s.Add(a, BodyComponentID)
	code(t, err, core.CodeNotFound)
	code(t, s.Remove(a, BodyComponentID), core.CodeNotFound)
	code(t, s.SetRevision(a, 3), core.CodeNotFound)
	b := spawn(t, s, ID(2)) // reuses a's slot
	if s.Alive(a) {
		t.Fatal("a stale handle reads as alive after its slot was reused")
	}
	if a == b {
		t.Fatal("a reused slot gave an equal handle")
	}
	if (world.Entity{}).IsZero() != true || s.Alive(world.Entity{}) {
		t.Fatal("the zero handle is not dead")
	}
}

func testSlotReuse(t *testing.T, h *harness) {
	s := h.store(t)
	var es []world.Entity
	for n := range 4 {
		es = append(es, spawn(t, s, ID(n)))
	}
	// Destroy 1, then 2: slots are reused last-destroyed first.
	for _, i := range []int{1, 2} {
		if err := s.Destroy(es[i]); err != nil {
			t.Fatal(err)
		}
	}
	x := spawn(t, s, ID(10))
	y := spawn(t, s, ID(11))
	if x.Index() != es[2].Index() || y.Index() != es[1].Index() {
		t.Fatalf("reused slots %d, %d; want %d, %d (last destroyed first)", x.Index(), y.Index(), es[2].Index(), es[1].Index())
	}
	if x.Generation() == es[2].Generation() || y.Generation() == es[1].Generation() {
		t.Fatal("a reused slot kept its generation")
	}
}

func each(s world.Store, with ...core.ComponentID) []uuid.UUID {
	var out []uuid.UUID
	s.Each(with, func(e world.Entity) bool {
		out = append(out, s.ID(e))
		return true
	})
	return out
}

func testStorageOrder(t *testing.T, h *harness) {
	build := func() world.Store {
		s := h.store(t)
		var es []world.Entity
		for n := range 4 {
			e := spawn(t, s, ID(n))
			add(t, s, e, BodyComponentID)
			es = append(es, e)
		}
		if err := s.Destroy(es[1]); err != nil {
			t.Fatal(err)
		}
		return s
	}
	got := each(build(), BodyComponentID)
	// Swap-remove: the last entity moves into the destroyed one's row.
	want := []uuid.UUID{ID(0), ID(3), ID(2)}
	if !slices.Equal(got, want) {
		t.Fatalf("storage order %v, want %v (swap-remove)", got, want)
	}
	if again := each(build(), BodyComponentID); !slices.Equal(again, got) {
		t.Fatal("the same operations gave a different storage order")
	}
}

func mustPanic(t *testing.T, what string, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatalf("%s during Each did not panic", what)
		}
	}()
	fn()
}

func testStructuralPanics(t *testing.T, h *harness) {
	s := h.store(t)
	e := spawn(t, s, ID(1))
	add(t, s, e, BodyComponentID)
	ops := map[string]func(){
		"spawn":   func() { _, _ = s.Spawn(ID(2)) },
		"destroy": func() { _ = s.Destroy(e) },
		"add":     func() { _, _ = s.Add(e, MarkerComponentID) },
		"remove":  func() { _ = s.Remove(e, BodyComponentID) },
	}
	for _, name := range []string{"spawn", "destroy", "add", "remove"} {
		mustPanic(t, name, func() {
			s.Each(nil, func(world.Entity) bool { ops[name](); return true })
		})
	}
	// The store is intact and usable after the panics.
	if s.Len() != 1 || !s.Alive(e) || !s.Has(e, BodyComponentID) || s.Has(e, MarkerComponentID) {
		t.Fatal("a panicking structural change left the store changed")
	}
	if _, ok := s.Lookup(ID(2)); ok {
		t.Fatal("a panicking spawn left an entity")
	}
	spawn(t, s, ID(3))
}

func testComponents(t *testing.T, h *harness) {
	s := h.store(t)
	e := spawn(t, s, ID(1))
	if s.Has(e, BodyComponentID) || s.Get(e, BodyComponentID) != nil {
		t.Fatal("a new entity has a component")
	}
	b := add(t, s, e, BodyComponentID).(*Body)
	if b.Health != 100 || b.Mass != 1 {
		t.Fatalf("a new Body is %+v, not the type's default", *b)
	}
	b.Count = 7
	if body(s, e).Count != 7 {
		t.Fatal("Get does not return the stored value")
	}
	_, err := s.Add(e, BodyComponentID)
	code(t, err, core.CodeConflict)
	_, err = s.Add(e, 59999)
	code(t, err, core.CodeNotFound)
	// Moving the entity between archetypes keeps its values.
	add(t, s, e, MarkerComponentID)
	if body(s, e).Count != 7 {
		t.Fatal("adding a component lost another component's value")
	}
	if err := s.Remove(e, MarkerComponentID); err != nil {
		t.Fatal(err)
	}
	code(t, s.Remove(e, MarkerComponentID), core.CodeNotFound)
	if body(s, e).Count != 7 {
		t.Fatal("removing a component lost another component's value")
	}
	// world.transform brings world.global_transform with it.
	tr := add(t, s, e, world.TransformComponentID).(*world.Transform)
	if *tr != world.IdentityTransform() {
		t.Fatalf("a new Transform is %+v, not the identity", *tr)
	}
	if !s.Has(e, world.GlobalTransformComponentID) {
		t.Fatal("adding world.transform did not add world.global_transform")
	}
	if err := s.Remove(e, world.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	if s.Has(e, world.GlobalTransformComponentID) {
		t.Fatal("removing world.transform left world.global_transform")
	}
	// The typed view reaches the same value.
	v := world.Read[Body](nil, s)
	if v.Get(e) != body(s, e) || !v.Has(e) || v.ID() != BodyComponentID {
		t.Fatal("the typed view disagrees with Get")
	}
}

func testEach(t *testing.T, h *harness) {
	s := h.store(t)
	for n := range 6 {
		e := spawn(t, s, ID(n))
		if n%2 == 0 {
			add(t, s, e, BodyComponentID)
		}
		if n%3 == 0 {
			add(t, s, e, MarkerComponentID)
		}
	}
	if got := each(s); len(got) != 6 {
		t.Fatalf("Each with no filter visited %d entities, want 6", len(got))
	}
	if got := each(s, BodyComponentID, MarkerComponentID); !slices.Equal(got, []uuid.UUID{ID(0)}) {
		t.Fatalf("Each(body, marker) = %v, want only %s", got, ID(0))
	}
	if got := each(s, 59999); len(got) != 0 {
		t.Fatal("Each over an unknown component visited entities")
	}
	n := 0
	s.Each(nil, func(world.Entity) bool { n++; return n < 2 })
	if n != 2 {
		t.Fatalf("Each did not stop when fn returned false (%d calls)", n)
	}
	// Stopping early closes the iteration: structural changes work again.
	spawn(t, s, ID(100))
}

func testRevisions(t *testing.T, h *harness) {
	s := h.store(t)
	e := spawn(t, s, ID(1))
	if s.Revision(e) != 0 {
		t.Fatal("a new entity's revision is not 0")
	}
	if err := s.SetRevision(e, 42); err != nil {
		t.Fatal(err)
	}
	add(t, s, e, BodyComponentID) // an archetype move keeps it
	if s.Revision(e) != 42 {
		t.Fatalf("revision %d after an archetype move, want 42", s.Revision(e))
	}
}

// testChanges: the change counter grows with every change a reader can
// see, and stays put when nothing changes, Propagate included.
func testChanges(t *testing.T, h *harness) {
	s := h.store(t)
	grew := func(what string, fn func()) {
		t.Helper()
		before := s.Changes()
		fn()
		if s.Changes() <= before {
			t.Fatalf("%s: Changes stayed at %d", what, before)
		}
	}
	same := func(what string, fn func()) {
		t.Helper()
		before := s.Changes()
		fn()
		if s.Changes() != before {
			t.Fatalf("%s: Changes went from %d to %d", what, before, s.Changes())
		}
	}
	var e world.Entity
	grew("Spawn", func() { e = spawn(t, s, ID(1)) })
	grew("Add", func() { add(t, s, e, world.TransformComponentID).(*world.Transform).Position[1] = 2 })
	grew("Add", func() { add(t, s, e, BodyComponentID) })
	grew("first Propagate", s.Propagate)
	same("Propagate with nothing changed", s.Propagate)
	same("reads", func() {
		_ = s.Get(e, BodyComponentID)
		_ = world.Read[Body](nil, s).Get(e)
		_, _ = s.Previous(e)
		s.Each([]core.ComponentID{BodyComponentID}, func(world.Entity) bool { return true })
	})
	same("a write through a pointer", func() { body(s, e).Count++ })
	grew("Touch", s.Touch)
	grew("a Write view", func() { world.Write[Body](nil, s).Get(e).Count++ })
	same("Propagate with nothing changed", s.Propagate)
	s.Get(e, world.TransformComponentID).(*world.Transform).Position[0] = 5
	grew("Propagate after a transform write", s.Propagate)
	same("Propagate with nothing changed", s.Propagate)
	var buf world.CommandBuffer
	grew("a CommandBuffer set", func() {
		buf.Set(world.RefID(ID(1)), BodyComponentID, 6, core.IntValue(7))
		buf.Flush(s, 1)
	})
	grew("Teleport", func() { _ = s.Teleport(e) })
	grew("HierarchyChanged", s.HierarchyChanged)
	grew("Remove", func() { _ = s.Remove(e, BodyComponentID) })
	grew("Destroy", func() { _ = s.Destroy(e) })
}

func global(t *testing.T, s world.Store, id uuid.UUID) world.GlobalTransform {
	t.Helper()
	e, ok := s.Lookup(id)
	if !ok {
		t.Fatalf("no entity %s", id)
	}
	return *s.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform)
}

func near(a, b mgl32.Vec3) bool {
	for i := range 3 {
		if d := a[i] - b[i]; d > 1e-5 || d < -1e-5 {
			return false
		}
	}
	return true
}

func testHierarchy(t *testing.T, h *harness) {
	s := h.store(t)
	mk := func(n int, parent int, pos mgl32.Vec3) world.Entity {
		e := spawn(t, s, ID(n))
		add(t, s, e, world.TransformComponentID).(*world.Transform).Position = pos
		if parent >= 0 {
			add(t, s, e, world.ParentComponentID).(*world.Parent).Entity = ID(parent)
		}
		return e
	}
	// Children spawned before their parents: order must not matter.
	c := mk(3, 2, mgl32.Vec3{0, 0, 1})
	b := mk(2, 1, mgl32.Vec3{0, 1, 0})
	a := mk(1, -1, mgl32.Vec3{1, 0, 0})
	tr := s.Get(a, world.TransformComponentID).(*world.Transform)
	tr.Rotation = mgl32.QuatRotate(mgl32.DegToRad(90), mgl32.Vec3{0, 0, 1})
	tr.Scale = mgl32.Vec3{2, 2, 2}
	s.Propagate()
	for e, want := range map[world.Entity]int{a: 0, b: 1, c: 2} {
		if d, ok := s.Depth(e); !ok || d != want {
			t.Fatalf("Depth = %d, %t; want %d", d, ok, want)
		}
	}
	// b: rotate (0,1,0)*2 by 90° about z -> (-2,0,0), plus (1,0,0).
	if g := global(t, s, ID(2)); !near(g.Position, mgl32.Vec3{-1, 0, 0}) || !near(g.Scale, mgl32.Vec3{2, 2, 2}) {
		t.Fatalf("child global %+v", g)
	}
	if g := global(t, s, ID(3)); !near(g.Position, mgl32.Vec3{-1, 0, 2}) {
		t.Fatalf("grandchild global %+v", g)
	}
	// A parent that does not exist reads as none: the entity is a root.
	d := mk(4, 77, mgl32.Vec3{5, 5, 5})
	s.Propagate()
	if dep, _ := s.Depth(d); dep != 0 || !near(global(t, s, ID(4)).Position, mgl32.Vec3{5, 5, 5}) {
		t.Fatal("an entity with a dangling parent is not a root")
	}
	// Reparent through a pointer, then tell the store.
	s.Get(c, world.ParentComponentID).(*world.Parent).Entity = ID(4)
	s.HierarchyChanged()
	s.Propagate()
	if g := global(t, s, ID(3)); !near(g.Position, mgl32.Vec3{5, 5, 6}) {
		t.Fatalf("reparented global %+v", g)
	}
	// Destroying a parent makes its children roots.
	if err := s.Destroy(d); err != nil {
		t.Fatal(err)
	}
	s.Propagate()
	if dep, _ := s.Depth(c); dep != 0 || !near(global(t, s, ID(3)).Position, mgl32.Vec3{0, 0, 1}) {
		t.Fatal("the child of a destroyed parent is not a root")
	}
	if _, ok := s.Depth(spawn(t, s, ID(9))); ok {
		t.Fatal("Depth reports an entity without a transform")
	}
}

func testHierarchyCycles(t *testing.T, h *harness) {
	s := h.store(t)
	for n := range 4 {
		e := spawn(t, s, ID(n))
		add(t, s, e, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{1, 0, 0}
		parent := (n + 1) % 3 // 0 -> 1 -> 2 -> 0, and 3 -> 1
		add(t, s, e, world.ParentComponentID).(*world.Parent).Entity = ID(parent)
	}
	s.Propagate() // must terminate
	e3, _ := s.Lookup(ID(3))
	if d, ok := s.Depth(e3); !ok || d != 1 {
		t.Fatalf("the child of a cycle member has depth %d, want 1", d)
	}
	for n := range 3 {
		e, _ := s.Lookup(ID(n))
		if d, _ := s.Depth(e); d != 0 {
			t.Fatalf("cycle member %d has depth %d, want 0 (treated as a root)", n, d)
		}
	}
}

// testKeepWorldReparent: world.WorldTransform agrees with the store's
// propagation, and a keep-world reparent leaves the entity and its
// children where they were, under a uniformly scaled parent (no shear) and
// under a non-uniformly scaled, rotated one (a shear_residual warning; the
// engine's composition still keeps the place). Cycles and dead parents are
// refused.
func testKeepWorldReparent(t *testing.T, h *harness) {
	s := h.store(t)
	populate(t, s)
	for i := range s.Len() {
		e := s.At(i)
		g, ok := world.WorldTransform(s, e)
		if !ok || !nearGlobal(g, global(t, s, s.ID(e))) {
			t.Fatalf("WorldTransform(%s) = %+v, the store propagated %+v", s.ID(e), g, global(t, s, s.ID(e)))
		}
	}

	s = h.store(t)
	mk := func(n, parent int, tr world.Transform) world.Entity {
		e := spawn(t, s, ID(n))
		*add(t, s, e, world.TransformComponentID).(*world.Transform) = tr
		if parent >= 0 {
			add(t, s, e, world.ParentComponentID).(*world.Parent).Entity = ID(parent)
		}
		return e
	}
	xf := func(pos mgl32.Vec3, deg float32, axis mgl32.Vec3, scale mgl32.Vec3) world.Transform {
		return world.Transform{Position: pos, Rotation: mgl32.QuatRotate(mgl32.DegToRad(deg), axis.Normalize()), Scale: scale}
	}
	mk(1, -1, xf(mgl32.Vec3{4, 0, -2}, 60, mgl32.Vec3{1, 1, 0}, mgl32.Vec3{2, 2, 2}))      // uniform
	mk(2, -1, xf(mgl32.Vec3{-1, 3, 0}, 30, mgl32.Vec3{0, 1, 0}, mgl32.Vec3{1, 3, 0.5}))    // non-uniform
	mk(5, 2, xf(mgl32.Vec3{0, 1, 0}, 10, mgl32.Vec3{1, 0, 0}, mgl32.Vec3{1, 1, 1}))        // under 2
	c := mk(3, 5, xf(mgl32.Vec3{1, 2, 3}, 45, mgl32.Vec3{0, 0, 1}, mgl32.Vec3{1, 0.5, 1})) // the entity moved
	mk(4, 3, xf(mgl32.Vec3{0, 0, 1}, 20, mgl32.Vec3{1, 0, 0}, mgl32.Vec3{1, 1, 1}))        // its child
	s.Propagate()
	before := map[int]world.GlobalTransform{3: global(t, s, ID(3)), 4: global(t, s, ID(4))}

	for _, tc := range []struct {
		name   string
		parent uuid.UUID
		shear  bool
	}{
		{"to a uniformly scaled parent", ID(1), false},
		{"to a root", uuid.UUID{}, false},
		{"to a non-uniformly scaled, rotated parent", ID(2), true},
	} {
		r, err := world.PlanReparent(s, c, tc.parent)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if w := r.Warnings(); tc.shear != (len(w) == 1 && w[0].Code == "shear_residual" && w[0].Size > world.ShearTolerance) || (!tc.shear && len(w) != 0) {
			t.Fatalf("%s: residual %g, warnings %+v", tc.name, r.ShearResidual, w)
		}
		if err := world.ApplyReparent(s, r); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		s.Propagate()
		if p, _ := s.Get(c, world.ParentComponentID).(*world.Parent); (p == nil) != (tc.parent == uuid.UUID{}) || (p != nil && p.Entity != tc.parent) {
			t.Fatalf("%s: parent link %+v", tc.name, p)
		}
		if d, _ := s.Depth(c); (d == 0) != (tc.parent == uuid.UUID{}) {
			t.Fatalf("%s: depth %d", tc.name, d)
		}
		for n, want := range before {
			if got := global(t, s, ID(n)); !nearGlobal(got, want) {
				t.Fatalf("%s: entity %d moved from %+v to %+v", tc.name, n, want, got)
			}
		}
	}

	e4, _ := s.Lookup(ID(4))
	if _, err := world.PlanReparent(s, c, ID(4)); core.CodeOf(err) != core.CodeInvalid {
		t.Fatalf("reparenting under its own child: got %v, want invalid", err)
	}
	if _, err := world.PlanReparent(s, e4, ID(4)); core.CodeOf(err) != core.CodeInvalid {
		t.Fatalf("reparenting under itself: got %v, want invalid", err)
	}
	if _, err := world.PlanReparent(s, c, ID(77)); core.CodeOf(err) != core.CodeNotFound {
		t.Fatalf("reparenting under a missing entity: got %v, want not_found", err)
	}
}

func nearGlobal(a, b world.GlobalTransform) bool {
	q := func(x, y mgl32.Quat) bool {
		d, f := float32(0), float32(0)
		for i := range 3 {
			d = max(d, abs32(x.V[i]-y.V[i]))
			f = max(f, abs32(x.V[i]+y.V[i]))
		}
		return min(max(d, abs32(x.W-y.W)), max(f, abs32(x.W+y.W))) <= 1e-5
	}
	return near(a.Position, b.Position) && near(a.Scale, b.Scale) && q(a.Rotation, b.Rotation)
}

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

// testDeleteWithRefs covers deleting referenced entities and assets
// (blueprint §15.7) with each on_refs policy, through the reference index,
// on a loaded scene held by the store and an unloaded sub-scene held only
// as a scene file's content.
//
// The loaded scene: 1 is a root, 2 its child; 3 refers to 2 and has a
// child 6; 4 refers to 1; 5 refers to the asset 600; 7 refers to 3. The
// unloaded sub-scene: 10 refers to 2 and has a child 11.
func testDeleteWithRefs(t *testing.T, h *harness) {
	loaded, unloaded, asset := ID(500), ID(501), ID(600)
	targets := map[int]int{3: 2, 4: 1, 5: 600, 7: 3}
	parents := map[int]int{2: 1, 6: 3}
	build := func(t *testing.T) (world.Store, *world.Scene, *world.RefIndex) {
		s := h.store(t)
		for n := 1; n <= 7; n++ {
			e := spawn(t, s, ID(n))
			b := add(t, s, e, BodyComponentID).(*Body)
			if to, ok := targets[n]; ok {
				b.Target = ID(to)
			}
			if p, ok := parents[n]; ok {
				add(t, s, e, world.ParentComponentID).(*world.Parent).Entity = ID(p)
			}
		}
		sub := &world.Scene{Entities: []world.SceneEntity{
			{ID: ID(10), Components: []world.SceneComponent{{Name: "worldtest.body", Fields: []world.SceneField{{ID: 5, Value: core.UUIDValue(ID(2))}}}}},
			{ID: ID(11), Components: []world.SceneComponent{{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(ID(10))}}}}},
		}}
		idx := world.NewRefIndex()
		idx.SetScene(loaded, world.Capture(s, core.ScenePersist), s.Types())
		idx.SetScene(unloaded, sub, s.Types())
		return s, sub, idx
	}
	alive := func(s world.Store) []int {
		var out []int
		for n := 1; n <= 7; n++ {
			if _, ok := s.Lookup(ID(n)); ok {
				out = append(out, n)
			}
		}
		return out
	}
	target := func(s world.Store, n int) uuid.UUID {
		e, _ := s.Lookup(ID(n))
		return body(s, e).Target
	}
	from := func(t *testing.T, rs []world.Reference) map[uuid.UUID]uuid.UUID {
		t.Helper()
		m := map[uuid.UUID]uuid.UUID{}
		for _, r := range rs {
			if r.Component != "worldtest.body" || r.Field != "target" {
				t.Fatalf("reference %+v is not worldtest.body.target", r)
			}
			m[r.From.ID] = r.From.Scene
		}
		return m
	}
	apply := func(t *testing.T, s world.Store, sub *world.Scene, idx *world.RefIndex, p *world.DeletePlan) {
		t.Helper()
		if err := world.ApplyDelete(s, loaded, p); err != nil {
			t.Fatal(err)
		}
		if _, err := world.ApplyDeleteToScene(sub, unloaded, p, nil, s.Types()); err != nil {
			t.Fatal(err)
		}
		idx.Apply(p)
	}

	t.Run("fail", func(t *testing.T) {
		s, _, idx := build(t)
		p, err := idx.PlanDelete([]uuid.UUID{ID(1)}, world.RefsFail)
		code(t, err, core.CodeInvalid)
		want := map[uuid.UUID]uuid.UUID{ID(3): loaded, ID(4): loaded, ID(10): unloaded}
		if got := from(t, p.Refs); !maps.Equal(got, want) {
			t.Fatalf("blocking references from %v, want %v (the unloaded sub-scene's included)", got, want)
		}
		if !slices.Equal(alive(s), []int{1, 2, 3, 4, 5, 6, 7}) {
			t.Fatal("a refused delete changed the store")
		}
		// Nothing outside refers to 4: it deletes under fail.
		p, err = idx.PlanDelete([]uuid.UUID{ID(4)}, world.RefsFail)
		if err != nil || len(p.Entities) != 1 {
			t.Fatalf("an unreferenced delete: %+v, %v", p, err)
		}
	})

	t.Run("null", func(t *testing.T) {
		s, sub, idx := build(t)
		p, err := idx.PlanDelete([]uuid.UUID{ID(1)}, world.RefsNull)
		if err != nil {
			t.Fatal(err)
		}
		want := []uuid.UUID{loaded, unloaded}
		slices.SortFunc(want, uuid.UUID.Compare)
		if got := p.Scenes(); !slices.Equal(got, want) {
			t.Fatalf("scenes %v", got)
		}
		apply(t, s, sub, idx, p)
		if got := alive(s); !slices.Equal(got, []int{3, 4, 5, 6, 7}) {
			t.Fatalf("alive %v, want 1 and its child deleted", got)
		}
		if target(s, 3) != (uuid.UUID{}) || target(s, 4) != (uuid.UUID{}) || target(s, 5) != asset || target(s, 7) != ID(3) {
			t.Fatal("the references into the delete were not set to none, or others were")
		}
		if v := sub.Entities[slices.IndexFunc(sub.Entities, func(e world.SceneEntity) bool { return e.ID == ID(10) })].Components[0].Fields[0].Value; v.UUID() != (uuid.UUID{}) {
			t.Fatalf("the unloaded sub-scene still refers to %s", v.UUID())
		}
		if rs := idx.RefsTo(ID(2)); len(rs) != 0 {
			t.Fatalf("the index still lists %v", rs)
		}
	})

	t.Run("cascade", func(t *testing.T) {
		s, sub, idx := build(t)
		p, err := idx.PlanDelete([]uuid.UUID{ID(1)}, world.RefsCascade)
		if err != nil || len(p.Refs) != 0 {
			t.Fatalf("%v, references %v", err, p.Refs)
		}
		apply(t, s, sub, idx, p)
		// 3 refers to 2, 7 to 3, 6 is 3's child, 4 refers to 1; in the
		// sub-scene 10 refers to 2 and 11 is its child.
		if got := alive(s); !slices.Equal(got, []int{5}) {
			t.Fatalf("alive %v, want only 5", got)
		}
		if len(sub.Entities) != 0 {
			t.Fatalf("the unloaded sub-scene keeps %d entities", len(sub.Entities))
		}
	})

	t.Run("asset", func(t *testing.T) {
		s, sub, idx := build(t)
		p, err := idx.PlanDelete([]uuid.UUID{asset}, world.RefsFail)
		code(t, err, core.CodeInvalid)
		if len(p.Refs) != 1 || p.Refs[0].From.ID != ID(5) || !slices.Equal(p.Assets, []uuid.UUID{asset}) {
			t.Fatalf("plan %+v", p)
		}
		if p, err = idx.PlanDelete([]uuid.UUID{asset}, world.RefsNull); err != nil {
			t.Fatal(err)
		}
		apply(t, s, sub, idx, p)
		if target(s, 5) != (uuid.UUID{}) || len(alive(s)) != 7 {
			t.Fatal("deleting an asset under null did not clear the one reference to it")
		}
		s, sub, idx = build(t)
		p, _ = idx.PlanDelete([]uuid.UUID{asset}, world.RefsCascade)
		apply(t, s, sub, idx, p)
		if got := alive(s); !slices.Equal(got, []int{1, 2, 3, 4, 6, 7}) {
			t.Fatalf("alive %v after cascading an asset delete, want all but 5", got)
		}
	})

	t.Run("stale index", func(t *testing.T) {
		s, _, idx := build(t)
		p, _ := idx.PlanDelete([]uuid.UUID{ID(1)}, world.RefsNull)
		e3, _ := s.Lookup(ID(3))
		body(s, e3).Target = ID(4) // changed after the index was built
		code(t, world.ApplyDelete(s, loaded, p), core.CodeConflict)
		if len(alive(s)) != 7 || target(s, 4) != ID(1) {
			t.Fatal("a stale plan changed the store")
		}
	})
}

// testInterpolation covers the previous pose rendering blends from
// (blueprint §15.1): it trails the current pose by one propagate, and an
// entity with nothing to blend from (new, loaded, reparented, teleported,
// or the child of one of those) starts with previous = current, so it
// never blends in from the origin or sweeps across the world.
func testInterpolation(t *testing.T, h *harness) {
	s := h.store(t)
	at := func(n int, x float32) world.Entity {
		e := spawn(t, s, ID(n))
		add(t, s, e, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{x, 0, 0}
		return e
	}
	move := func(e world.Entity, x float32) {
		s.Get(e, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{x, 0, 0}
	}
	prevX := func(e world.Entity) float32 {
		t.Helper()
		p, ok := s.Previous(e)
		if !ok {
			t.Fatalf("no previous pose for %v", s.ID(e))
		}
		return p.Position[0]
	}
	a := at(1, 10)
	if _, ok := s.Previous(a); ok {
		t.Fatal("an entity never propagated has a previous pose")
	}
	s.Propagate()
	if x := prevX(a); x != 10 {
		t.Fatalf("a new entity's previous x = %v, want its current 10 (not the origin)", x)
	}
	move(a, 11)
	s.Propagate()
	if x := prevX(a); x != 10 {
		t.Fatalf("previous x = %v after a move to 11, want 10", x)
	}
	// A child spawned under a moving parent starts at rest; afterwards it
	// trails with its parent.
	c := at(2, 1)
	add(t, s, c, world.ParentComponentID).(*world.Parent).Entity = ID(1)
	move(a, 12)
	s.Propagate()
	if pa, pc := prevX(a), prevX(c); pa != 11 || pc != 13 {
		t.Fatalf("previous x: parent %v (want 11), new child %v (want its current 13)", pa, pc)
	}
	move(a, 13)
	s.Propagate()
	if pc := prevX(c); pc != 13 {
		t.Fatalf("child previous x = %v, want 13", pc)
	}
	// Teleport: the next propagate skips the blend for the entity and its
	// children; the one after blends again.
	if err := s.Teleport(a); err != nil {
		t.Fatal(err)
	}
	move(a, 100)
	s.Propagate()
	if pa, pc := prevX(a), prevX(c); pa != 100 || pc != 101 {
		t.Fatalf("after a teleport, previous x: %v and %v, want 100 and 101", pa, pc)
	}
	move(a, 101)
	s.Propagate()
	if pa := prevX(a); pa != 100 {
		t.Fatalf("the teleport outlived its propagate: previous x = %v, want 100", pa)
	}
	// A system that writes the global pose directly after a propagate
	// (one placing visuals after physics) is blended from what it wrote.
	s.Get(a, world.GlobalTransformComponentID).(*world.GlobalTransform).Position[0] = 300
	s.Propagate()
	if pa := prevX(a); pa != 300 {
		t.Fatalf("previous x = %v after a direct write of 300, want 300", pa)
	}
	// The same through a command buffer.
	var buf world.CommandBuffer
	buf.Teleport(world.RefID(ID(1)))
	buf.Teleport(world.RefID(ID(99)))
	move(a, 50)
	if st := buf.Flush(s, 1); st.Teleported != 1 || st.Missing != 1 {
		t.Fatalf("flush stats %+v, want 1 teleported and 1 missing", st)
	}
	s.Propagate()
	if pa := prevX(a); pa != 50 {
		t.Fatalf("a queued teleport did not skip the blend: previous x = %v", pa)
	}
	// A system that places it after a propagate sets the pose to blend from
	// only where that propagate had none.
	place := func(e world.Entity, x float32) {
		p := world.IdentityGlobal()
		p.Position[0] = x
		s.Place(e, p)
	}
	place(a, 60)
	if x := s.Get(a, world.GlobalTransformComponentID).(*world.GlobalTransform).Position[0]; x != 60 || prevX(a) != 60 {
		t.Fatalf("placed at 60 after a teleport: x = %v, previous x = %v", x, prevX(a))
	}
	s.Propagate()
	place(a, 61)
	if pa := prevX(a); pa != 60 {
		t.Fatalf("placed at 61 a tick later: previous x = %v, want 60", pa)
	}
	place(world.Entity{}, 1)
	// Reparent: the global pose jumps, so the blend is skipped.
	b := at(3, 1000)
	s.Propagate()
	s.Get(c, world.ParentComponentID).(*world.Parent).Entity = ID(3)
	s.HierarchyChanged()
	s.Propagate()
	if pc := prevX(c); pc != 1001 {
		t.Fatalf("after a reparent, previous x = %v, want the current 1001", pc)
	}
	// Removing and adding the transform again starts over too.
	if err := s.Remove(b, world.TransformComponentID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Previous(b); ok {
		t.Fatal("an entity without a transform has a previous pose")
	}
	add(t, s, b, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{-5, 0, 0}
	s.Propagate()
	if pb := prevX(b); pb != -5 {
		t.Fatalf("a re-added transform blends from %v, want its current -5", pb)
	}
	// A destroyed entity's reused slot starts fresh.
	if err := s.Destroy(a); err != nil {
		t.Fatal(err)
	}
	code(t, s.Teleport(a), core.CodeNotFound)
	if _, ok := s.Previous(a); ok {
		t.Fatal("a dead handle has a previous pose")
	}
	d := at(4, 7)
	s.Propagate()
	if pd := prevX(d); pd != 7 {
		t.Fatalf("an entity in a reused slot blends from %v, want its current 7", pd)
	}
	// A loaded world starts at rest.
	l := h.store(t)
	if err := world.LoadWorld(l, world.AppendWorld(nil, s, core.SavePersist), core.SavePersist); err != nil {
		t.Fatal(err)
	}
	ld, _ := l.Lookup(ID(4))
	if p, ok := l.Previous(ld); !ok || p.Position[0] != 7 {
		t.Fatalf("a loaded entity's previous pose is %+v, %t; want its current x 7", p, ok)
	}
}

// masks are the uses of the one serializer.
var masks = []struct {
	name string
	m    core.ClassMask
}{
	{"scene", core.ScenePersist},
	{"baked", core.BakedPersist},
	{"save", core.SavePersist},
	{"snapshot", core.SnapshotPersist},
}

func testSaveLoadSave(t *testing.T, h *harness) {
	for _, mk := range masks {
		t.Run(mk.name, func(t *testing.T) {
			s := h.store(t)
			populate(t, s)
			a := world.AppendWorld(nil, s, mk.m)
			if again := world.AppendWorld(nil, s, mk.m); !bytes.Equal(a, again) {
				t.Fatal("two saves of one world differ")
			}
			r := h.store(t)
			if err := world.LoadWorld(r, a, mk.m); err != nil {
				t.Fatal(err)
			}
			b := world.AppendWorld(nil, r, mk.m)
			if !bytes.Equal(a, b) {
				t.Fatalf("save -> load -> save differs: %d bytes, then %d", len(a), len(b))
			}
			if mk.m == core.SavePersist || mk.m == core.SnapshotPersist {
				if hashOf(s) != hashOf(r) {
					t.Fatal("save -> load changed the state hash")
				}
			}
			// Derived data is recomputed on load.
			for i := range s.Len() {
				id := s.ID(s.At(i))
				if g, want := global(t, r, id), global(t, s, id); !near(g.Position, want.Position) {
					t.Fatalf("entity %s: global %v after load, want %v", id, g.Position, want.Position)
				}
			}
		})
	}
}

func testPersistenceClasses(t *testing.T, h *harness) {
	s := h.store(t)
	populate(t, s)
	load := func(m core.ClassMask) world.Store {
		r := h.store(t)
		if err := world.LoadWorld(r, world.AppendWorld(nil, s, m), m); err != nil {
			t.Fatal(err)
		}
		return r
	}
	e5, _ := s.Lookup(ID(5))
	src := body(s, e5)
	sc := load(core.ScenePersist)
	re5, _ := sc.Lookup(ID(5))
	b := body(sc, re5)
	if b.Position != src.Position || b.Folder != src.Folder || b.Target != src.Target || b.Mass != src.Mass {
		t.Fatal("a scene lost authored or editor fields")
	}
	if b.Health != 100 || b.Count != 0 || b.Awake || b.Speed != 0 {
		t.Fatalf("a scene carried runtime or derived fields: %+v", *b)
	}
	sv := load(core.SavePersist)
	se5, _ := sv.Lookup(ID(5))
	b = body(sv, se5)
	if b.Health != src.Health || b.Count != src.Count || b.Awake != src.Awake || b.Position != src.Position {
		t.Fatal("a save lost authored or runtime fields")
	}
	if b.Folder != 0 || b.Speed != 0 {
		t.Fatalf("a save carried editor or derived fields: %+v", *b)
	}
	e0, _ := sv.Lookup(ID(0))
	if sv.Has(e0, world.EditorInfoComponentID) {
		t.Fatal("a save carried an editor-only component")
	}
	if !sv.Has(e0, MarkerComponentID) {
		t.Fatal("a save lost an authored-only component")
	}
	bk := load(core.BakedPersist)
	be5, _ := bk.Lookup(ID(5))
	if b := body(bk, be5); b.Folder != 0 {
		t.Fatal("baking did not strip editor fields")
	}
	// Data for one use is refused by another.
	r := h.store(t)
	err := world.LoadWorld(r, world.AppendWorld(nil, s, core.ScenePersist), core.SavePersist)
	if !errors.Is(err, world.ErrSnapshot) {
		t.Fatalf("scene data loaded as a save: %v", err)
	}
}

func testCorruptData(t *testing.T, h *harness) {
	s := h.store(t)
	populate(t, s)
	data := world.AppendWorld(nil, s, core.SavePersist)
	for n := range len(data) {
		if err := world.LoadWorld(h.store(t), data[:n], core.SavePersist); err == nil {
			t.Fatalf("a %d-byte prefix of %d loaded", n, len(data))
		}
	}
	if err := world.LoadWorld(h.store(t), append(slices.Clone(data), 0), core.SavePersist); err == nil {
		t.Fatal("trailing data loaded")
	}
	if err := world.LoadWorld(s, data, core.SavePersist); err == nil {
		t.Fatal("LoadWorld into a non-empty store succeeded")
	}
}

func testCanonicalJSON(t *testing.T, h *harness) {
	s := h.store(t)
	populate(t, s)
	types := s.Types()
	a, err := world.MarshalScene(world.Capture(s, core.ScenePersist), types)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := world.ParseScene(a, types, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, a)
	}
	b, err := world.MarshalScene(sc, types)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatalf("write -> parse -> write differs:\n%s\n---\n%s", a, b)
	}
	r := h.store(t)
	if _, err := world.Instantiate(r, sc, core.ScenePersist); err != nil {
		t.Fatal(err)
	}
	c, err := world.MarshalScene(world.Capture(r, core.ScenePersist), types)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, c) {
		t.Fatalf("capture -> file -> store -> capture differs:\n%s\n---\n%s", a, c)
	}
	// The binary scene encoding agrees with the JSON one.
	if !bytes.Equal(world.AppendWorld(nil, s, core.ScenePersist), world.AppendWorld(nil, r, core.ScenePersist)) {
		t.Fatal("a store loaded from JSON encodes differently from the original")
	}
}

func testCommandBufferMerge(t *testing.T, h *harness) {
	s := h.store(t)
	keep := spawn(t, s, ID(1))
	victim := spawn(t, s, ID(2))
	var b world.CommandBuffer
	// Same-buffer spawn: the Ref resolves at the flush.
	n := b.Spawn()
	b.Add(n, BodyComponentID)
	b.Set(n, BodyComponentID, 6, core.IntValue(5))
	// Destroy plus add on one entity: destroy wins.
	b.Add(world.RefID(ID(2)), BodyComponentID)
	b.Destroy(world.RefID(ID(2)))
	b.Destroy(world.RefID(ID(2))) // double destroy: a duplicate
	// Duplicate add.
	b.Add(world.RefID(ID(1)), MarkerComponentID)
	b.Add(world.RefID(ID(1)), MarkerComponentID)
	// Spawned and destroyed in one buffer: never created.
	gone := b.Spawn()
	b.Destroy(gone)
	// Missing entity.
	b.Set(world.RefID(ID(99)), BodyComponentID, 6, core.IntValue(1))
	st := b.Flush(s, 7)
	if b.Len() != 0 {
		t.Fatal("Flush left commands queued")
	}
	if s.Alive(victim) {
		t.Fatal("destroy did not win")
	}
	if !s.Has(keep, MarkerComponentID) {
		t.Fatal("the add was dropped")
	}
	id := world.DeriveID(7, 0)
	e, ok := s.Lookup(id)
	if !ok || body(s, e) == nil || body(s, e).Count != 5 {
		t.Fatal("commands on a same-buffer spawn did not apply to it")
	}
	if _, ok := s.Lookup(world.DeriveID(7, 1)); ok {
		t.Fatal("an entity spawned and destroyed in one buffer exists")
	}
	if s.SpawnCounter() != 2 {
		t.Fatalf("spawn counter %d, want 2", s.SpawnCounter())
	}
	want := world.FlushStats{Spawned: 1, Destroyed: 1, Added: 2, Set: 1, Duplicates: 2, Superseded: 3, Missing: 1}
	if st != want {
		t.Fatalf("stats %+v, want %+v", st, want)
	}
}

// testCommandBufferAddAgain: an add after a remove is not a repeat.
func testCommandBufferAddAgain(t *testing.T, h *harness) {
	s := h.store(t)
	e := spawn(t, s, ID(1))
	r := world.RefID(ID(1))
	var b world.CommandBuffer
	b.Add(r, MarkerComponentID)
	b.Remove(r, MarkerComponentID)
	b.Add(r, MarkerComponentID)
	b.Add(r, MarkerComponentID) // a duplicate again
	b.Set(r, MarkerComponentID, 1, core.UintValue(5))
	st := b.Flush(s, 7)
	if m, ok := s.Get(e, MarkerComponentID).(*Marker); !ok || m.Kind != 5 {
		t.Errorf("marker %+v after add, remove, add and set, want kind 5", m)
	}
	if want := (world.FlushStats{Added: 2, Removed: 1, Set: 1, Duplicates: 1}); st != want {
		t.Errorf("stats %+v, want %+v", st, want)
	}
}

func testDerivedIDs(t *testing.T, h *harness) {
	run := func() []uuid.UUID {
		s := h.store(t)
		var b world.CommandBuffer
		for range 5 {
			b.Spawn()
		}
		b.Flush(s, 1234)
		b.Spawn()
		b.Flush(s, 1234)
		return each(s)
	}
	a, b := run(), run()
	slices.SortFunc(a, uuid.UUID.Compare)
	slices.SortFunc(b, uuid.UUID.Compare)
	if !slices.Equal(a, b) || len(a) != 6 {
		t.Fatalf("derived IDs differ between runs: %v vs %v", a, b)
	}
	for i, id := range a {
		if id[6]>>4 != 8 {
			t.Fatalf("derived ID %d %s is not version 8", i, id)
		}
	}
}

func hashOf(s world.Store) uint64 {
	h := core.NewStateHasher(0)
	world.HashStore(s, &h)
	return h.Sum64()
}

func testStateHash(t *testing.T, h *harness) {
	a := h.store(t)
	populate(t, a)
	// The same content built in another order hashes the same: entities
	// are hashed in stable-ID order, never storage order.
	b := h.store(t)
	if err := world.LoadWorld(b, world.AppendWorld(nil, a, core.ScenePersist|core.SavePersist), core.ScenePersist|core.SavePersist); err != nil {
		t.Fatal(err)
	}
	if hashOf(a) != hashOf(b) {
		t.Fatal("equal worlds hash differently")
	}
	e, _ := a.Lookup(ID(4))
	before := hashOf(a)
	body(a, e).Folder++ // editor: not simulation state
	body(a, e).Speed++  // derived: not simulation state
	if hashOf(a) != before {
		t.Fatal("an editor or derived field changed the state hash")
	}
	body(a, e).Count++ // runtime
	if hashOf(a) == before {
		t.Fatal("a runtime field did not change the state hash")
	}
	body(a, e).Count--
	a.SetSpawnCounter(a.SpawnCounter() + 1)
	if hashOf(a) == before {
		t.Fatal("the spawn counter is not hashed")
	}
}

// testRestoreEquivalence is the restore-equivalence gate in small (§15.2):
// snapshot, restore, then run the same commands on both: the hashes stay
// equal.
func testRestoreEquivalence(t *testing.T, h *harness) {
	a := h.store(t)
	populate(t, a)
	b := h.store(t)
	if _, err := world.Clone(b, a, core.SnapshotPersist, nil); err != nil {
		t.Fatal(err)
	}
	for tick := range 20 {
		for _, s := range []world.Store{a, b} {
			var buf world.CommandBuffer
			r := buf.Spawn()
			buf.Add(r, BodyComponentID)
			buf.Set(r, BodyComponentID, 6, core.IntValue(int64(tick)))
			buf.Destroy(world.RefID(s.ID(s.At(tick % s.Len()))))
			buf.Flush(s, 99)
			s.Propagate()
		}
		if ha, hb := hashOf(a), hashOf(b); ha != hb {
			t.Fatalf("tick %d: original %x, restored %x", tick, ha, hb)
		}
	}
}

func testZeroAllocs(t *testing.T, h *harness) {
	s := h.store(t)
	populate(t, s)
	e, _ := s.Lookup(ID(3))
	var hs core.StateHasher
	var buf world.CommandBuffer
	data := world.AppendWorld(nil, s, core.SavePersist)
	with := []core.ComponentID{BodyComponentID}
	var visited int
	count := func(world.Entity) bool { visited++; return true }
	v := world.Write[Body](nil, s)
	cases := map[string]func(){
		"Get":       func() { _ = s.Get(e, BodyComponentID) },
		"Has":       func() { _ = s.Has(e, BodyComponentID) },
		"Lookup":    func() { _, _ = s.Lookup(ID(3)) },
		"At/ID":     func() { _ = s.ID(s.At(2)) },
		"View":      func() { v.Get(e).Count++ },
		"Each":      func() { s.Each(with, count) },
		"Propagate": func() { s.Propagate() },
		"Previous":  func() { _, _ = s.Previous(e) },
		"Place":     func() { s.Place(e, world.IdentityGlobal()) },
		"FlushTeleport": func() {
			buf.Teleport(world.RefID(ID(3)))
			buf.Flush(s, 1)
		},
		"HashStore": func() { hs = core.NewStateHasher(0); world.HashStore(s, &hs) },
		"AppendWorld": func() {
			data = world.AppendWorld(data[:0], s, core.SavePersist)
		},
		"FlushSet": func() {
			buf.Set(world.RefID(ID(3)), BodyComponentID, 6, core.IntValue(1))
			buf.Flush(s, 1)
		},
	}
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		fn := cases[name]
		fn() // warm up: grow buffers
		if n := testing.AllocsPerRun(100, fn); n != 0 {
			t.Errorf("%s allocates %v times per call, want 0", name, n)
		}
	}
	if visited == 0 {
		t.Error("Each visited nothing")
	}
}
