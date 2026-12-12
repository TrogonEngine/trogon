package world

import (
	"cmp"
	"reflect"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/mlange-42/ark/ecs"

	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
)

// stableID and revision are the two columns the engine adds to every Ark
// entity (blueprint §7): the stable ID and the entity revision. They are
// plain components, private to this package.
type stableID struct{ id uuid.UUID }

type revision struct{ rev uint64 }

// slot is one component type as this store holds it in Ark.
type slot struct {
	ct  *world.ComponentType
	id  ecs.ID
	typ reflect.Type // T, to box pointers into Ark storage as *T
}

// entry is one entity in stable-ID order.
type entry struct {
	id uuid.UUID
	e  ecs.Entity
}

// Store is a world's entity storage on Ark: it implements world.Store (the
// conformance suite in contracts/world/worldtest runs against it) and
// core.CommandTarget (the world's command bus writes through it).
//
// Ark provides the archetype storage, handles with generations and
// queries. The store adds what Ark does not have (review 2026-12-08): the
// stable-ID and revision columns, the stable-ID index and its sorted order,
// the depth-sorted hierarchy, and typed access to components that are
// registered at run time by schema.
//
// Components registered through world.Types are reached through Ark's
// Unsafe API by Ark component ID; Get boxes the pointer Ark returns as a
// *T in an any, with reflect.NewAt. That is the one use of reflection at
// run time: it neither walks nor copies the value and does not allocate.
// The engine's own transform components, used every tick by propagation,
// are reached through typed ecs.Maps instead.
type Store struct {
	types *world.Types
	w     *ecs.World
	base  *ecs.Map2[stableID, revision]
	ids   *ecs.Map[stableID]
	revs  *ecs.Map[revision]

	slots   []slot // ascending component ID
	scratch []ecs.ID
	index   map[uuid.UUID]ecs.Entity
	sorted  []entry      // ascending stable ID
	handles []ecs.Entity // current Ark entity by Ark ID, to check handles
	spawns  uint64
	changes uint64 // see Changes
	// settled is true while the store is unchanged since a Propagate that
	// itself found nothing to change, as of settledAt; see propagateEdit.
	settled   bool
	settledAt uint64

	hier hierarchy
}

// NewStore returns an empty store for the component types in types. Types
// added to types later are picked up when first used.
func NewStore(types *world.Types) *Store {
	w := ecs.NewWorld()
	s := &Store{
		types: types,
		w:     w,
		base:  ecs.NewMap2[stableID, revision](w),
		ids:   ecs.NewMap[stableID](w),
		revs:  ecs.NewMap[revision](w),
		index: map[uuid.UUID]ecs.Entity{},
	}
	s.syncSlots()
	s.hier.init(w)
	return s
}

// syncSlots registers every type of s.types with Ark that is not yet
// registered.
func (s *Store) syncSlots() {
	if len(s.slots) == s.types.Len() {
		return
	}
	for i := range s.types.Len() {
		ct := s.types.At(i)
		j, found := slices.BinarySearchFunc(s.slots, ct.ID(), func(sl slot, id core.ComponentID) int { return cmp.Compare(sl.ct.ID(), id) })
		if found {
			continue
		}
		s.slots = slices.Insert(s.slots, j, slot{ct: ct, id: ecs.TypeID(s.w, ct.GoType()), typ: ct.GoType()})
	}
}

// slot returns the slot of a component ID, or nil for an unknown one. It
// does not allocate once the type is registered.
func (s *Store) slot(c core.ComponentID) *slot {
	for range 2 {
		j, found := slices.BinarySearchFunc(s.slots, c, func(sl slot, id core.ComponentID) int { return cmp.Compare(sl.ct.ID(), id) })
		if found {
			return &s.slots[j]
		}
		if _, ok := s.types.ByID(c); !ok {
			return nil
		}
		s.syncSlots()
	}
	return nil
}

// Types returns the store's component types.
func (s *Store) Types() *world.Types { return s.types }

