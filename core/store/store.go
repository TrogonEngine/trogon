package store

import (
	"cmp"
	"math"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/mlange-42/ark/ecs"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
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
	acc slotAccess   // for Get and views; see Resolve
}

// slotTable is every slot, in the order of the store's types once synced.
type slotTable struct {
	colliders *ecs.Filter3[physics.Collider, world.GlobalTransform, stableID]
	slots     []slot
	index     [256]int16 // by Ark ID: the index in slots, -1 for a type not in it
}

// Store.Get validates the handle before resolving a potentially new slot.
// Views resolve their slot once and validate each handle in Get.
type slotAccess interface {
	world.Accessor
	getLive(ecs.Entity) any
}

// access is one component type resolved for a view: world.Accessor.
type access struct {
	s   *Store
	id  ecs.ID
	typ reflect.Type
}

// Scene queries read these columns in bulk. A typed Ark map checks for
// presence and gets the pointer in one lookup without reflection.
type column[T any] struct {
	s    *Store
	data *ecs.Map[T]
}

func (c *column[T]) Get(e world.Entity) any {
	if a, ok := c.s.ark(e); ok {
		return c.getLive(a)
	}
	return nil
}

func (c *column[T]) getLive(a ecs.Entity) any {
	if p := c.data.GetUnchecked(a); p != nil {
		return p
	}
	return nil
}

func (c *column[T]) Has(e world.Entity) bool {
	a, ok := c.s.ark(e)
	return ok && c.data.HasUnchecked(a)
}

func (s *Store) accessor(sl *slot) slotAccess {
	switch sl.typ {
	case reflect.TypeFor[world.Transform]():
		return &column[world.Transform]{s, s.hier.xf}
	case reflect.TypeFor[world.Parent]():
		return &column[world.Parent]{s, s.hier.par}
	case reflect.TypeFor[world.GlobalTransform]():
		return &column[world.GlobalTransform]{s, s.hier.gx}
	case reflect.TypeFor[world.Name]():
		return &column[world.Name]{s, ecs.NewMap[world.Name](s.w)}
	default:
		return &access{s: s, id: sl.id, typ: sl.typ}
	}
}

// Get implements world.Accessor. It does not allocate.
func (c *access) Get(e world.Entity) any {
	a, ok := c.s.ark(e)
	if !ok {
		return nil
	}
	return c.getLive(a)
}

func (c *access) getLive(a ecs.Entity) any {
	u := c.s.w.Unsafe()
	if !u.HasUnchecked(a, c.id) {
		return nil
	}
	return reflect.NewAt(c.typ, u.GetUnchecked(a, c.id)).Interface()
}

