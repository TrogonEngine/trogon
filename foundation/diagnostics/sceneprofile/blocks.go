//go:build trogonheap

package sceneprofile

import (
	"reflect"
	"runtime"

	"github.com/trogonengine/trogon/foundation/core"
)

// HeapBlocksEnabled reports whether this build can inspect allocator slots.
const HeapBlocksEnabled = true

type blockCache = runtime.TrogonBlock

func (l *blockList) reset() {
	l.keys, l.unresolved = l.keys[:0], 0
}

func (l *blockList) array(a core.Array) {
	l.note(a.TrogonHeapBlock())
}

func (l *blockList) component(ptr any, last *blockCache) {
	p := reflect.ValueOf(ptr).UnsafePointer()
	// Adjacent values in a column often share a slot. Each cache only
	// lives for one read-only scan, with its store kept alive throughout.
	if last.Contains(p) {
		l.note(*last, true)
		return
	}
	b, ok := runtime.TrogonBlockFor(p)
	l.note(b, ok)
	*last = b
}

// These keys never leave the frame-thread scan. Keep store, interned
// values and decoded resources live through the last lookup.
type blockList struct {
	keys       []runtime.TrogonBlock
	unresolved int
}

func (l *blockList) add(v reflect.Value) {
	l.note(runtime.TrogonBlockFor(v.UnsafePointer()))
}

func (l *blockList) note(b runtime.TrogonBlock, ok bool) {
	if !ok {
		l.unresolved++
		return
	}
	l.keys = append(l.keys, b)
}

func (h *HeapBlocks) include(b runtime.TrogonBlock) {
	h.Count++
	h.Bytes += uint64(b.Bytes)
	if b.MayPack {
		h.MayPackBytes += uint64(b.Bytes)
	}
}

type owners struct {
	first, last int
	component   bool
}

type blockOwners map[runtime.TrogonBlockID]owners

// Visit subjects in order so only two indices per block are needed.
// The second distinct subject makes the first one's reference shared too.
// A third or later visit never charges the scene for that block again.
func (seen blockOwners) visitObject(r *Snapshot, i int, components blockList, links []*sharedPayload) {
	h := &r.Objects[i].Heap
	visit := func(l blockList, component bool) {
		h.UnresolvedRefs += l.unresolved
		for _, b := range l.keys {
			key := b.ID()
			o, ok := seen[key]
			if ok && o.last == i {
				continue
			}
			h.include(b)
			if component {
				h.ComponentBytes += uint64(b.Bytes)
				if !o.component {
					r.Heap.ComponentBytes += uint64(b.Bytes)
					o.component = true
				}
			}
			if !ok {
				r.Heap.include(b)
				seen[key] = owners{i, i, o.component}
				continue
			}
			if o.first == o.last {
				r.Heap.SharedBytes += uint64(b.Bytes)
				r.Objects[o.first].Heap.SharedBytes += uint64(b.Bytes)
			}
			h.SharedBytes += uint64(b.Bytes)
			seen[key] = owners{o.first, i, o.component}
		}
	}
	// Account for components first, even if an asset also reaches their pool.
	visit(components, true)
	for _, p := range links {
		visit(p.blocks, false)
	}
	r.Heap.UnresolvedRefs += h.UnresolvedRefs
}