// handle converts an Ark entity to a world handle.
func handle(e ecs.Entity) world.Entity { return world.MakeEntity(e.ID(), e.Gen()) }

// ark converts a world handle to a live Ark entity.
func (s *Store) ark(e world.Entity) (ecs.Entity, bool) {
	i := int(e.Index())
	if e.IsZero() || i >= len(s.handles) {
		return ecs.Entity{}, false
	}
	a := s.handles[i]
	if a.Gen() != e.Generation() || a.ID() != e.Index() || !s.w.Alive(a) {
		return ecs.Entity{}, false
	}
	return a, true
}

// structural panics if a query is open: Ark would panic too, but only
// after this store had changed its own index. It counts a change.
func (s *Store) structural() {
	s.changes++
	if s.w.IsLocked() {
		panic("world: structural change (spawn, destroy, add or remove a component) during iteration; queue it in a world.CommandBuffer")
	}
}

// Spawn implements world.Store.
func (s *Store) Spawn(id uuid.UUID) (world.Entity, error) {
	s.structural()
	if id == (uuid.UUID{}) {
		return world.Entity{}, core.Codef(core.CodeInvalid, "spawn: the nil UUID is not a stable ID")
	}
	if _, ok := s.index[id]; ok {
		return world.Entity{}, core.Codef(core.CodeConflict, "spawn: entity %s already exists", id)
	}
	a := s.base.NewEntity(&stableID{id: id}, &revision{})
	s.index[id] = a
	i, _ := slices.BinarySearchFunc(s.sorted, id, func(en entry, id uuid.UUID) int { return en.id.Compare(id) })
	s.sorted = slices.Insert(s.sorted, i, entry{id: id, e: a})
	for int(a.ID()) >= len(s.handles) {
		s.handles = append(s.handles, ecs.Entity{})
	}
	s.handles[a.ID()] = a
	return handle(a), nil
}

// Destroy implements world.Store.
func (s *Store) Destroy(e world.Entity) error {
	s.structural()
	a, ok := s.ark(e)
	if !ok {
		return core.Codef(core.CodeNotFound, "destroy: entity handle %d/%d is not alive", e.Index(), e.Generation())
	}
	id := s.ids.Get(a).id
	delete(s.index, id)
	i, _ := slices.BinarySearchFunc(s.sorted, id, func(en entry, id uuid.UUID) int { return en.id.Compare(id) })
	s.sorted = slices.Delete(s.sorted, i, i+1)
	if s.hier.xf.Has(a) {
		s.hier.dirty = true
	}
	s.w.RemoveEntity(a)
	return nil
}

// Alive implements world.Store.
func (s *Store) Alive(e world.Entity) bool {
	_, ok := s.ark(e)
	return ok
}

// Lookup implements world.Store.
func (s *Store) Lookup(id uuid.UUID) (world.Entity, bool) {
	a, ok := s.index[id]
	if !ok {
		return world.Entity{}, false
	}
	return handle(a), true
}

// ID implements world.Store.
func (s *Store) ID(e world.Entity) uuid.UUID {
	a, ok := s.ark(e)
	if !ok {
		return uuid.UUID{}
	}
	return s.ids.Get(a).id
}

// Len implements world.Store.
func (s *Store) Len() int { return len(s.sorted) }

// At implements world.Store.
func (s *Store) At(i int) world.Entity { return handle(s.sorted[i].e) }

// Revision implements world.Store.
func (s *Store) Revision(e world.Entity) uint64 {
	a, ok := s.ark(e)
	if !ok {
		return 0
	}
	return s.revs.Get(a).rev
}

// SetRevision implements world.Store.
func (s *Store) SetRevision(e world.Entity, rev uint64) error {
	a, ok := s.ark(e)
	if !ok {
		return core.Codef(core.CodeNotFound, "entity handle %d/%d is not alive", e.Index(), e.Generation())
	}
	s.revs.Get(a).rev = rev
	return nil
}

