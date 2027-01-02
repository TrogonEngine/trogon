package world

import (
	"math/bits"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// DeriveID returns the stable ID of the n-th entity spawned without an ID
// in a world with the given seed (blueprint §7): replays and restored
// snapshots produce the same IDs because the seed and the counter are
// world state. The result is a version 8 (custom) UUID made of two 64-bit
// mixes of (seed, n). The same inputs give the same ID on every platform.
func DeriveID(seed, n uint64) uuid.UUID {
	a := mix64(seed ^ 0x9E3779B97F4A7C15 ^ mix64(n))
	b := mix64(a ^ n ^ 0xD1B54A32D192ED03)
	var id uuid.UUID
	for i := range 8 {
		id[i] = byte(a >> (56 - 8*i))
		id[8+i] = byte(b >> (56 - 8*i))
	}
	id[6] = id[6]&0x0f | 0x80 // version 8
	id[8] = id[8]&0x3f | 0x80 // RFC 9562 variant
	return id
}

// mix64 is the splitmix64 finalizer.
func mix64(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xBF58476D1CE4E5B9
	x ^= x >> 27
	x *= 0x94D049BB133111EB
	x ^= x >> 31
	return x
}

// SubID derives the ID of an entity inside a prefab instance from the
// instance's ID and the entity's ID in the prefab (blueprint §15.7:
// instance entity ID = hash(instance path, prefab entity UUID)). Applied
// level by level, it hashes the whole instance path, so nested and
// repeated instances of one prefab never collide.
func SubID(instance, inPrefab uuid.UUID) uuid.UUID {
	var a, b uint64
	for i := range 8 {
		a = a<<8 | uint64(instance[i])
		b = b<<8 | uint64(instance[8+i])
	}
	var c, d uint64
	for i := range 8 {
		c = c<<8 | uint64(inPrefab[i])
		d = d<<8 | uint64(inPrefab[8+i])
	}
	x := mix64(a ^ bits.RotateLeft64(c, 17) ^ 0x243F6A8885A308D3)
	y := mix64(b ^ bits.RotateLeft64(d, 29) ^ x)
	x = mix64(x ^ d ^ y)
	var id uuid.UUID
	for i := range 8 {
		id[i] = byte(x >> (56 - 8*i))
		id[8+i] = byte(y >> (56 - 8*i))
	}
	id[6] = id[6]&0x0f | 0x80
	id[8] = id[8]&0x3f | 0x80
	return id
}

// Ref names the entity a deferred command targets: either a stable ID, or
// an entity spawned earlier in the same buffer, whose ID is derived only
// when the buffer is flushed (blueprint §15.2: same-buffer spawns resolve
// at merge).
type Ref struct {
	id      uuid.UUID
	pending uint32 // 1-based index of a Spawn in the buffer; 0 for an ID
}

// RefID returns a Ref to the entity with the given stable ID.
func RefID(id uuid.UUID) Ref { return Ref{id: id} }

type opKind uint8

const (
	opSpawn opKind = iota + 1
	opDestroy
	opAdd
	opRemove
	opSet
	opTeleport
)

type bufOp struct {
	kind  opKind
	ref   Ref
	comp  core.ComponentID
	field core.FieldID
	value core.Value
}

// FlushStats reports what a flush did.
type FlushStats struct {
	Spawned, Destroyed, Added, Removed, Set int
	// Teleported counts entities whose render blend was skipped
	// ([Store.Teleport]).
	Teleported int
	// Duplicates counts commands dropped as repeats: a second destroy, a
	// second add of one component with no remove in between, a second
	// spawn of one ID.
	Duplicates int
	// Superseded counts commands dropped because the same buffer also
	// destroys their entity: destroy wins.
	Superseded int
	// Missing counts commands dropped because their entity or component
	// does not exist, or whose spawn ID is already taken.
	Missing int
}

// CommandBuffer queues structural changes and field writes for a world
// and applies them together at a sync point (blueprint §3, §5.1: never
// during iteration). Each world has one, kept as a world resource; the
// world plugin flushes it at the end of every tick of a play world.
//
// The merge rules of blueprint §15.2, applied by [CommandBuffer.Flush]:
//
//   - Spawns without an ID get theirs at the flush, from the world seed
//     and the store's spawn counter, in buffer order ([DeriveID]).
//     Commands on such an entity name it by the Ref Spawn returned.
//   - Destroy wins: if the buffer destroys an entity, every other command
//     on it is dropped (counted as superseded); an entity spawned and
//     destroyed in one buffer is never created.
//   - Duplicates are dropped with a counter: a second destroy of an
//     entity, a second add of one component with no remove in between, a
//     second spawn of one ID.
//   - Everything else applies in buffer order, then the destroys, in
//     buffer order. A command whose entity or component is missing is
//     dropped and counted; it does not stop the others.
//
// Queueing allocates nothing once the buffer has grown to its working
// size; neither does a flush.
//
//god3:world
type CommandBuffer struct {
	ops     []bufOp
	spawns  []uuid.UUID      // resolved IDs of the buffer's spawns, by index
	dead    idSet[uuid.UUID] // IDs the buffer destroys, for "destroy wins"
	added   idSet[addKey]
	pending uint32
	total   FlushStats
}

// idSet is a set for one flush. Small sets are a slice scanned in order;
// past setScanMax members it also keeps a map, so a flush of many
// commands stays linear. Clearing keeps both for reuse, so a flush
// allocates nothing once the set has grown to its working size.
type idSet[K comparable] struct {
	list []K
	m    map[K]struct{}
	big  bool // m holds every member of list
}

// setScanMax is the largest set that membership tests scan.
const setScanMax = 32

func (s *idSet[K]) reset() {
	s.list = s.list[:0]
	if s.big {
		clear(s.m)
		s.big = false
	}
}

func (s *idSet[K]) has(k K) bool {
	if s.big {
		_, ok := s.m[k]
		return ok
	}
	for i := range s.list {
		if s.list[i] == k {
			return true
		}
	}
	return false
}

func (s *idSet[K]) add(k K) {
	s.list = append(s.list, k)
	if s.big {
		s.m[k] = struct{}{}
		return
	}
	if len(s.list) > setScanMax {
		if s.m == nil {
			s.m = make(map[K]struct{}, 2*len(s.list))
		}
		for _, x := range s.list {
			s.m[x] = struct{}{}
		}
		s.big = true
	}
}

type addKey struct {
	id   uuid.UUID
	comp core.ComponentID
}

// Len returns the number of queued commands.
func (b *CommandBuffer) Len() int { return len(b.ops) }

// Spawn queues the spawn of an entity whose stable ID is derived at the
// flush, and returns a Ref to it for further commands in this buffer.
func (b *CommandBuffer) Spawn() Ref {
	b.pending++
	r := Ref{pending: b.pending}
	b.ops = append(b.ops, bufOp{kind: opSpawn, ref: r})
	return r
}

// SpawnID queues the spawn of an entity with a given stable ID, such as
// one an agent supplied.
func (b *CommandBuffer) SpawnID(id uuid.UUID) Ref {
	r := RefID(id)
	b.ops = append(b.ops, bufOp{kind: opSpawn, ref: r})
	return r
}

// Destroy queues the destruction of an entity.
func (b *CommandBuffer) Destroy(r Ref) { b.ops = append(b.ops, bufOp{kind: opDestroy, ref: r}) }

// Add queues adding a component with its default value.
func (b *CommandBuffer) Add(r Ref, c core.ComponentID) {
	b.ops = append(b.ops, bufOp{kind: opAdd, ref: r, comp: c})
}

// Remove queues removing a component.
func (b *CommandBuffer) Remove(r Ref, c core.ComponentID) {
	b.ops = append(b.ops, bufOp{kind: opRemove, ref: r, comp: c})
}

// Set queues a field write.
func (b *CommandBuffer) Set(r Ref, c core.ComponentID, f core.FieldID, v core.Value) {
	b.ops = append(b.ops, bufOp{kind: opSet, ref: r, comp: c, field: f, value: v})
}

// Teleport queues [Store.Teleport]: rendering does not blend the entity
// (and its descendants) from where it was to where the tick leaves it. Use
// it with a move that is a jump, not motion.
func (b *CommandBuffer) Teleport(r Ref) { b.ops = append(b.ops, bufOp{kind: opTeleport, ref: r}) }

// Totals returns the sum of every flush's stats so far.
func (b *CommandBuffer) Totals() FlushStats { return b.total }

// Reset drops every queued command.
func (b *CommandBuffer) Reset() {
	b.ops = b.ops[:0]
	b.pending = 0
}

// Flush applies the queued commands to s with the merge rules above and
// empties the buffer. seed is the world seed.
func (b *CommandBuffer) Flush(s Store, seed uint64) FlushStats {
	var st FlushStats
	// Spawn numbers pending refs consecutively, in buffer order.
	// Explicit IDs consume no sequence number. Resolve the dense range
	// directly, including pending entities destroyed in this same flush.
	b.spawns = slices.Grow(b.spawns[:0], int(b.pending))[:b.pending]
	if b.pending != 0 {
		n := s.SpawnCounter()
		for i := range b.spawns {
			b.spawns[i] = DeriveID(seed, n+uint64(i))
		}
		s.SetSpawnCounter(n + uint64(b.pending))
	}
	// Collect the destroyed IDs; a repeat is a duplicate.
	b.dead.reset()
	for i := range b.ops {
		op := &b.ops[i]
		if op.kind != opDestroy {
			continue
		}
		id := b.resolve(op.ref)
		if b.dead.has(id) {
			st.Duplicates++
			op.kind = 0
			continue
		}
		b.dead.add(id)
	}
	// Avoid reserving a whole batch that the destroy pass could cancel.
	if len(b.dead.list) == 0 && b.pending != 0 {
		reserveEntities(s, int(b.pending))
	}
	// Everything but destroys, in order.
	b.added.reset()
	for i := range b.ops {
		op := &b.ops[i]
		if op.kind == 0 || op.kind == opDestroy {
			continue
		}
		id := b.resolve(op.ref)
		if b.dead.has(id) {
			st.Superseded++
			continue
		}
		switch op.kind {
		case opSpawn:
			if _, err := s.Spawn(id); err != nil {
				if _, ok := s.Lookup(id); ok && b.spawnedHere(id, i) {
					st.Duplicates++
				} else {
					st.Missing++
				}
				continue
			}
			st.Spawned++
		case opAdd:
			k := addKey{id: id, comp: op.comp}
			e, ok := s.Lookup(id)
			if !ok {
				st.Missing++
				continue
			}
			// After a remove in between, the add is not a repeat.
			if b.added.has(k) && s.Has(e, op.comp) {
				st.Duplicates++
				continue
			}
			if _, err := s.Add(e, op.comp); err != nil {
				st.Missing++
				continue
			}
			b.added.add(k)
			st.Added++
		case opRemove:
			e, ok := s.Lookup(id)
			if !ok || s.Remove(e, op.comp) != nil {
				st.Missing++
				continue
			}
			st.Removed++
		case opSet:
			e, ok := s.Lookup(id)
			if !ok {
				st.Missing++
				continue
			}
			ct, ok := s.Types().ByID(op.comp)
			p := s.Get(e, op.comp)
			if !ok || p == nil || ct.SetField(p, op.field, op.value) != nil {
				st.Missing++
				continue
			}
			touchComponent(s, op.comp)
			if op.comp == ParentComponentID {
				s.HierarchyChanged()
			}
			st.Set++
		case opTeleport:
			e, ok := s.Lookup(id)
			if !ok || s.Teleport(e) != nil {
				st.Missing++
				continue
			}
			st.Teleported++
		}
	}
	// Then the destroys, in order.
	for i := range b.ops {
		op := &b.ops[i]
		if op.kind != opDestroy {
			continue
		}
		id := b.resolve(op.ref)
		if op.ref.pending != 0 {
			// Spawned and destroyed in one buffer: never created.
			st.Superseded++
			continue
		}
		e, ok := s.Lookup(id)
		if !ok || s.Destroy(e) != nil {
			if b.spawnedEarlier(id, len(b.ops)) {
				st.Superseded++
			} else {
				st.Missing++
			}
			continue
		}
		st.Destroyed++
	}
	b.Reset()
	b.total.add(st)
	return st
}

// resolve returns the stable ID a Ref names during a flush.
func (b *CommandBuffer) resolve(r Ref) uuid.UUID {
	if r.pending != 0 {
		return b.spawns[r.pending-1]
	}
	return r.id
}

// spawnedHere reports whether an earlier op in the buffer spawned id.
func (b *CommandBuffer) spawnedHere(id uuid.UUID, before int) bool {
	for i := range before {
		if b.ops[i].kind == opSpawn && b.resolve(b.ops[i].ref) == id {
			return true
		}
	}
	return false
}

// spawnedEarlier reports whether the buffer spawned id (and the spawn was
// then superseded by its destroy).
func (b *CommandBuffer) spawnedEarlier(id uuid.UUID, before int) bool {
	return b.spawnedHere(id, before)
}

func (s *FlushStats) add(o FlushStats) {
	s.Spawned += o.Spawned
	s.Destroyed += o.Destroyed
	s.Added += o.Added
	s.Removed += o.Removed
	s.Set += o.Set
	s.Teleported += o.Teleported
	s.Duplicates += o.Duplicates
	s.Superseded += o.Superseded
	s.Missing += o.Missing
}
