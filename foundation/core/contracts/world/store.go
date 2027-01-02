package world

import (
	"math/bits"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// Entity is a runtime handle to an entity in one [Store]: a slot index and
// a generation. It is valid only in the store that issued it and only in
// this run. Files, saves, commands, hashes and orderings use the stable ID
// instead (blueprint §7, §15.2). A handle whose entity was destroyed reads
// as dead, even after its slot is reused.
//
// The zero Entity is no entity.
type Entity struct {
	index, gen uint32
}

// MakeEntity builds a handle. Backends call it; other code gets handles
// from a store.
func MakeEntity(index, generation uint32) Entity { return Entity{index: index, gen: generation} }

// Index returns the handle's slot index.
func (e Entity) Index() uint32 { return e.index }

// Generation returns the handle's generation.
func (e Entity) Generation() uint32 { return e.gen }

// IsZero reports whether e is the zero handle.
func (e Entity) IsZero() bool { return e == Entity{} }

// Store is a world's entity storage: the contract every backend meets, and
// what the conformance suite (package worldtest) tests. Plugins/world
// implements it on Ark in Stage A.
//
// What a Store guarantees:
//
//   - Every entity has a stable ID (a non-nil UUID), unique in the store.
//     [Store.At] lists entities in ascending stable-ID order; hashes,
//     saves and scene files use that order.
//   - [Store.Each] iterates in storage order. Storage order is
//     deterministic: the same sequence of operations gives the same order.
//     Destroying an entity moves the last entity of its archetype into its
//     place (swap-remove). Nothing may be ordered by it across runs.
//   - A destroyed entity's handle reads as dead. Slots are reused
//     last-destroyed first, with the generation increased.
//   - A structural change (spawn, destroy, add or remove a component)
//     during [Store.Each] panics. Queue it in a [CommandBuffer].
//   - Every entity has a revision, 0 when spawned; the command bus sets it.
//   - Component values start as their type's default (see [Define]).
//
// A Store is not synchronized. Use it on the goroutine that drives the App.
//
//god3:world
type Store interface {
	// Types returns the component types the store can hold.
	Types() *Types

	// Spawn creates an entity with the given stable ID and no components.
	// It fails with core.CodeInvalid for the nil ID and core.CodeConflict
	// for an ID already in the store.
	Spawn(id uuid.UUID) (Entity, error)
	// Destroy removes an entity and all its components. It fails with
	// core.CodeNotFound for a dead handle.
	Destroy(e Entity) error
	// Alive reports whether e names a live entity.
	Alive(e Entity) bool
	// Lookup returns the live entity with the given stable ID.
	Lookup(id uuid.UUID) (Entity, bool)
	// ID returns the stable ID of a live entity, or the nil UUID.
	ID(e Entity) uuid.UUID
	// Len returns the number of live entities.
	Len() int
	// At returns the i-th live entity in ascending stable-ID order.
	At(i int) Entity

	// Revision returns the entity's revision: the world revision of the
	// last batch that changed one of its authored or editor fields.
	Revision(e Entity) uint64
	// SetRevision sets it.
	SetRevision(e Entity, rev uint64) error

	// Add adds a component, holding its type's default, and returns a
	// pointer to it (a *T in an any). It fails with core.CodeNotFound for
	// a dead handle or an unknown component and core.CodeConflict if the
	// entity already has it.
	Add(e Entity, c core.ComponentID) (any, error)
	// Remove removes a component. It fails with core.CodeNotFound if the
	// entity is dead or does not have it.
	Remove(e Entity, c core.ComponentID) error
	// Has reports whether a live entity has the component.
	Has(e Entity, c core.ComponentID) bool
	// Get returns a pointer to the entity's component (a *T in an any), or
	// nil if it is dead or has none. The pointer is valid until the next
	// structural change. Get does not allocate.
	Get(e Entity, c core.ComponentID) any

	// Each calls fn for every live entity that has all the components in
	// with, in storage order, until fn returns false. A structural change
	// inside fn panics.
	Each(with []core.ComponentID, fn func(Entity) bool)

	// SpawnCounter returns the number of entities spawned with derived IDs
	// (see [DeriveID]) so far. It is world state: snapshots save it and
	// the state hash covers it.
	SpawnCounter() uint64
	// SetSpawnCounter sets it, when a snapshot is restored.
	SetSpawnCounter(n uint64)

	// HierarchyChanged tells the store that parent links changed by a
	// route it cannot see (a system writing world.parent through a
	// pointer). Commands, spawns, destroys and component changes are seen.
	HierarchyChanged()
	// Propagate recomputes every world.global_transform from the
	// world.transform chain. Parents come before children. An entity whose
	// parent is missing, or that is part of a parent cycle, is a root.
	Propagate()
	// Depth returns the entity's depth in the hierarchy as of the last
	// Propagate: 0 for a root. It reports false for an entity without a
	// world.transform.
	Depth(e Entity) (int, bool)

	// Previous returns the entity's world.global_transform as the last
	// Propagate found it, before recomputing it: on a play world, its pose
	// at the end of the previous tick (direct writes by systems after that
	// tick's Propagate included), which rendering blends from (blueprint
	// §3 "Render interpolation"). An entity that has no previous pose to blend from
	// gets its current one: one propagated for the first time (new,
	// loaded or restored), one whose parent changed, one teleported, and
	// the descendants of all of those. It reports false for an entity
	// that has not been propagated. It is derived data: never stored,
	// never hashed.
	Previous(e Entity) (GlobalTransform, bool)
	// Place writes e's world.global_transform, for a system that poses an
	// entity after the tick's Propagate, such as the joints of a character
	// whose world.transform stays at rest. If that Propagate found no
	// previous pose to blend from, at becomes the previous pose too: after a
	// write through a pointer rendering would blend from the pose that
	// Propagate composed. It does nothing for an entity that is dead or has
	// no world.global_transform.
	Place(e Entity, at GlobalTransform)
	// Changes returns a counter of changes a reader of the store can see.
	// It grows with every spawn, destroy, component added or removed,
	// field written by the command bus or a [CommandBuffer], teleport, Place,
	// [Store.HierarchyChanged], [Store.Touch] and [Write] view made (a
	// system that asks to write may write), and when a Propagate finds a
	// world.global_transform that differs from the one it replaces (so a
	// world.transform written through a pointer shows up at the next
	// Propagate). A value written through a pointer from [Store.Get] is
	// not seen otherwise: call Touch after one. The per-frame propagation
	// of an edit world is skipped while this counter stands still, so
	// there a transform written through a pointer needs Touch too. Only
	// growth means anything; the value itself is not world state, never
	// stored, never hashed. Rendering compares it between frames to skip
	// extraction on a frame that ran no tick and changed nothing
	// (blueprint §15.1).
	Changes() uint64
	// Touch counts a change made through a pointer from [Store.Get].
	Touch()

	// Teleport makes the entity's next Propagate skip the blend: its
	// previous pose becomes its new one, for it and its descendants, so
	// rendering does not draw it sweeping between its old and new places.
	// The flag lasts until that Propagate, so on a play world it covers
	// every frame until the next tick, not only the next frame. It fails
	// with core.CodeNotFound for a dead handle; an entity without a
	// world.transform is not drawn interpolated, and teleporting it does
	// nothing.
	Teleport(e Entity) error
}

// Read returns a read view of component T in s, for a system. With a
// non-nil ctx it asserts that the system declared T in Reads or Writes, and
// panics with a *core.AccessError otherwise. Outside systems pass nil.
func Read[T any, PT Fields[T]](ctx *core.SystemCtx, s Store) View[T, PT] {
	v := view[T, PT](s)
	if ctx != nil {
		ctx.CheckRead(core.AccessKey{Kind: core.AccessComponent, Type: core.T[T]()})
	}
	return v
}

// Write returns a write view of component T in s, for a system. With a
// non-nil ctx it asserts that the system declared T in Writes. Making one
// counts as a change (see [Store.Changes]).
func Write[T any, PT Fields[T]](ctx *core.SystemCtx, s Store) View[T, PT] {
	v := view[T, PT](s)
	touchComponent(s, v.id)
	if ctx != nil {
		ctx.CheckWrite(core.AccessKey{Kind: core.AccessComponent, Type: core.T[T]()})
	}
	return v
}

func view[T any, PT Fields[T]](s Store) View[T, PT] {
	ct, ok := s.Types().ByKey(core.T[T]())
	if !ok {
		panic("world: component type " + core.T[T]().String() + " is not registered")
	}
	v := View[T, PT]{s: s, id: ct.ID()}
	if r, ok := s.(Resolver); ok {
		v.acc = r.Resolve(ct.ID())
	}
	return v
}

// Accessor reaches one component type in one store, resolved once: what a
// [View] uses when its store is a [Resolver]. Its methods do not allocate.
type Accessor interface {
	// Get returns a pointer to e's component (a *T in an any), or nil if
	// e is dead or has none, as [Store.Get] does.
	Get(e Entity) any
	// Has reports whether a live e has the component.
	Has(e Entity) bool
}

// Resolver is implemented by a [Store] that can resolve a component type
// once for many accesses: views use it, so each Get skips the type lookup.
// It returns nil for an unknown component.
type Resolver interface {
	Resolve(c core.ComponentID) Accessor
}

// GlobalRows is an optional read-only join for systems that already hold
// views of both components and GlobalTransform. EachGlobal visits the same
// rows in the same order as Each([required, GlobalTransformComponentID]).
// It supplies the stable ID, pose and component pointers directly. The
// optional pointer is nil when absent. No pointer survives the callback.
type GlobalRows interface {
	EachGlobal(required, optional core.ComponentID, visit func(Entity, uuid.UUID, *GlobalTransform, any, any) bool)
}

// OrderedRows is an optional fast path for paginated component queries.
// EachOrdered visits the live entities with every requested component in
// ascending stable-ID order, starting at index start in the unfiltered
// [Store.At] order. Returning false stops the traversal. As with [Store.Each],
// the visitor must not change the structure of the world.
type OrderedRows interface {
	EachOrdered(with []core.ComponentID, start int, visit func(Entity, uuid.UUID) bool)
}

// reserveEntities gives stores that support bulk loading a size hint.
// Use counts from validated snapshots or already materialized inputs.
func reserveEntities(s Store, n int) {
	if r, ok := s.(interface{ ReserveEntities(int) }); ok && n > 0 {
		r.ReserveEntities(n)
	}
}

// A loader can reserve all component columns in a single structural change.
// Other stores use ordinary Spawn and let the field loader add missing types.
type componentSpawner interface {
	SpawnComponents(uuid.UUID, []*ComponentType) (Entity, error)
}

func spawnLoaded(s Store, id uuid.UUID, types []*ComponentType) (Entity, error) {
	if batch, ok := s.(componentSpawner); ok {
		return batch.SpawnComponents(id, types)
	}
	return s.Spawn(id)
}

// TypeSet is a set of component types: bit j%64 of word j/64 stands for the
// j-th type of a store's [Types].
type TypeSet [4]uint64

// Add adds the j-th type, which must be below [MaxTypeSet].
func (t *TypeSet) Add(j int) { t[j>>6] |= 1 << (j & 63) }

// MaxTypeSet is the number of types a [TypeSet] has room for.
const MaxTypeSet = len(TypeSet{}) * 64

// Lister is implemented by a [Store] that knows which components an entity
// has without being asked about every type: hashing, saving and capturing
// use it, since a game registers many types and an entity has few of them.
type Lister interface {
	// List returns the i-th live entity in ascending stable-ID order, as
	// [Store.At] does, its stable ID and the types of its components.
	List(i int) (Entity, uuid.UUID, TypeSet)
}

// ListedReader can read a known-present component by its indices in List.
// Callers must have seen bit j in List(i) and must not change membership
// or register a type between listing the row and reading it.
type ListedReader interface {
	Lister
	ListedComponent(i, j int) any
}

// EntityHasher lets a store walk its live rows directly. HashEntities feeds
// each stable ID and its stored components in the order defined by HashStore.
// HashStore feeds the spawn counter and entity count before calling it.
type EntityHasher interface {
	HashEntities(h *core.StateHasher)
}

// View is typed access to one component type in one store, built by [Read]
// or [Write] once per system run. Its methods do not allocate.
//
//god3:world
type View[T any, PT Fields[T]] struct {
	s   Store
	id  core.ComponentID
	acc Accessor // nil: through s
}

// ID returns the component ID.
func (v View[T, PT]) ID() core.ComponentID { return v.id }

// Get returns a pointer to e's component, or nil if it has none. A pointer
// from a read view must not be written through.
func (v View[T, PT]) Get(e Entity) PT {
	var p any
	if v.acc != nil {
		p = v.acc.Get(e)
	} else {
		p = v.s.Get(e, v.id)
	}
	if p == nil {
		return nil
	}
	return p.(*T)
}

// Has reports whether e has the component.
func (v View[T, PT]) Has(e Entity) bool {
	if v.acc != nil {
		return v.acc.Has(e)
	}
	return v.s.Has(e, v.id)
}

// HashStore feeds the store's simulation state to h: the spawn counter and
// the entity count, then every entity in ascending stable-ID order with its
// stable ID and each of its components in ascending component ID order,
// field by field through the generated HashState (authored and runtime
// fields; editor and derived fields are not simulation state). Components
// a snapshot does not store (editor-only, derived-only) are left out
// entirely, so a world and its restored snapshot hash alike. It does not
// allocate.
func HashStore(s Store, h *core.StateHasher) {
	h.Uint64(s.SpawnCounter())
	n := s.Len()
	h.Uint64(uint64(n))
	if direct, ok := s.(EntityHasher); ok {
		direct.HashEntities(h)
		return
	}
	types := s.Types()
	rd := newComponentReader(s, core.HashedClasses)
	for i := range n {
		e, id := rd.entity(i)
		h.UUID(id)
		for j := rd.next(0); j < types.Len(); j = rd.next(j + 1) {
			ct := types.At(j)
			if p := rd.get(e, j, ct); p != nil {
				ct.HashState(p, h)
			}
		}
	}
}

// componentReader reads the components of a store that a use with a class
// mask stores, like Store.Get, type by type in the order of its Types: what
// hashing, saving and capturing do for every entity. A [Lister] restricts
// reads to present types. Read them directly with [ListedReader], through
// accessors resolved once with [Resolver], or with Store.Get.
type componentReader struct {
	s      Store
	types  *Types
	mask   core.ClassMask
	acc    [64]Accessor // by index in s.Types(); the rest through s.Get
	n      int
	lister Lister // nil: try every type
	listed ListedReader
	row    int
	stored TypeSet // the types mask stores, with a lister
	has    TypeSet // of those, the current entity's
}

func newComponentReader(s Store, mask core.ClassMask) componentReader {
	d := componentReader{s: s, types: s.Types(), mask: mask}
	if l, ok := s.(Lister); ok && d.types.Len() <= MaxTypeSet {
		d.lister = l
		d.listed, _ = l.(ListedReader)
		for j := range d.types.Len() {
			if d.types.At(j).Stored(mask) {
				d.stored.Add(j)
			}
		}
	}
	if r, ok := s.(Resolver); ok && d.listed == nil {
		types := s.Types()
		d.n = min(types.Len(), len(d.acc))
		for j := range d.n {
			d.acc[j] = r.Resolve(types.At(j).ID())
		}
	}
	return d
}

// entity makes the i-th entity in stable-ID order the current one.
func (d *componentReader) entity(i int) (Entity, uuid.UUID) {
	if d.lister == nil {
		e := d.s.At(i)
		return e, d.s.ID(e)
	}
	d.row = i
	e, id, has := d.lister.List(i)
	if d.types.Len() <= 64 {
		d.has[0] = has[0] & d.stored[0]
		return e, id
	}
	for w := range has {
		d.has[w] = has[w] & d.stored[w]
	}
	return e, id
}

// next returns the index of the first stored type from the j-th on that the
// current entity may have, or the number of types.
func (d *componentReader) next(j int) int {
	n := d.types.Len()
	if d.lister == nil {
		for j < n && !d.types.At(j).Stored(d.mask) {
			j++
		}
		return j
	}
	if n <= 64 {
		if rest := d.has[0] >> j; rest != 0 {
			return j + bits.TrailingZeros64(rest)
		}
		return n
	}
	for w := j >> 6; w < len(d.has); w++ {
		if rest := d.has[w] >> (j & 63); rest != 0 {
			return j + bits.TrailingZeros64(rest)
		}
		j = (w + 1) << 6
	}
	return n
}

// count returns how many stored components e, the current entity, has.
func (d *componentReader) count(e Entity) int {
	count := 0
	if d.lister != nil {
		for _, w := range d.has {
			count += bits.OnesCount64(w)
		}
		return count
	}
	for j := d.next(0); j < d.types.Len(); j = d.next(j + 1) {
		if d.s.Has(e, d.types.At(j).ID()) {
			count++
		}
	}
	return count
}

// get returns e's component of ct, the j-th of the store's types.
func (d *componentReader) get(e Entity, j int, ct *ComponentType) any {
	if d.listed != nil {
		return d.listed.ListedComponent(d.row, j)
	}
	if j < d.n && d.acc[j] != nil {
		return d.acc[j].Get(e)
	}
	return d.s.Get(e, ct.ID())
}