// Add implements world.Store. Adding world.transform also adds
// world.global_transform, which propagation fills in.
func (s *Store) Add(e world.Entity, c core.ComponentID) (any, error) {
	s.structural()
	a, ok := s.ark(e)
	if !ok {
		return nil, core.Codef(core.CodeNotFound, "add component %d: entity handle %d/%d is not alive", c, e.Index(), e.Generation())
	}
	sl := s.slot(c)
	if sl == nil {
		return nil, core.Codef(core.CodeNotFound, "add: component %d is not registered", c)
	}
	u := s.w.Unsafe()
	if u.Has(a, sl.id) {
		return nil, core.Codef(core.CodeConflict, "add: entity %s already has component %q", s.ids.Get(a).id, sl.ct.Name())
	}
	u.Add(a, sl.id)
	if c == world.TransformComponentID && !s.hier.gx.Has(a) {
		s.hier.gx.Add(a, new(world.IdentityGlobal()))
	}
	p := s.box(sl, a)
	sl.ct.Init(p)
	if hierarchyComponent(c) {
		s.hier.dirty = true
	}
	return p, nil
}

// Remove implements world.Store. Removing world.transform also removes
// world.global_transform.
func (s *Store) Remove(e world.Entity, c core.ComponentID) error {
	s.structural()
	a, ok := s.ark(e)
	if !ok {
		return core.Codef(core.CodeNotFound, "remove component %d: entity handle %d/%d is not alive", c, e.Index(), e.Generation())
	}
	sl := s.slot(c)
	if sl == nil || !s.w.Unsafe().Has(a, sl.id) {
		return core.Codef(core.CodeNotFound, "remove: entity has no component %d", c)
	}
	s.w.Unsafe().Remove(a, sl.id)
	if c == world.TransformComponentID {
		if s.hier.gx.Has(a) {
			s.hier.gx.Remove(a)
		}
		s.hier.forget(a)
	}
	if hierarchyComponent(c) {
		s.hier.dirty = true
	}
	return nil
}

// Has implements world.Store.
func (s *Store) Has(e world.Entity, c core.ComponentID) bool {
	a, ok := s.ark(e)
	if !ok {
		return false
	}
	sl := s.slot(c)
	return sl != nil && s.w.Unsafe().Has(a, sl.id)
}

// Get implements world.Store. It does not allocate.
func (s *Store) Get(e world.Entity, c core.ComponentID) any {
	a, ok := s.ark(e)
	if !ok {
		return nil
	}
	sl := s.slot(c)
	if sl == nil || !s.w.Unsafe().Has(a, sl.id) {
		return nil
	}
	return s.box(sl, a)
}

// box returns a pointer to a's component of slot sl as a *T in an any.
func (s *Store) box(sl *slot, a ecs.Entity) any {
	return reflect.NewAt(sl.typ, s.w.Unsafe().Get(a, sl.id)).Interface()
}

// Each implements world.Store. It allocates nothing beyond what fn does.
func (s *Store) Each(with []core.ComponentID, fn func(world.Entity) bool) {
	s.scratch = s.scratch[:0]
	for _, c := range with {
		sl := s.slot(c)
		if sl == nil {
			return // no entity has an unknown component
		}
		s.scratch = append(s.scratch, sl.id)
	}
	q := ecs.NewUnsafeFilter(s.w, s.scratch...).Query()
	open := true
	defer func() {
		if open {
			q.Close()
		}
	}()
	for q.Next() {
		if !fn(handle(q.Entity())) {
			q.Close()
			open = false
			return
		}
	}
	open = false // a query that ran to the end closed itself
}

// SpawnCounter implements world.Store.
func (s *Store) SpawnCounter() uint64 { return s.spawns }

// SetSpawnCounter implements world.Store.
func (s *Store) SetSpawnCounter(n uint64) { s.spawns = n }

