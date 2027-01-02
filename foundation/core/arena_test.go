package core_test

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

type mesh struct {
	vertices uint32
	indices  uint32
}

func TestArenaInsertGetRemove(t *testing.T) {
	var a core.Arena[mesh]

	h := a.Insert(mesh{vertices: 3, indices: 3})
	if h.IsZero() {
		t.Fatal("Insert returned the zero handle")
	}
	got, ok := a.Get(h)
	if !ok || got.vertices != 3 {
		t.Fatalf("Get = %v, %v; want the inserted mesh", got, ok)
	}
	got.vertices = 4 // items are edited in place
	if again, _ := a.Get(h); again.vertices != 4 {
		t.Fatalf("edit through the pointer was lost: %v", again)
	}
	if a.Len() != 1 || !a.Contains(h) {
		t.Fatalf("Len = %d, Contains = %v; want 1, true", a.Len(), a.Contains(h))
	}

	if !a.Remove(h) {
		t.Fatal("Remove of a live handle returned false")
	}
	if a.Remove(h) {
		t.Fatal("second Remove returned true")
	}
	if _, ok := a.Get(h); ok || a.Contains(h) || a.Len() != 0 {
		t.Fatal("handle still resolves after Remove")
	}
}

func TestArenaZeroAndForeignHandles(t *testing.T) {
	var a, other core.Arena[mesh]
	var zero core.Handle[mesh]

	if _, ok := a.Get(zero); ok {
		t.Fatal("zero handle resolved in an empty arena")
	}
	a.Insert(mesh{})
	if _, ok := a.Get(zero); ok {
		t.Fatal("zero handle resolved")
	}
	if a.Remove(zero) {
		t.Fatal("Remove of the zero handle returned true")
	}

	// A handle whose slot the arena never handed out.
	for range 5 {
		other.Insert(mesh{})
	}
	far := other.Insert(mesh{})
	if _, ok := a.Get(far); ok {
		t.Fatal("handle with an out-of-range slot resolved")
	}
}

func TestArenaStaleHandleDoesNotSeeReusedSlot(t *testing.T) {
	var a core.Arena[mesh]

	old := a.Insert(mesh{vertices: 1})
	a.Remove(old)
	fresh := a.Insert(mesh{vertices: 2})

	if fresh.Slot() != old.Slot() {
		t.Fatalf("slot was not reused: old %d, fresh %d", old.Slot(), fresh.Slot())
	}
	if fresh.Generation() == old.Generation() {
		t.Fatal("reused slot kept its generation")
	}
	if _, ok := a.Get(old); ok {
		t.Fatal("stale handle resolved to the new item")
	}
	if got, ok := a.Get(fresh); !ok || got.vertices != 2 {
		t.Fatalf("fresh handle = %v, %v", got, ok)
	}
}

func TestArenaGrowthKeepsPointersStable(t *testing.T) {
	var a core.Arena[mesh]

	first := a.Insert(mesh{vertices: 7})
	p, _ := a.Get(first)

	handles := make([]core.Handle[mesh], 0, 5*core.ArenaPageSize)
	for i := range 5 * core.ArenaPageSize {
		handles = append(handles, a.Insert(mesh{vertices: uint32(i)}))
	}

	if q, _ := a.Get(first); q != p {
		t.Fatal("growth moved an existing item")
	}
	if p.vertices != 7 {
		t.Fatalf("item changed under growth: %v", *p)
	}
	for i, h := range handles {
		if got, ok := a.Get(h); !ok || got.vertices != uint32(i) {
			t.Fatalf("handle %d = %v, %v", i, got, ok)
		}
	}
	if want := 5*core.ArenaPageSize + 1; a.Len() != want {
		t.Fatalf("Len = %d, want %d", a.Len(), want)
	}
}

func TestArenaRetiresSlotBeforeGenerationWraps(t *testing.T) {
	var a core.Arena[mesh]

	first := a.Insert(mesh{vertices: 1}) // generation 1 in slot 0
	last := a.SetGenerationForTest(first, math.MaxUint32)

	if !a.Remove(last) {
		t.Fatal("Remove at the last generation returned false")
	}
	if a.Retired() != 1 {
		t.Fatalf("Retired = %d, want 1", a.Retired())
	}

	next := a.Insert(mesh{vertices: 2})
	if next.Slot() == first.Slot() {
		t.Fatal("retired slot was reused")
	}
	// Without retirement the slot would come back at generation 1 and the
	// very first handle would resolve again.
	if a.Contains(first) || a.Contains(last) {
		t.Fatal("a handle to the retired slot resolved")
	}
}

func TestArenaAllVisitsLiveItemsInSlotOrder(t *testing.T) {
	var a core.Arena[mesh]

	var handles []core.Handle[mesh]
	for i := range 10 {
		handles = append(handles, a.Insert(mesh{vertices: uint32(i)}))
	}
	a.Remove(handles[3])
	a.Remove(handles[7])

	var seen []uint32
	for h, m := range a.All() {
		if got, ok := a.Get(h); !ok || got != m {
			t.Fatalf("All yielded a handle that does not resolve to its item")
		}
		seen = append(seen, m.vertices)
	}
	want := []uint32{0, 1, 2, 4, 5, 6, 8, 9}
	if len(seen) != len(want) {
		t.Fatalf("All visited %v, want %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("All visited %v, want %v", seen, want)
		}
	}

	// Removing inside the loop, and stopping early, are both allowed.
	count := 0
	for h := range a.All() {
		a.Remove(h)
		count++
		if count == 3 {
			break
		}
	}
	if a.Len() != len(want)-3 {
		t.Fatalf("Len after removing 3 in the loop = %d", a.Len())
	}
}

func TestArenaSteadyStateDoesNotAllocate(t *testing.T) {
	var a core.Arena[mesh]
	h := a.Insert(mesh{})
	for range 100 {
		a.Insert(mesh{})
	}

	var sink uint32
	allocs := testing.AllocsPerRun(100, func() {
		// Reuse a slot, look it up, walk the arena.
		a.Remove(h)
		h = a.Insert(mesh{vertices: 1})
		if m, ok := a.Get(h); ok {
			sink += m.vertices
		}
		for _, m := range a.All() {
			sink += m.vertices
		}
	})
	if allocs != 0 {
		t.Fatalf("steady-state arena use allocated %v times per run, want 0", allocs)
	}
	_ = sink
}

// TestArenaAllAllocs gates the All iterator alone (blueprint section 4.6:
// each range-over-func iterator is benchmarked for zero allocations): a
// full walk, a walk stopped early, and a nested walk.
func TestArenaAllAllocs(t *testing.T) {
	var a core.Arena[mesh]
	for i := range 100 {
		a.Insert(mesh{vertices: uint32(i)})
	}
	var sink uint32
	allocs := testing.AllocsPerRun(100, func() {
		for _, m := range a.All() {
			sink += m.vertices
		}
		for h, m := range a.All() {
			if m.vertices == 10 {
				sink += h.Slot()
				break
			}
		}
		for range a.All() {
			for _, m := range a.All() {
				sink += m.vertices
				break
			}
		}
	})
	if allocs != 0 {
		t.Fatalf("ranging over Arena.All allocated %v times per run, want 0", allocs)
	}
	_ = sink
}

func BenchmarkArenaAll(b *testing.B) {
	var a core.Arena[mesh]
	for i := range 1024 {
		a.Insert(mesh{vertices: uint32(i)})
	}
	var sink uint32
	for b.Loop() {
		for _, m := range a.All() {
			sink += m.vertices
		}
	}
	_ = sink
}
