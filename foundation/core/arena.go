package core

import (
	"iter"
	"math"
)

// Arena pages hold a fixed number of items so that growing an arena never
// moves an item that is already stored.
const (
	arenaPageBits = 10
	arenaPageSize = 1 << arenaPageBits
	arenaPageMask = arenaPageSize - 1
)

// Handle identifies one item in an [Arena]. It packs a 32-bit slot index and
// a 32-bit generation into a uint64, so it holds no pointer and can be stored
// in components, frame packets and files.
//
// The zero Handle refers to nothing. A handle goes stale when its item is
// removed: the slot's generation moves on, so a stale handle never resolves
// to whatever is stored in the slot later.
type Handle[T any] uint64

func makeHandle[T any](slot, generation uint32) Handle[T] {
	return Handle[T](uint64(generation)<<32 | uint64(slot))
}

// Slot returns the handle's slot index.
func (h Handle[T]) Slot() uint32 { return uint32(h) }

// Generation returns the handle's generation. Live handles have an odd
// generation.
func (h Handle[T]) Generation() uint32 { return uint32(h >> 32) }

// IsZero reports whether h is the zero Handle, which refers to nothing.
func (h Handle[T]) IsZero() bool { return h == 0 }

// arenaPage stores items next to their bookkeeping. When T holds no pointers
// the whole page is pointer-free and the garbage collector does not scan it.
type arenaPage[T any] struct {
	items [arenaPageSize]T
	// gens holds each slot's generation. A slot is live when its generation
	// is odd: inserting and removing each add one.
	gens [arenaPageSize]uint32
	// next links free slots: the slot after this one in the free list, stored
	// as slot+1 so that zero means "end of list".
	next [arenaPageSize]uint32
}

// Arena stores items of one type in fixed-size pages and hands out
// generational [Handle] values for them.
//
// Pointers returned by [Arena.Get] and [Arena.All] stay valid until the item
// is removed: growth adds pages and never moves existing items. Slots are
// reused after removal, with a new generation. A slot whose generation would
// wrap around is retired instead of reused.
//
// The zero Arena is empty and ready to use. An Arena is not synchronized:
// one goroutine may mutate it, or any number may read it, but not both at
// once.
type Arena[T any] struct {
	pages   []*arenaPage[T]
	used    uint32 // slots handed out at least once
	free    uint32 // head of the free list as slot+1; 0 when empty
	live    int
	retired int
}

// Insert stores v and returns its handle. It panics if the arena has used
// all 2^32-1 slots, which is a programmer error.
func (a *Arena[T]) Insert(v T) Handle[T] {
	var slot uint32
	if a.free != 0 {
		slot = a.free - 1
		a.free = a.pages[slot>>arenaPageBits].next[slot&arenaPageMask]
	} else {
		if a.used == math.MaxUint32 {
			panic("core: arena is full")
		}
		slot = a.used
		if int(slot>>arenaPageBits) == len(a.pages) {
			a.pages = append(a.pages, new(arenaPage[T]))
		}
		a.used++
	}
	p, i := a.pages[slot>>arenaPageBits], slot&arenaPageMask
	p.gens[i]++ // even to odd: the slot is live
	p.items[i] = v
	a.live++
	return makeHandle[T](slot, p.gens[i])
}

// Get returns a pointer to the item h refers to. It returns nil and false
// for the zero handle, a stale handle, or a handle from another arena that
// does not happen to match.
func (a *Arena[T]) Get(h Handle[T]) (*T, bool) {
	slot := h.Slot()
	if slot >= a.used {
		return nil, false
	}
	p, i := a.pages[slot>>arenaPageBits], slot&arenaPageMask
	if gen := p.gens[i]; gen != h.Generation() || gen&1 == 0 {
		return nil, false
	}
	return &p.items[i], true
}

// Contains reports whether h refers to a live item.
func (a *Arena[T]) Contains(h Handle[T]) bool {
	_, ok := a.Get(h)
	return ok
}

// Remove deletes the item h refers to and reports whether there was one.
// The item's storage is zeroed, so anything it pointed to can be collected.
// Every handle to the item is stale afterwards.
func (a *Arena[T]) Remove(h Handle[T]) bool {
	if _, ok := a.Get(h); !ok {
		return false
	}
	slot := h.Slot()
	p, i := a.pages[slot>>arenaPageBits], slot&arenaPageMask
	var zero T
	p.items[i] = zero
	a.live--
	if p.gens[i] == math.MaxUint32 {
		// The next generation would wrap and could match an old handle, so
		// the slot is retired: marked dead and kept off the free list.
		p.gens[i] = 0
		a.retired++
		return true
	}
	p.gens[i]++ // odd to even: the slot is free
	p.next[i] = a.free
	a.free = slot + 1
	return true
}

// Len returns the number of live items.
func (a *Arena[T]) Len() int { return a.live }

// Retired returns the number of slots taken out of use because their
// generation would have wrapped.
func (a *Arena[T]) Retired() int { return a.retired }

// All iterates over the live items in slot order, which is the same on every
// run for the same sequence of inserts and removes.
//
// The loop body may remove the current item or any other. Items inserted
// during the loop may or may not be visited.
func (a *Arena[T]) All() iter.Seq2[Handle[T], *T] {
	return func(yield func(Handle[T], *T) bool) {
		for slot := uint32(0); slot < a.used; slot++ {
			p, i := a.pages[slot>>arenaPageBits], slot&arenaPageMask
			gen := p.gens[i]
			if gen&1 == 0 {
				continue
			}
			if !yield(makeHandle[T](slot, gen), &p.items[i]) {
				return
			}
		}
	}
}