// HierarchyChanged implements world.Store.
func (s *Store) HierarchyChanged() { s.hier.dirty, s.changes = true, s.changes+1 }

// Changes implements world.Store.
func (s *Store) Changes() uint64 { return s.changes }

// Touch implements world.Store.
func (s *Store) Touch() { s.changes++ }

// Previous implements world.Store. It does not allocate.
func (s *Store) Previous(e world.Entity) (world.GlobalTransform, bool) {
	a, ok := s.ark(e)
	if !ok {
		return world.GlobalTransform{}, false
	}
	return s.hier.previous(a)
}

// Teleport implements world.Store. It does not allocate.
func (s *Store) Teleport(e world.Entity) error {
	a, ok := s.ark(e)
	if !ok {
		return core.Codef(core.CodeNotFound, "teleport: entity handle %d/%d is not alive", e.Index(), e.Generation())
	}
	// A state that is not this entity's is fresh already: its next
	// propagate skips the blend anyway.
	if i := int(a.ID()); i < len(s.hier.interp) && s.hier.interp[i].e == a {
		s.hier.interp[i].teleport = true
	}
	s.changes++
	return nil
}

// Propagate implements world.Store.
func (s *Store) Propagate() { s.hier.propagate(s) }

// propagateEdit is the per-frame propagation of an edit world. An editor
// keeps documents open that nothing touches for many frames, and a full
// pass over a large scene costs a millisecond each. It is skipped while
// Changes has not grown since a Propagate that found every global
// transform already current: that pass also settled the previous poses.
// A transform written through a pointer from Get without Touch is then
// seen at the next counted change; explicit Propagate calls and play
// worlds still find it at once.
func (s *Store) propagateEdit() {
	if s.settled && s.settledAt == s.changes && !s.hier.dirty {
		return
	}
	before := s.changes
	s.Propagate()
	s.settled, s.settledAt = s.changes == before, s.changes
}

// Depth implements world.Store.
func (s *Store) Depth(e world.Entity) (int, bool) {
	a, ok := s.ark(e)
	if !ok || !s.hier.xf.Has(a) {
		return 0, false
	}
	s.hier.rebuild(s)
	i, ok := s.hier.pos[s.ids.Get(a).id]
	if !ok {
		return 0, false
	}
	return int(s.hier.nodes[i].depth), true
}

// Cycles returns the number of entities found in parent cycles at the last
// hierarchy rebuild; they are treated as roots.
func (s *Store) Cycles() int { return s.hier.cycles }

// ReadField implements core.CommandTarget.
func (s *Store) ReadField(ref core.FieldRef) (core.Value, error) {
	p, ct, err := s.field(ref)
	if err != nil {
		return core.Value{}, err
	}
	v, ok := ct.GetField(p, ref.Field)
	if !ok {
		return core.Value{}, core.Codef(core.CodeNotFound, "component %q has no field %d", ct.Name(), ref.Field)
	}
	return v, nil
}

// WriteField implements core.CommandTarget.
func (s *Store) WriteField(ref core.FieldRef, v core.Value) error {
	p, ct, err := s.field(ref)
	if err != nil {
		return err
	}
	if err := ct.SetField(p, ref.Field, v); err != nil {
		return err
	}
	s.changes++
	if ref.Component == world.ParentComponentID {
		s.hier.dirty = true
	}
	return nil
}

func (s *Store) field(ref core.FieldRef) (any, *world.ComponentType, error) {
	a, ok := s.index[ref.Entity]
	if !ok {
		return nil, nil, core.Codef(core.CodeNotFound, "no entity %s", ref.Entity)
	}
	sl := s.slot(ref.Component)
	if sl == nil {
		return nil, nil, core.Codef(core.CodeNotFound, "component %d is not registered", ref.Component)
	}
	if !s.w.Unsafe().Has(a, sl.id) {
		return nil, nil, core.Codef(core.CodeNotFound, "entity %s has no component %q", ref.Entity, sl.ct.Name())
	}
	return s.box(sl, a), sl.ct, nil
}

