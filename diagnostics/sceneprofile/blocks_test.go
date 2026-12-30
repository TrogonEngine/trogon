//go:build trogonheap

package sceneprofile

import (
	"reflect"
	"runtime"
	"testing"
)

func TestAllocatorBlocksDisjointViews(t *testing.T) {
	buf := make([]byte, 1025)
	a, b, c := ownedBlob(buf[:1:1]), ownedBlob(buf[1024:]), ownedBlob(buf[20:40:40])
	b.item.Asset = "tail"
	c.item.Asset = "middle"
	runtime.GC()
	block, ok := runtime.TrogonBlockFor(reflect.ValueOf(buf).UnsafePointer())
	if !ok || block.Bytes < 1025 {
		t.Fatal("missing backing slot")
	}
	size := uint64(block.Bytes)
	s := snapshotWith(make([]Object, 3), []*sharedPayload{a, c}, []*sharedPayload{b}, []*sharedPayload{ownedBlob(buf[10:11:11])})
	if s.SharedBytes != 0 || s.Heap.Count != 5 || s.Heap.SharedBytes != size {
		t.Fatalf("disjoint views: storage=%+v", s.Storage)
	}
	sum := s.Heap.SharedBytes
	for i, o := range s.Objects {
		if o.Heap.SharedBytes != size || o.Heap.Count != []int{3, 2, 2}[i] {
			t.Fatal(i, o.Heap)
		}
		sum += o.Heap.Bytes - o.Heap.SharedBytes
	}
	if sum != s.Heap.Bytes || Compare(&s.Objects[0], &s.Objects[1], "blocks", false) >= 0 {
		t.Fatal(sum, s.Heap)
	}
}

func TestAllocatorBlocksOneSubject(t *testing.T) {
	buf := make([]byte, 32769)
	a, b := ownedBlob(buf[:8:8]), ownedBlob(buf[6:])
	s := snapshotWith(make([]Object, 1), []*sharedPayload{a, b, a})
	if s.Heap.Count != 3 || s.Heap.SharedBytes != 0 || s.Heap != s.Objects[0].Heap || s.Heap.Bytes < s.SceneRAM {
		t.Fatal(s.Storage, s.Objects[0])
	}
}

func TestAllocatorBlocksWithoutHeap(t *testing.T) {
	var l blockList
	l.add(reflect.ValueOf("static"))
	l.note(runtime.TrogonBlock{}, false)
	if len(l.keys) != 0 || l.unresolved != 2 {
		t.Fatal("unmapped references must not contribute bytes")
	}
}

func TestAllocatorComponentPool(t *testing.T) {
	buf := make([]byte, 32769)
	payload := ownedBlob(buf[:1:1])
	// Asset first, then two subjects with component views inside that block.
	m := sceneMemory{links: make([][]*sharedPayload, 3)}
	components := make([]blockList, 3)
	m.link(0, payload)
	m.link(1, payload)
	for _, i := range []int{1, 1, 2} {
		components[i].add(reflect.ValueOf(&buf[32*i]))
	}
	b, ok := runtime.TrogonBlockFor(reflect.ValueOf(buf).UnsafePointer())
	s := m.snapshot(make([]Object, 3), components...)
	size := uint64(b.Bytes)
	if !ok || s.Heap.Count != 2 || s.Heap.ComponentBytes != size || s.Objects[0].Heap.ComponentBytes != 0 ||
		s.Objects[1].Heap.ComponentBytes != size || s.Objects[2].Heap.ComponentBytes != size || s.Objects[2].Heap.SharedBytes != size {
		t.Fatal(s.Heap, s.Objects)
	}
}

// Returning the backing store forces heap allocation, even when the
// compiler would place both local buffers directly on the stack.
//
//go:noinline
func heapBuffer(n int) []byte { return make([]byte, n) }

func TestBlockIdentityAndInteriorHit(t *testing.T) {
	b1, b2 := heapBuffer(65536), heapBuffer(65536)
	p1 := reflect.ValueOf(b1).UnsafePointer()
	p2 := reflect.ValueOf(b2).UnsafePointer()
	a, ok1 := runtime.TrogonBlockFor(p1)
	b, ok2 := runtime.TrogonBlockFor(p2)
	end := reflect.ValueOf(b1[65535:]).UnsafePointer()
	if !ok1 || !ok2 || a.ID() == b.ID() || !a.Contains(p1) || !a.Contains(end) || a.Contains(p2) || a.Contains(nil) || (runtime.TrogonBlock{}).Contains(p1) {
		t.Fatalf("heap %v %v, different %v, first %v, interior %v, second %v, nil %v, zero %v", ok1, ok2, a.ID() != b.ID(), a.Contains(p1), a.Contains(end), a.Contains(p2), a.Contains(nil), (runtime.TrogonBlock{}).Contains(p1))
	}
	runtime.KeepAlive(b1)
	runtime.KeepAlive(b2)
}