// Has implements world.Accessor.
func (c *access) Has(e world.Entity) bool {
	a, ok := c.s.ark(e)
	return ok && c.s.w.Unsafe().HasUnchecked(a, c.id)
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
// Get and resolved views read names, parent links and transforms through
// typed ecs.Maps. For dynamic components, Ark's Unsafe API supplies a
// pointer that reflect.NewAt boxes as a *T without copying or allocating.
// Views resolve their component type once (world.Resolver).
//
// Like every world.Store it is used on the goroutine that drives the App,
// with one exception: systems that the scheduler runs at the same time
// (core.App.SetSystemWorkers) may read it, and write components the
// others do not touch, at once. They make no structural change (a system
// that does runs alone), so what a reader can change lazily is
// synchronized: the slot list, the settling of the stable-ID order and the
// change counter. Ark's queries lock the world with its concurrency-safe
// lock.
type Store struct {
	types *world.Types
	w     *ecs.World
	base  *ecs.Map2[stableID, revision]
	ids   *ecs.Map[stableID]
	revs  *ecs.Map[revision]

	// slots is in ascending component ID. A sync replaces the table and
	// never changes one in place, so a reader needs no lock.
	slots  atomic.Pointer[slotTable]
	slotMu sync.Mutex // serializes syncs
	// scratch holds the Ark IDs of a query while it is made (see query).
	scratch   []ecs.ID
	scratchMu sync.Mutex
	index     map[uuid.UUID]ecs.Entity
	// sorted is every entity in ascending stable-ID order, once settled.
	// Spawns and destroys usually only record what changed. The next read
	// of the order (Len, At, a hierarchy rebuild) settles it in one pass, so
	// a tick of churn costs O(n + k log k) instead of a memmove of the
	// whole list per change. Between settles, sorted may hold holes (the
	// zero entity, for destroyed entries) and added the spawns that did
	// not sort after its end, in spawn order.
	sorted []entry
	added  []entry
	holes  int
	// unsettled is set while holes or added is not empty. A settle runs
	// under settleMu, so readers on several goroutines can ask for it.
	unsettled      atomic.Bool
	settleMu       sync.Mutex
	handles        []ecs.Entity // current Ark entity by Ark ID, to check handles
	spawns         uint64
	changes        atomic.Uint64 // see Changes
	lastStructural uint64        // revision of the latest entity or component membership change
	journal        *transformJournal
	// settled is true while the store is unchanged since a Propagate that
	// itself found nothing to change, as of settledAt; see propagateEdit.
	settled   bool
	settledAt uint64

	hier hierarchy
}

// NewStore returns an empty store for the component types in types. Types
// added to types later are picked up when first used.
func NewStore(types *world.Types) *Store {
	// Ark reserves this many rows in every distinct archetype, including
	// temporary ones used while constructing an entity. Grow hot columns
	// on demand. Keep the default relation capacity.
	w := ecs.NewWorld(64, 128)
	s := &Store{
		types: types,
		w:     w,
		base:  ecs.NewMap2[stableID, revision](w),
		ids:   ecs.NewMap[stableID](w),
		revs:  ecs.NewMap[revision](w),
		index: map[uuid.UUID]ecs.Entity{},
	}
	s.syncSlots()
	return s
}

// syncSlots registers every type of s.types with Ark that is not yet
// registered.
func (s *Store) syncSlots() {
	s.slotMu.Lock()
	defer s.slotMu.Unlock()
	slots := s.loadSlots()
	if s.slots.Load() != nil && len(slots) == s.types.Len() {
		return
	}
	slots = slices.Clone(slots)
	for i := range s.types.Len() {
		ct := s.types.At(i)
		j, found := slices.BinarySearchFunc(slots, ct.ID(), func(sl slot, id core.ComponentID) int { return cmp.Compare(sl.ct.ID(), id) })
		if found {
			continue
		}
		sl := slot{ct: ct, id: ecs.TypeID(s.w, ct.GoType()), typ: ct.GoType()}
		slots = slices.Insert(slots, j, sl)
	}
	// Register the supplied types first to preserve Ark's component order.
	// Scene accessors then share the hierarchy's typed column maps.
	if s.slots.Load() == nil {
		s.hier.init(s.w)
	}
	t := &slotTable{slots: slots}
	hasCollider, hasGlobal := false, false
	for i := range t.index {
		t.index[i] = -1
	}
	for j := range slots {
		if slots[j].acc == nil {
			slots[j].acc = s.accessor(&slots[j])
		}
		t.index[slots[j].id.Index()] = int16(j)
		switch slots[j].ct.ID() {
		case physics.ColliderComponentID:
			hasCollider = slots[j].typ == reflect.TypeFor[physics.Collider]()
		case world.GlobalTransformComponentID:
			hasGlobal = slots[j].typ == reflect.TypeFor[world.GlobalTransform]()
		}
	}
	if hasCollider && hasGlobal {
		t.colliders = ecs.NewFilter3[physics.Collider, world.GlobalTransform, stableID](s.w)
	}
	s.slots.Store(t)
}

// loadSlots returns the current slot list.
func (s *Store) loadSlots() []slot {
	if t := s.slots.Load(); t != nil {
		return t.slots
	}
	return nil
}

// Resolve implements world.Resolver.
func (s *Store) Resolve(c core.ComponentID) world.Accessor {
	if sl := s.slot(c); sl != nil {
		return sl.acc
	}
	return nil
}

// slot returns the slot of a component ID, or nil for an unknown one. It
// does not allocate once the type is registered.
func (s *Store) slot(c core.ComponentID) *slot {
	for range 2 {
		slots := s.loadSlots()
		// The built-in world IDs start at one and are usually contiguous.
		// A partial or extended registry still uses the ordered lookup.
		if c > 0 && c <= core.ComponentID(len(slots)) && slots[c-1].ct.ID() == c {
			return &slots[c-1]
		}
		// Not slices.BinarySearchFunc, which copies a slot a step.
		lo, hi := 0, len(slots)
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			if slots[mid].ct.ID() < c {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		if lo < len(slots) && slots[lo].ct.ID() == c {
			return &slots[lo]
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
	s.lastStructural = s.changes.Add(1)
	if s.w.IsLocked() {
		panic("world: structural change (spawn, destroy, add or remove a component) during iteration; queue it in a world.CommandBuffer")
	}
}

// StructureChangedSince implements world.StructuralChanges. Only exclusive
// structural operations update lastStructural, never concurrent field writes.
func (s *Store) StructureChangedSince(since uint64) bool {
	return since < s.lastStructural || since > s.changes.Load()
}

// ReserveEntities pre-sizes the lookup and ordering buffers of a fresh
// store for a validated load. Leave existing worlds and their storage
// untouched. A hint is never a limit on subsequent spawns.
func (s *Store) ReserveEntities(n int) {
	if n < 1 || n > world.MaxEntities || len(s.handles) != 0 || cap(s.sorted) >= n {
		return
	}
	s.index = make(map[uuid.UUID]ecs.Entity, n)
	s.sorted = make([]entry, 0, n)
	// Ark starts IDs after two reserved entities. Spawn still handles
	// any ID beyond this initial capacity.
	s.handles = make([]ecs.Entity, 0, n+2)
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
	if n := len(s.sorted); len(s.added) == 0 && (n == 0 || lessID(&s.sorted[n-1].id, &id)) {
		// Increasing IDs can keep appending without an ordered read.
		// Reclaim holes before growing, but only if enough accumulated
		// to amortize the scan over the destroys that made them.
		if n == cap(s.sorted) && s.holes > n/4 {
			s.settle()
		}
		s.sorted = append(s.sorted, entry{id: id, e: a}) // in order: no settle needed
	} else {
		if len(s.added) >= max(64, len(s.sorted)) {
			s.settle() // bound the pending list; amortized O(log k) a spawn
		}
		s.added = append(s.added, entry{id: id, e: a})
		s.unsettled.Store(true)
	}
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
	// An entry in sorted becomes a hole (the last is dropped at once); one
	// in added is dropped at the settle, which keeps only live entities.
	if i, found := slices.BinarySearchFunc(s.sorted, id, func(en entry, id uuid.UUID) int { return en.id.Compare(id) }); found && s.sorted[i].e == a {
		if i == len(s.sorted)-1 {
			s.sorted = s.sorted[:i]
		} else {
			s.sorted[i].e = ecs.Entity{}
			s.holes++
			s.unsettled.Store(true)
		}
	}
	if s.hier.xf.Has(a) {
		s.hier.remove(a)
		s.hier.scan = true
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
func (s *Store) Len() int {
	s.settle()
	return len(s.sorted)
}

// At implements world.Store.
func (s *Store) At(i int) world.Entity {
	s.settle()
	return handle(s.sorted[i].e)
}

// List implements world.Lister. It does not allocate once every type is
// registered with Ark.
func (s *Store) List(i int) (world.Entity, uuid.UUID, world.TypeSet) {
	s.settle()
	t := s.slots.Load()
	if len(t.slots) != s.types.Len() {
		s.syncSlots() // the slots must be in the order of the types
		t = s.slots.Load()
	}
	en := s.sorted[i]
	var has world.TypeSet
	ids := s.w.Unsafe().IDs(en.e)
	for k := range ids.Len() {
		if j := t.index[ids.Get(k).Index()]; j >= 0 {
			has.Add(int(j))
		}
	}
	return handle(en.e), en.id, has
}

// settle brings sorted up to date with the spawns and destroys since the
// last settle: it closes the holes, sorts the live new entries and merges
// them in. It allocates only when sorted grows. Systems running at the
// same time may all call it; one settles and the others wait for it.
func (s *Store) settle() {
	if !s.unsettled.Load() {
		return
	}
	s.settleMu.Lock()
	defer s.settleMu.Unlock()
	if !s.unsettled.Load() {
		return
	}
	s.settleLocked()
	s.unsettled.Store(false)
}

// settleLocked is settle's work, under settleMu.
func (s *Store) settleLocked() {
	if s.holes > 0 {
		k := 0
		for _, en := range s.sorted {
			if en.e != (ecs.Entity{}) {
				s.sorted[k] = en
				k++
			}
		}
		s.sorted = s.sorted[:k]
		s.holes = 0
	}
	if len(s.added) == 0 {
		return
	}
	// Spawned and destroyed since the last settle: not alive any more.
	add := s.added[:0]
	for _, en := range s.added {
		if s.w.Alive(en.e) {
			add = append(add, en)
		}
	}
	s.added = s.added[:0]
	sortEntries(add)
	// Merge from the back, in place: stable IDs are unique among the living.
	i, j := len(s.sorted)-1, len(add)-1
	s.sorted = slices.Grow(s.sorted, len(add))[:len(s.sorted)+len(add)]
	for k := len(s.sorted) - 1; j >= 0; k-- {
		if i >= 0 && lessID(&add[j].id, &s.sorted[i].id) {
			s.sorted[k] = s.sorted[i]
			i--
		} else {
			s.sorted[k] = add[j]
			j--
		}
	}
}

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
	if u.HasUnchecked(a, sl.id) {
		return nil, core.Codef(core.CodeConflict, "add: entity %s already has component %q", s.ids.Get(a).id, sl.ct.Name())
	}
	// Add the local and derived poses in one archetype transition.
	// An explicitly supplied global pose must keep its existing value.
	if c == world.TransformComponentID && !s.hier.gx.HasUnchecked(a) {
		u.Add(a, sl.id, s.hier.globalID)
		*s.hier.gx.GetUnchecked(a) = world.IdentityGlobal()
	} else {
		u.Add(a, sl.id)
	}
	p := s.box(sl, a)
	sl.ct.Init(p)
	switch c {
	case world.TransformComponentID:
		s.hier.insert(s, a)
	case world.ParentComponentID:
		s.hier.reparent(s, a)
	case world.GlobalTransformComponentID:
		s.hier.globalChanged(a)
	}
	if hierarchyComponent(c) {
		s.hier.scan = true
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
	if sl == nil || !s.w.Unsafe().HasUnchecked(a, sl.id) {
		return core.Codef(core.CodeNotFound, "remove: entity has no component %d", c)
	}
	if c == world.TransformComponentID && s.hier.gx.HasUnchecked(a) {
		s.w.Unsafe().Remove(a, sl.id, s.hier.globalID)
	} else {
		s.w.Unsafe().Remove(a, sl.id)
	}
	switch c {
	case world.TransformComponentID:
		s.hier.remove(a)
		s.hier.forget(a)
	case world.ParentComponentID:
		s.hier.reparent(s, a)
	case world.GlobalTransformComponentID:
		s.hier.globalChanged(a)
	}
	if hierarchyComponent(c) {
		s.hier.scan = true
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
	return sl != nil && s.w.Unsafe().HasUnchecked(a, sl.id)
}

// Get implements world.Store. It does not allocate.
func (s *Store) Get(e world.Entity, c core.ComponentID) any {
	a, ok := s.ark(e)
	if !ok {
		return nil
	}
	if sl := s.slot(c); sl != nil {
		return sl.acc.getLive(a)
	}
	return nil
}

// box returns a pointer to a's component of slot sl as a *T in an any. a
// is alive and has it.
func (s *Store) box(sl *slot, a ecs.Entity) any {
	return reflect.NewAt(sl.typ, s.w.Unsafe().GetUnchecked(a, sl.id)).Interface()
}

// Each implements world.Store. It allocates nothing beyond what fn does.
// Systems running at the same time may call it.
func (s *Store) Each(with []core.ComponentID, fn func(world.Entity) bool) {
	q, ok := s.query(with)
	if !ok {
		return // no entity has an unknown component
	}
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

// EachGlobal implements world.GlobalRows. The locked query guarantees live
// entities with a pose. Resolve the two dynamic types once per scan.
func (s *Store) EachGlobal(required, optional core.ComponentID, visit func(world.Entity, uuid.UUID, *world.GlobalTransform, any, any) bool) {
	// Resolve optional types before locking Ark, including late registrations.
	extra := s.slot(optional)
	if required == physics.ColliderComponentID {
		if f := s.slots.Load().colliders; f != nil {
			s.eachCollider(f, extra, visit)
			return
		}
	}
	q, ok := s.query([]core.ComponentID{required, world.GlobalTransformComponentID})
	if !ok {
		return
	}
	open := true
	defer func() {
		if open {
			q.Close()
		}
	}()
	col := s.slot(required)
	for q.Next() {
		a := q.Entity()
		var opt any
		if extra != nil && q.Has(extra.id) {
			opt = reflect.NewAt(extra.typ, q.Get(extra.id)).Interface()
		}
		component := reflect.NewAt(col.typ, q.Get(col.id)).Interface()
		if !visit(handle(a), s.ids.GetUnchecked(a).id, s.hier.gx.GetUnchecked(a), component, opt) {
			return
		}
	}
	open = false // Ark closes a fully consumed query.
}

// Every entity has a stableID, so adding it as the third column preserves
// the collider query's order. Only the optional plugin component needs
// dynamic boxing, and its presence is uniform within an archetype.
func (s *Store) eachCollider(f *ecs.Filter3[physics.Collider, world.GlobalTransform, stableID], extra *slot, visit func(world.Entity, uuid.UUID, *world.GlobalTransform, any, any) bool) {
	// Creating a query can refresh the shared filter's archetype metadata.
	q := func() ecs.Query3[physics.Collider, world.GlobalTransform, stableID] {
		s.scratchMu.Lock()
		defer s.scratchMu.Unlock()
		return f.Query()
	}()
	open := true
	defer func() {
		if open {
			q.Close()
		}
	}()
	u := s.w.Unsafe()
	for q.NextTable() {
		entities := q.Entities()
		if len(entities) == 0 {
			continue
		}
		cols, globals, ids := q.GetColumns()
		hasExtra := extra != nil && u.HasUnchecked(entities[0], extra.id)
		for i, a := range entities {
			var opt any
			if hasExtra {
				opt = reflect.NewAt(extra.typ, u.GetUnchecked(a, extra.id)).Interface()
			}
			if !visit(handle(a), ids[i].id, &globals[i], &cols[i], opt) {
				return
			}
		}
	}
	open = false
}

// query opens an Ark query for the entities that have every component in
// with, or reports false if one of them is unknown. Ark copies the IDs into
// the filter, so the scratch list is needed only while it is made.
func (s *Store) query(with []core.ComponentID) (ecs.UnsafeQuery, bool) {
	s.scratchMu.Lock()
	defer s.scratchMu.Unlock()
	s.scratch = s.scratch[:0]
	for _, c := range with {
		sl := s.slot(c)
		if sl == nil {
			return ecs.UnsafeQuery{}, false
		}
		s.scratch = append(s.scratch, sl.id)
	}
	return ecs.NewUnsafeFilter(s.w, s.scratch...).Query(), true
}

// SpawnCounter implements world.Store.
func (s *Store) SpawnCounter() uint64 { return s.spawns }

// SetSpawnCounter implements world.Store.
func (s *Store) SetSpawnCounter(n uint64) { s.spawns = n }

// HierarchyChanged implements world.Store.
// The links are checked at the next propagate, which rebuilds the sweep
// only if a node with children changed its parent.
func (s *Store) HierarchyChanged() {
	s.hier.scan = true
	s.changes.Add(1)
}

// Changes implements world.Store.
func (s *Store) Changes() uint64 { return s.changes.Load() }

// Touch implements world.Store. Systems running at the same time may call
// it.
func (s *Store) Touch() { s.changes.Add(1) }

// Previous implements world.Store. It does not allocate.
func (s *Store) Previous(e world.Entity) (world.GlobalTransform, bool) {
	a, ok := s.ark(e)
	if !ok {
		return world.GlobalTransform{}, false
	}
	return s.hier.previous(a)
}

// Place implements world.Store. It does not allocate.
func (s *Store) Place(e world.Entity, at world.GlobalTransform) {
	a, ok := s.ark(e)
	if !ok || !s.hier.gx.Has(a) {
		return
	}
	*s.hier.gx.GetUnchecked(a) = at
	s.markTransform(e)
	if i := int(a.ID()); i < len(s.hier.interp) {
		if st := &s.hier.interp[i]; st.e == a && st.fresh == s.hier.passes {
			st.prev = at
		}
	}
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
		s.hier.mark(a, markGlobal)
	}
	s.changes.Add(1)
	return nil
}

// Propagate implements world.Store.
func (s *Store) Propagate() { s.hier.propagate(s) }

// savedGlobal is one world.global_transform at a checkpoint. Transforms
// can change after the tick's propagate, so it may be out of date there,
// and a system before the next propagate reads it as it is. A checkpoint
// therefore keeps the value; propagating again would give another one.
type savedGlobal struct {
	index int32 // in stable-ID order
	skip  bool  // the next propagate skips the blend
	pose  world.GlobalTransform
}

// appendGlobals appends every world.global_transform to dst, in stable-ID
// order.
func (s *Store) appendGlobals(dst []savedGlobal) []savedGlobal {
	h := &s.hier
	h.update(s) // the parents the next propagate will see
	s.settle()
	for i := range s.sorted {
		a := s.sorted[i].e
		if !h.gx.Has(a) {
			continue
		}
		g := savedGlobal{index: int32(i), pose: *h.gx.GetUnchecked(a)}
		if k := h.find(a); k >= 0 {
			var pe ecs.Entity
			if p := h.sweep[k].parent; p >= 0 {
				pe = h.sweep[p].e
			}
			st := &h.interp[a.ID()]
			g.skip = st.e != a || st.teleport || st.parent != pe
		}
		dst = append(dst, g)
	}
	return dst
}

// restoreGlobals puts back what appendGlobals saved, in a store that has
// been loaded with the same entities.
func (s *Store) restoreGlobals(saved []savedGlobal) error {
	h := &s.hier
	for i := range s.Len() {
		e, a := s.At(i), s.sorted[i].e
		if len(saved) == 0 || int(saved[0].index) != i {
			// Loading adds one to every entity with a transform.
			if h.gx.Has(a) {
				if err := s.Remove(e, world.GlobalTransformComponentID); err != nil {
					return err
				}
			}
			continue
		}
		g := &saved[0]
		saved = saved[1:]
		if !h.gx.Has(a) {
			if _, err := s.Add(e, world.GlobalTransformComponentID); err != nil {
				return err
			}
		}
		*h.gx.Get(a) = g.pose
		if h.find(a) >= 0 { // only an entity with a transform blends
			st := &h.interp[a.ID()]
			st.prev, st.teleport = g.pose, g.skip
			if g.skip {
				h.mark(a, markGlobal)
			}
		}
	}
	s.Touch()
	return nil
}

// propagateEdit is the per-frame propagation of an edit world. An editor
// keeps documents open that nothing touches for many frames, and a full
// pass over a large scene costs a millisecond each. It is skipped while
// Changes has not grown since a Propagate that found every global
// transform already current: that pass also settled the previous poses.
// A transform written through a pointer from Get without Touch is then
// seen at the next counted change; explicit Propagate calls and play
// worlds still find it at once.
func (s *Store) propagateEdit() {
	if s.settled && s.settledAt == s.changes.Load() && !s.hier.dirty {
		return
	}
	before := s.changes.Load()
	s.Propagate()
	now := s.changes.Load()
	s.settled, s.settledAt = now == before, now
}

// Depth implements world.Store.
func (s *Store) Depth(e world.Entity) (int, bool) {
	a, ok := s.ark(e)
	if !ok || !s.hier.xf.Has(a) {
		return 0, false
	}
	s.hier.update(s)
	k := s.hier.find(a)
	if k < 0 {
		return 0, false
	}
	return int(s.hier.sweep[k].depth), true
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
	return s.setField(ref, v, (*world.ComponentType).SetField)
}

// RestoreField implements core.FieldRestorer.
func (s *Store) RestoreField(ref core.FieldRef, v core.Value) error {
	return s.setField(ref, v, (*world.ComponentType).RestoreField)
}

func (s *Store) setField(ref core.FieldRef, v core.Value, set func(*world.ComponentType, any, core.FieldID, core.Value) error) error {
	p, ct, err := s.field(ref)
	if err != nil {
		return err
	}
	if err := set(ct, p, ref.Field, v); err != nil {
		return err
	}
	if ref.Component == world.TransformComponentID {
		s.TouchTransform()
	} else {
		s.Touch()
	}
	if ref.Component == world.ParentComponentID {
		s.hier.reparent(s, s.index[ref.Entity])
		s.hier.scan = true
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
	if !s.w.Unsafe().HasUnchecked(a, sl.id) {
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

// Sweep node flags. The marks say what a node's next propagate must do
// besides what its components show; the out bits are what the propagate
// in progress decided for a node, which its children read.
const (
	// markLocal: compose its pose again (a new node, or a new parent).
	markLocal uint8 = 1 << iota
	// markGlobal: its pose stands, but write it back and update the
	// interpolation state (teleported, a world.global_transform added or
	// removed, or a pose that has not settled yet).
	markGlobal
	// outChanged: its pose changed or it skips the blend, so its
	// children are composed again.
	outChanged
	// outSkip: it skips the blend, so its children do.
	outSkip
)

// hierarchy is the flat list transform propagation sweeps (blueprint §7),
// parents before children: built in (depth, stable ID) order by a rebuild,
// and kept up to date in place for the common structural changes, which
// add, remove or relink a node without children.
//
// Propagate composes only what changed. It keeps, per node, the
// world.transform it last composed and the pose it wrote, and compares
// both components with them, bit for bit: a write through any pointer,
// whenever it was taken, shows there. A node whose transform is the same,
// whose parent's pose is the same and whose world.global_transform holds
// what it wrote would come out the same to the bit, so it is passed over.
//
// The parent links are checked after every structural change and
// HierarchyChanged, when the full rebuild did it before: a world.parent
// written through a pointer is seen at the same propagate as then.
type hierarchy struct {
	xf       *ecs.Map[world.Transform]
	par      *ecs.Map[world.Parent]
	gx       *ecs.Map[world.GlobalTransform]
	globalID ecs.ID
	poses    *ecs.Map2[world.Transform, world.GlobalTransform]

	// dirty means the sweep must be rebuilt before it is used; scan, that
	// the parent links must be checked against the world.parent values.
	dirty, scan bool
	// all makes the next propagate compose every pose (tests).
	all    bool
	at     []int32                 // Ark entity ID -> index in sweep, -1 for none
	sweep  []sweepNode             // parents before children; removed nodes are holes
	flags  []uint8                 // per sweep node
	local  []world.Transform       // indexed by sweep, empty for a flat hierarchy
	global []world.GlobalTransform // per sweep node: what it last composed and wrote
	holes  int
	// orphans counts, for each stable ID a node's world.parent names
	// without finding a node, the nodes that name it: when that entity
	// becomes a node, they become its children.
	orphans map[uuid.UUID]int32
	cycles  int

	// Rebuild scratch.
	nodes               []node // stable-ID order
	perm, counts, stack []int32
	state               []uint8
	oldSweep            []sweepNode
	oldFlags            []uint8
	oldLocal            []world.Transform
	oldGlobal           []world.GlobalTransform

	// Render interpolation (blueprint §3) stores the previous pose by Ark
	// entity ID. The current pose lives in GlobalTransform or, for an
	// entity without that component, in the sweep's global cache.
	interp []interpState
	passes uint64 // counts propagates
}

// interpState is one entity's interpolation state. e names the entity it
// belongs to: a state whose e is another entity (a reused Ark ID) or the
// zero entity is fresh.
type interpState struct {
	e, parent ecs.Entity // parent: the resolved parent at the last propagate
	prev      world.GlobalTransform
	teleport  bool
	fresh     uint64 // the last propagate that skipped the blend, 0 for none
}

// node is a sweep node while a rebuild orders them.
type node struct {
	e            ecs.Entity
	parent, link int32 // index in nodes, -1 for none; see sweepNode
	depth        int32
	old          int32 // index in the old sweep, -1 for a new node
	pid          uuid.UUID
	orphan, hasP bool
}

type sweepNode struct {
	e ecs.Entity // the zero entity for a hole
	// parent is the node it is composed under, -1 for a root; link is the
	// node its world.parent names, -1 for none, which differs from parent
	// in a parent cycle, where every node is a root. Both are sweep
	// indices.
	parent, link int32
	depth        int32
	children     int32 // nodes whose link is this one
	// pid is the stable ID its world.parent named when it was linked, nil
	// for none; orphan means it is counted under pid in orphans.
	pid        uuid.UUID
	orphan     bool
	hasG, hasP bool // component presence, even if Parent names the nil UUID
}

func (h *hierarchy) init(w *ecs.World) {
	h.xf = ecs.NewMap[world.Transform](w)
	h.par = ecs.NewMap[world.Parent](w)
	h.gx = ecs.NewMap[world.GlobalTransform](w)
	h.globalID = ecs.ComponentID[world.GlobalTransform](w)
	h.poses = ecs.NewMap2[world.Transform, world.GlobalTransform](w)
	h.orphans = map[uuid.UUID]int32{}
	h.dirty = true
}

// find returns a's index in sweep, -1 if a is not a node. While the
// hierarchy is dirty, a node added since the last rebuild is not found.
func (h *hierarchy) find(a ecs.Entity) int32 {
	if i := int(a.ID()); i < len(h.at) {
		if k := h.at[i]; k >= 0 && int(k) < len(h.sweep) && h.sweep[k].e == a {
			return k
		}
	}
	return -1
}

// mark marks a's node, if it has one.
func (h *hierarchy) mark(a ecs.Entity, m uint8) {
	if k := h.find(a); k >= 0 {
		h.flags[k] |= m
	}
}

// update brings the sweep up to date: after a structural change it links
// again every node whose world.parent names another stable ID than when
// it was linked, then it rebuilds the sweep if the hierarchy is dirty.
func (h *hierarchy) update(s *Store) {
	if h.scan && !h.dirty {
		end := len(h.sweep) // a relinked node may move past the end
		for k := 0; k < end && !h.dirty; k++ {
			n := &h.sweep[k]
			if !n.hasP {
				continue // roots without a Parent and holes
			}
			a := n.e
			if h.par.GetUnchecked(a).Entity != n.pid {
				h.reparent(s, a)
			}
		}
	}
	h.scan = false
	h.rebuild(s)
}

// Keep interpolation history for existing handles during growth.
func (h *hierarchy) growInterpolation(n int) {
	if len(h.interp) < n {
		h.interp = append(h.interp, make([]interpState, n-len(h.interp))...)
	}
}

// insert adds a, which just got a world.transform, as a node.
func (h *hierarchy) insert(s *Store, a ecs.Entity) {
	if h.dirty {
		return
	}
	if _, named := h.orphans[s.ids.Get(a).id]; named {
		h.dirty = true // nodes already name it: they become its children
		return
	}
	for len(h.at) < len(s.handles) {
		h.at = append(h.at, -1)
	}
	h.growInterpolation(len(s.handles))
	k := int32(len(h.sweep))
	h.sweep = append(h.sweep, sweepNode{e: a, parent: -1, link: -1, hasG: h.gx.Has(a)})
	h.flags = append(h.flags, markLocal)
	if len(h.local) != 0 {
		h.local = append(h.local, world.Transform{})
	}
	h.global = append(h.global, world.GlobalTransform{})
	h.at[a.ID()] = k
	if p := h.par.GetUnchecked(a); p != nil {
		h.sweep[k].hasP = true
		h.link(s, k, p.Entity)
	}
}

// remove removes a's node: its entity is destroyed or lost its
// world.transform.
func (h *hierarchy) remove(a ecs.Entity) {
	if h.dirty {
		return
	}
	k := h.find(a)
	if k < 0 || h.sweep[k].children > 0 {
		h.dirty = true // its children become roots
		return
	}
	h.unlink(k)
	h.bury(k)
	h.at[a.ID()] = -1
	for n := len(h.sweep); n > 0 && h.sweep[n-1].e == (ecs.Entity{}); n-- {
		h.sweep, h.flags, h.global = h.sweep[:n-1], h.flags[:n-1], h.global[:n-1]
		if len(h.local) != 0 {
			h.local = h.local[:n-1]
		}
		h.holes--
	}
	if h.holes > 64 && h.holes*4 > len(h.sweep) {
		h.dirty = true // the rebuild closes the holes
	}
}

// reparent links a's node again if the stable ID its world.parent names
// changed: the component was added, removed or written. What the ID
// resolves to changes only with the structure, which updates the links
// itself.
func (h *hierarchy) reparent(s *Store, a ecs.Entity) {
	if h.dirty {
		return
	}
	k := h.find(a)
	if k < 0 {
		return // not a node: a world.parent without a transform does nothing
	}
	// Add initializes Parent to the nil UUID. Keep the presence bit even
	// when the target is unchanged: the caller may fill it in afterwards.
	p := h.par.GetUnchecked(a)
	h.sweep[k].hasP = p != nil
	var pid uuid.UUID
	if p != nil {
		pid = p.Entity
	}
	if pid == h.sweep[k].pid {
		return
	}
	if h.sweep[k].children > 0 {
		h.dirty = true // depths below it change, and it may close a cycle
		return
	}
	h.unlink(k)
	h.flags[k] |= markLocal
	h.link(s, k, pid)
}

// globalChanged updates a's node after its world.global_transform was
// added or removed.
func (h *hierarchy) globalChanged(a ecs.Entity) {
	if k := h.find(a); k >= 0 {
		h.sweep[k].hasG = h.gx.Has(a)
		h.flags[k] |= markGlobal
	}
}

// link links node k, which has no link and no children, under the node
// its world.parent names, as a rebuild would. A node with no children
// cannot be part of a cycle, so it is a child of that node, moved to the
// end of the sweep if that node comes after it.
func (h *hierarchy) link(s *Store, k int32, pid uuid.UUID) {
	if pid == (uuid.UUID{}) {
		return
	}
	a := h.sweep[k].e
	h.sweep[k].pid = pid
	p := int32(-1)
	if pe, ok := s.index[pid]; ok {
		if pe == a {
			return // a node that names itself is a root
		}
		p = h.find(pe)
	}
	if p < 0 {
		h.orphans[pid]++
		h.sweep[k].orphan = true
		return
	}
	if p > k {
		k = h.move(k)
	}
	// A root uses the cached global pose as its last local pose. Start
	// storing separate locals when the first child is attached.
	if len(h.local) == 0 {
		h.local = slices.Grow(h.local, len(h.sweep))[:len(h.sweep)]
	}
	n := &h.sweep[k]
	n.parent, n.link, n.depth = p, p, h.sweep[p].depth+1
	h.sweep[p].children++
}

// unlink makes node k a root that names no parent.
func (h *hierarchy) unlink(k int32) {
	n := &h.sweep[k]
	if n.link >= 0 {
		h.sweep[n.link].children--
	} else if n.orphan {
		if c := h.orphans[n.pid] - 1; c > 0 {
			h.orphans[n.pid] = c
		} else {
			delete(h.orphans, n.pid)
		}
	}
	n.parent, n.link, n.depth, n.pid, n.orphan = -1, -1, 0, uuid.UUID{}, false
}

// move moves node k, which has no children, to the end of the sweep, and
// returns its new index.
func (h *hierarchy) move(k int32) int32 {
	j := int32(len(h.sweep))
	h.sweep = append(h.sweep, h.sweep[k])
	h.flags = append(h.flags, h.flags[k]|markLocal)
	if len(h.local) != 0 {
		h.local = append(h.local, h.local[k])
	}
	h.global = append(h.global, h.global[k])
	h.at[h.sweep[j].e.ID()] = j
	h.bury(k)
	return j
}

// bury makes node k a hole.
func (h *hierarchy) bury(k int32) {
	h.sweep[k] = sweepNode{parent: -1, link: -1}
	h.flags[k] = 0
	h.holes++
}

// rebuild rebuilds the sweep if the hierarchy is dirty. Entities are taken
// in stable-ID order and sorted by (depth, stable ID), so the result does
// not depend on storage order. A node that was in the old sweep keeps its
// pose and marks; one that is new, or whose parent is another entity now,
// is marked to be composed again.
func (h *hierarchy) rebuild(s *Store) {
	if !h.dirty {
		return
	}
	h.dirty = false
	s.settle()
	h.nodes = h.nodes[:0]
	// On the first large rebuild count actual transforms. Script-only
	// entities should not reserve a node or pose.
	if cap(h.nodes) == 0 && len(s.sorted) > 32 {
		count := 0
		for _, en := range s.sorted {
			if h.xf.Has(en.e) {
				count++
			}
		}
		h.nodes = make([]node, 0, count)
	}
	for _, en := range s.sorted {
		if h.xf.Has(en.e) {
			h.nodes = append(h.nodes, node{e: en.e, parent: -1, link: -1, depth: -1, old: h.find(en.e)})
		}
	}
	// Rebuild knows the final length. Reserve each destination once,
	// keeping the previous sweep available for the interpolation history.
	h.growInterpolation(len(s.handles))
	n := len(h.nodes)
	h.oldSweep, h.sweep = h.sweep, slices.Grow(h.oldSweep[:0], n)[:n]
	h.oldFlags, h.flags = h.flags, slices.Grow(h.oldFlags[:0], n)[:n]
	h.oldGlobal, h.global = h.global, slices.Grow(h.oldGlobal[:0], n)[:n]
	h.at = slices.Grow(h.at[:0], len(s.handles))[:len(s.handles)]
	for i := range h.at {
		h.at[i] = -1
	}
	for i := range h.nodes {
		h.at[h.nodes[i].e.ID()] = int32(i) // node index, until the sweep is built
	}
	// A parent is a node when its stable ID names a live entity with a
	// transform: the index has only live entities, at only this rebuild's
	// nodes.
	clear(h.orphans)
	for i := range h.nodes {
		n := &h.nodes[i]
		parent := h.par.GetUnchecked(n.e)
		if parent == nil {
			continue
		}
		n.hasP = true
		pid := parent.Entity
		n.pid = pid
		if pe, ok := s.index[pid]; ok {
			if p := h.at[pe.ID()]; p >= 0 {
				if p != int32(i) {
					n.parent, n.link = p, p
				}
				continue
			}
		}
		if pid != (uuid.UUID{}) {
			h.orphans[pid]++
			n.orphan = true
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
	// Order by (depth, node index): a counting sort by depth, stable in
	// node index, in linear time.
	h.counts = h.counts[:0]
	for i := range h.nodes {
		d := int(h.nodes[i].depth)
		for d >= len(h.counts) {
			h.counts = append(h.counts, 0)
		}
		h.counts[d]++
	}
	var start int32
	for d, c := range h.counts {
		h.counts[d] = start
		start += c
	}
	h.perm = slices.Grow(h.perm[:0], len(h.nodes))[:len(h.nodes)]
	for i := range h.nodes {
		d := h.nodes[i].depth
		h.perm[h.counts[d]] = int32(i)
		h.counts[d]++
	}
	// Only depths above zero need separate local poses.
	h.oldLocal, h.local = h.local, h.oldLocal[:0]
	if len(h.counts) > 1 {
		h.local = slices.Grow(h.local, n)[:n]
	}
	// stack[i] is node i's place in the sweep.
	h.stack = slices.Grow(h.stack[:0], len(h.nodes))[:len(h.nodes)]
	for k, i := range h.perm {
		h.stack[i] = int32(k)
	}
	for k, i := range h.perm {
		n := &h.nodes[i]
		sn := sweepNode{e: n.e, parent: -1, link: -1, depth: n.depth, pid: n.pid, orphan: n.orphan, hasG: h.gx.HasUnchecked(n.e), hasP: n.hasP}
		var pe ecs.Entity
		if n.parent >= 0 {
			sn.parent, pe = h.stack[n.parent], h.nodes[n.parent].e
		}
		if n.link >= 0 {
			sn.link = h.stack[n.link]
		}
		f, g := markLocal, world.GlobalTransform{}
		if n.old >= 0 {
			o := &h.oldSweep[n.old]
			f, g = h.oldFlags[n.old]&(markLocal|markGlobal), h.oldGlobal[n.old]
			var ope ecs.Entity
			if o.parent >= 0 {
				ope = h.oldSweep[o.parent].e
				if n.parent >= 0 {
					h.local[k] = h.oldLocal[n.old]
				}
			}
			if ope != pe || h.interp[n.e.ID()].e != n.e {
				f |= markLocal // a new parent, or a transform removed and added again
			} else if o.hasG != sn.hasG {
				f |= markGlobal
			}
		}
		h.sweep[k], h.flags[k], h.global[k] = sn, f, g
		h.at[n.e.ID()] = int32(k)
	}
	for k := range h.sweep {
		if l := h.sweep[k].link; l >= 0 {
			h.sweep[l].children++
		}
	}
	h.holes = 0
}

// propagate brings every GlobalTransform up to date: one sweep in parent
// order that composes the nodes whose world.transform differs from the one
// they were last composed from, those marked, and the children of those
// whose pose changed, and writes back a world.global_transform that differs
// from the pose last written. It also keeps each entity's pose from before
// the sweep as its previous one, or, where the blend is skipped, its new
// pose: for an entity seen for the first time, one whose resolved parent
// changed, one teleported, and the children of any of those. A node stays
// marked until its pose has settled: until its world.global_transform and
// both interpolation poses hold the same bits, so a node the sweep passes
// over would come out unchanged. It allocates nothing once the lists have
// grown. Every node in the sweep is alive: destroying one removes it or
// marks the hierarchy dirty, so the unchecked Ark accessors are safe here
// (archetype moves do not change an Ark entity).
func (h *hierarchy) propagate(s *Store) {
	h.update(s)
	h.passes++
	all := h.all
	h.all = false
	var changed uint64
	var composed world.GlobalTransform
	for k := range h.sweep {
		n := &h.sweep[k]
		if n.e == (ecs.Entity{}) {
			continue // a hole: no flags
		}
		f := h.flags[k] &^ (outChanged | outSkip)
		if all || n.parent >= 0 && h.flags[n.parent]&outChanged != 0 {
			f |= markLocal
		}
		l, gp := h.poses.GetUnchecked(n.e)
		// Keep the cache intact until interpolation has read the previous
		// output, including when the GlobalTransform component is absent.
		g := &h.global[k]
		next := g
		globalChanged := false
		if n.parent < 0 {
			// A root's last global pose is also its last local pose.
			// Gaining a parent sets markLocal, refreshing the child cache.
			root := (*world.GlobalTransform)(l)
			if !sameBits(g, root) {
				globalChanged = true
				next = root
				f |= markLocal
			}
		} else if f&markLocal != 0 || !sameLocal(l, &h.local[k]) {
			composed = compose(&h.global[n.parent], l)
			next = &composed
			globalChanged = !sameBits(g, next)
			h.local[k] = *l
			f |= markLocal
		}
		// Marked poses, including those settling after a move, already
		// need the comparison against the live pose below.
		if f == 0 && (gp == nil || sameBits(gp, g)) {
			h.flags[k] = 0
			continue
		}
		// The previous pose is the one drawn at the end of the last tick:
		// the GlobalTransform as this propagate finds it, which includes a
		// system's direct writes after the last propagate.
		st := &h.interp[n.e.ID()]
		last := gp
		if last == nil {
			last = g
		}
		different := *last != *next
		// Compare before overwriting the previous pose. Equal float values
		// may have different zero signs. NaNs count as writes as before.
		settle := different || !sameBits(last, next)
		if gp != nil && different {
			if s.journal != nil {
				s.markTransform(handle(n.e))
			} else {
				changed++
			}
		}
		var pe ecs.Entity
		if n.parent >= 0 {
			pe = h.sweep[n.parent].e
		}
		skip := st.e != n.e || st.parent != pe || st.teleport || (n.parent >= 0 && h.flags[n.parent]&outSkip != 0)
		if skip {
			st.prev, st.fresh = *next, h.passes
			st.e, st.parent, st.teleport = n.e, pe, false
		} else {
			st.prev = *last
		}
		if globalChanged {
			*g = *next
		}
		if gp != nil {
			*gp = *next
		}
		f = 0
		if skip {
			f = outSkip | outChanged
		} else if globalChanged {
			f = outChanged
		}
		if settle {
			f |= markGlobal // not settled: look again next time
		}
		h.flags[k] = f
	}
	// With no incremental readers, publish the same count in one atomic
	// operation. Journal readers still receive every entity in sweep order.
	if changed != 0 {
		s.changes.Add(changed)
	}
}

// sameLocal reports whether a and b hold the same bits.
func sameLocal(a, b *world.Transform) bool {
	return sameBits((*world.GlobalTransform)(a), (*world.GlobalTransform)(b))
}

// sameBits reports whether a and b hold the same bits: unlike ==, it tells
// -0 from 0, and a NaN equals itself.
func sameBits(a, b *world.GlobalTransform) bool {
	// Movement often changes only position. For stationary objects
	// test all remaining fields together.
	if vecDiff(&a.Position, &b.Position) != 0 {
		return false
	}
	return vecDiff(&a.Scale, &b.Scale)|
		vecDiff(&a.Rotation.V, &b.Rotation.V)|
		(math.Float32bits(a.Rotation.W)^math.Float32bits(b.Rotation.W)) == 0
}

// OR the differing bits so equal changes on two axes cannot cancel.
func vecDiff(a, b *mgl32.Vec3) uint32 {
	return (math.Float32bits(a[0]) ^ math.Float32bits(b[0])) |
		(math.Float32bits(a[1]) ^ math.Float32bits(b[1])) |
		(math.Float32bits(a[2]) ^ math.Float32bits(b[2]))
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
	x := float32(p.Scale[0] * l.Position[0])
	y := float32(p.Scale[1] * l.Position[1])
	z := float32(p.Scale[2] * l.Position[2])
	// Rotate the scaled position by q. Keep t = 2*cross(q.V, v)
	// and the second cross product in registers, preserving D2 order.
	q := &p.Rotation
	tx := float32(2 * (float32(q.V[1]*z) - float32(q.V[2]*y)))
	ty := float32(2 * (float32(q.V[2]*x) - float32(q.V[0]*z)))
	tz := float32(2 * (float32(q.V[0]*y) - float32(q.V[1]*x)))
	cx := float32(q.V[1]*tz) - float32(q.V[2]*ty)
	cy := float32(q.V[2]*tx) - float32(q.V[0]*tz)
	cz := float32(q.V[0]*ty) - float32(q.V[1]*tx)
	return world.GlobalTransform{
		Position: mgl32.Vec3{
			p.Position[0] + float32(x+float32(q.W*tx)+cx),
			p.Position[1] + float32(y+float32(q.W*ty)+cy),
			p.Position[2] + float32(z+float32(q.W*tz)+cz),
		},
		Rotation: mulQuat(p.Rotation, l.Rotation),
		Scale: mgl32.Vec3{
			float32(p.Scale[0] * l.Scale[0]),
			float32(p.Scale[1] * l.Scale[1]),
			float32(p.Scale[2] * l.Scale[2]),
		},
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