// ReferenceKind resolves entities from the live store at both command
// submission and apply. Asset types come from the current project index.
func (s *Store) ReferenceKind(id uuid.UUID) string {
	if _, found := s.index[id]; found {
		return "entity"
	}
	return s.types.AssetKind(id)
}

// EntityRevision implements core.CommandTarget.
func (s *Store) EntityRevision(id uuid.UUID) (uint64, error) {
	a, ok := s.index[id]
	if !ok {
		return 0, core.Codef(core.CodeNotFound, "no entity %s", id)
	}
	return s.revs.Get(a).rev, nil
}

// SetEntityRevision implements core.CommandTarget.
func (s *Store) SetEntityRevision(id uuid.UUID, rev uint64) error {
	a, ok := s.index[id]
	if !ok {
		return core.Codef(core.CodeNotFound, "no entity %s", id)
	}
	s.revs.Get(a).rev = rev
	return nil
}

// hierarchyComponent reports whether adding or removing c changes the
// hierarchy's structure.
func hierarchyComponent(c core.ComponentID) bool {
	return c == world.TransformComponentID || c == world.ParentComponentID || c == world.GlobalTransformComponentID
}

// hierarchy is the flat, depth-sorted list transform propagation sweeps
// (blueprint §7): rebuilt only when the hierarchy changes structurally, so
// the per-tick pass is one linear sweep with parents before children.
type hierarchy struct {
	xf  *ecs.Map[world.Transform]
	par *ecs.Map[world.Parent]
	gx  *ecs.Map[world.GlobalTransform]

	dirty  bool
	nodes  []node              // stable-ID order: built first
	pos    map[uuid.UUID]int32 // stable ID -> index in nodes
	sweep  []sweepNode         // depth order
	perm   []int32
	state  []uint8
	stack  []int32
	global []world.GlobalTransform // per sweep node
	cycles int

	// Render interpolation (blueprint §3): each entity's pose at the last
	// two propagates, indexed by Ark entity ID. skip is per sweep node,
	// for the propagate in progress: true where the blend is skipped, so
	// children inherit it.
	interp []interpState
	skip   []bool
}

// interpState is one entity's interpolation state. e names the entity it
// belongs to: a state whose e is another entity (a reused Ark ID) or the
// zero entity is fresh.
type interpState struct {
	e, parent  ecs.Entity // parent: the resolved parent at the last propagate
	prev, curr world.GlobalTransform
	teleport   bool
}

type node struct {
	e      ecs.Entity
	parent int32 // index in nodes, -1 for a root
	depth  int32
}

type sweepNode struct {
	e      ecs.Entity
	parent int32 // index in sweep, -1 for a root
	hasG   bool
}

func (h *hierarchy) init(w *ecs.World) {
	h.xf = ecs.NewMap[world.Transform](w)
	h.par = ecs.NewMap[world.Parent](w)
	h.gx = ecs.NewMap[world.GlobalTransform](w)
	h.pos = map[uuid.UUID]int32{}
	h.dirty = true
}

// rebuild rebuilds the depth-sorted list if the hierarchy changed. Entities
// are taken in stable-ID order and sorted by (depth, stable ID), so the
// result does not depend on storage order.
func (h *hierarchy) rebuild(s *Store) {
	if !h.dirty {
		return
	}
	h.dirty = false
	h.nodes = h.nodes[:0]
	clear(h.pos)
	for _, en := range s.sorted {
		if h.xf.Has(en.e) {
			h.pos[en.id] = int32(len(h.nodes))
			h.nodes = append(h.nodes, node{e: en.e, parent: -1, depth: -1})
		}
	}
	for i := range h.nodes {
		n := &h.nodes[i]
		if h.par.Has(n.e) {
			if p, ok := h.pos[h.par.Get(n.e).Entity]; ok && p != int32(i) {
				n.parent = p
			}
		}
	}
	// Depths, with cycle detection: 0 unvisited, 1 on the current walk,
	// 2 done.
	const (
		unvisited = iota
		walking
		done
	)
	h.state = slices.Grow(h.state[:0], len(h.nodes))[:len(h.nodes)]
	clear(h.state)
	h.cycles = 0
	for i := range h.nodes {
		h.stack = h.stack[:0]
		j := int32(i)
		for j >= 0 && h.state[j] == unvisited {
			h.state[j] = walking
			h.stack = append(h.stack, j)
			j = h.nodes[j].parent
		}
		if j >= 0 && h.state[j] == walking {
			// A cycle through j: every node of it becomes a root.
			for k := len(h.stack) - 1; k >= 0; k-- {
				c := h.stack[k]
				h.nodes[c].parent, h.nodes[c].depth = -1, 0
				h.state[c] = done
				h.cycles++
				if c == j {
					h.stack = h.stack[:k]
					break
				}
			}
		}
		for k := len(h.stack) - 1; k >= 0; k-- {
			c := h.stack[k]
			if p := h.nodes[c].parent; p >= 0 {
				h.nodes[c].depth = h.nodes[p].depth + 1
			} else {
				h.nodes[c].depth = 0
			}
			h.state[c] = done
		}
	}
	h.perm = slices.Grow(h.perm[:0], len(h.nodes))[:len(h.nodes)]
	for i := range h.perm {
		h.perm[i] = int32(i)
	}
	slices.SortFunc(h.perm, func(a, b int32) int {
		return cmp.Or(cmp.Compare(h.nodes[a].depth, h.nodes[b].depth), cmp.Compare(a, b))
	})
	// at[i] is node i's place in the sweep; reuse state's backing store
	// would be too clever, so reuse stack.
	h.stack = slices.Grow(h.stack[:0], len(h.nodes))[:len(h.nodes)]
	for k, i := range h.perm {
		h.stack[i] = int32(k)
	}
	h.sweep = h.sweep[:0]
	for _, i := range h.perm {
		n := &h.nodes[i]
		p := int32(-1)
		if n.parent >= 0 {
			p = h.stack[n.parent]
		}
		h.sweep = append(h.sweep, sweepNode{e: n.e, parent: p, hasG: h.gx.Has(n.e)})
	}
	h.global = slices.Grow(h.global[:0], len(h.sweep))[:len(h.sweep)]
	h.skip = slices.Grow(h.skip[:0], len(h.sweep))[:len(h.sweep)]
	if n := len(s.handles); len(h.interp) < n {
		h.interp = append(h.interp, make([]interpState, n-len(h.interp))...)
	}
}

// propagate recomputes every GlobalTransform: one linear sweep in depth
// order. It also keeps each entity's pose from before the sweep as its
// previous one, or,
// where the blend is skipped, its new pose: for an entity seen for the
// first time, one whose resolved parent changed, one teleported, and the
// children of any of those. It allocates nothing once the lists have
// grown. Every entity in
// the sweep is alive: destroying one marks the hierarchy dirty, so the
// unchecked Ark accessors are safe here (archetype moves do not change an
// Ark entity).
func (h *hierarchy) propagate(s *Store) {
	h.rebuild(s)
	for k := range h.sweep {
		n := &h.sweep[k]
		l := h.xf.GetUnchecked(n.e)
		var g world.GlobalTransform
		if n.parent < 0 {
			g = world.GlobalTransform{Position: l.Position, Rotation: l.Rotation, Scale: l.Scale}
		} else {
			g = compose(&h.global[n.parent], l)
		}
		h.global[k] = g
		// The previous pose is the one drawn at the end of the last tick:
		// the GlobalTransform as this propagate finds it, which includes a
		// system's direct writes after the last propagate.
		st := &h.interp[n.e.ID()]
		last := st.curr
		if n.hasG {
			gp := h.gx.GetUnchecked(n.e)
			last, *gp = *gp, g
			if last != g {
				s.changes++ // a transform written through a pointer shows here
			}
		}
		var pe ecs.Entity
		if n.parent >= 0 {
			pe = h.sweep[n.parent].e
		}
		skip := st.e != n.e || st.parent != pe || st.teleport || (n.parent >= 0 && h.skip[n.parent])
		if skip {
			st.prev = g
		} else {
			st.prev = last
		}
		st.e, st.parent, st.curr, st.teleport = n.e, pe, g, false
		h.skip[k] = skip
	}
}

// previous returns a's previous pose; see [Store.Previous].
func (h *hierarchy) previous(a ecs.Entity) (world.GlobalTransform, bool) {
	if i := int(a.ID()); i < len(h.interp) && h.interp[i].e == a {
		return h.interp[i].prev, true
	}
	return world.GlobalTransform{}, false
}

// forget makes a's state fresh: its transform was removed, so a transform
// added later does not blend from the old pose.
func (h *hierarchy) forget(a ecs.Entity) {
	if i := int(a.ID()); i < len(h.interp) {
		h.interp[i] = interpState{}
	}
}

// compose places a local transform under a parent's global one:
// translation, rotation and scale compose separately. Under a parent that
// is both rotated and non-uniformly scaled the true result has shear,
// which this form cannot hold (blueprint §15.7, shear_residual). Every
// product is rounded to float32 explicitly (convention D2).
func compose(p *world.GlobalTransform, l *world.Transform) world.GlobalTransform {
	v := mgl32.Vec3{
		float32(p.Scale[0] * l.Position[0]),
		float32(p.Scale[1] * l.Position[1]),
		float32(p.Scale[2] * l.Position[2]),
	}
	return world.GlobalTransform{
		Position: p.Position.Add(rotate(p.Rotation, v)),
		Rotation: mulQuat(p.Rotation, l.Rotation),
		Scale: mgl32.Vec3{
			float32(p.Scale[0] * l.Scale[0]),
			float32(p.Scale[1] * l.Scale[1]),
			float32(p.Scale[2] * l.Scale[2]),
		},
	}
}

// rotate rotates v by the unit quaternion q: v + w*t + cross(q.v, t) with
// t = 2*cross(q.v, v).
func rotate(q mgl32.Quat, v mgl32.Vec3) mgl32.Vec3 {
	t := cross(q.V, v)
	t = mgl32.Vec3{float32(2 * t[0]), float32(2 * t[1]), float32(2 * t[2])}
	c := cross(q.V, t)
	return mgl32.Vec3{
		float32(v[0] + float32(q.W*t[0]) + c[0]),
		float32(v[1] + float32(q.W*t[1]) + c[1]),
		float32(v[2] + float32(q.W*t[2]) + c[2]),
	}
}

func cross(a, b mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{
		float32(float32(a[1]*b[2]) - float32(a[2]*b[1])),
		float32(float32(a[2]*b[0]) - float32(a[0]*b[2])),
		float32(float32(a[0]*b[1]) - float32(a[1]*b[0])),
	}
}

// mulQuat returns the Hamilton product a*b.
func mulQuat(a, b mgl32.Quat) mgl32.Quat {
	return mgl32.Quat{
		W: float32(float32(a.W*b.W) - float32(a.V[0]*b.V[0]) - float32(a.V[1]*b.V[1]) - float32(a.V[2]*b.V[2])),
		V: mgl32.Vec3{
			float32(float32(a.W*b.V[0]) + float32(a.V[0]*b.W) + float32(a.V[1]*b.V[2]) - float32(a.V[2]*b.V[1])),
			float32(float32(a.W*b.V[1]) - float32(a.V[0]*b.V[2]) + float32(a.V[1]*b.W) + float32(a.V[2]*b.V[0])),
			float32(float32(a.W*b.V[2]) + float32(a.V[0]*b.V[1]) - float32(a.V[1]*b.V[0]) + float32(a.V[2]*b.W)),
		},
	}
}
