package core

// ChunkBuffers collects what the chunks of a parallel loop produce, one
// buffer per chunk, and hands the items back in chunk order. The merged
// sequence is therefore the one a serial loop over [0, n) would have
// produced, whichever worker ran which chunk and in whatever order.
//
//	out.Reset(n, 256)
//	pool.For(n, 256, s.cull) // s.cull: buf := out.Chunk(lo); *buf = append(*buf, ...)
//	visible = out.AppendTo(visible[:0])
//
// Buffers keep their capacity between loops, so a ChunkBuffers that lives
// across frames stops allocating once it has seen its largest frame. Reset
// truncates the buffers without clearing them: an item type that holds
// pointers keeps what it points to alive until it is overwritten.
//
// The zero ChunkBuffers is ready for Reset. Reset and AppendTo are for the
// goroutine that runs the loop; during the loop each chunk touches only its
// own buffer.
type ChunkBuffers[T any] struct {
	chunkSize int
	slots     []chunkSlot[T]
}

// chunkSlot is one chunk's buffer, padded so that two workers appending to
// neighbouring chunks do not write to the same cache line.
type chunkSlot[T any] struct {
	buf []T
	_   [cacheLinePad - 24]byte
}

// Reset prepares one empty buffer for each chunk of a loop over [0, n) with
// the given chunk size, which must be the values passed to [Pool.For]. It
// panics if chunkSize is not positive.
func (b *ChunkBuffers[T]) Reset(n, chunkSize int) {
	chunks := ChunkCount(n, chunkSize)
	b.chunkSize = chunkSize
	if chunks <= cap(b.slots) {
		// Slots beyond the old length still hold buffers from larger loops.
		b.slots = b.slots[:chunks]
	} else {
		b.slots = b.slots[:cap(b.slots)]
		b.slots = append(b.slots, make([]chunkSlot[T], chunks-len(b.slots))...)
	}
	for i := range b.slots {
		b.slots[i].buf = b.slots[i].buf[:0]
	}
}

// Chunks returns the number of chunks the buffers were last Reset for.
func (b *ChunkBuffers[T]) Chunks() int { return len(b.slots) }

// Chunk returns the buffer of the chunk that starts at lo. A chunk function
// calls it once with its own lo and appends through the pointer:
//
//	buf := out.Chunk(lo)
//	for i := lo; i < hi; i++ {
//	    if keep(i) {
//	        *buf = append(*buf, item(i))
//	    }
//	}
func (b *ChunkBuffers[T]) Chunk(lo int) *[]T {
	return &b.slots[lo/b.chunkSize].buf
}

// Len returns the number of items in all buffers.
func (b *ChunkBuffers[T]) Len() int {
	total := 0
	for i := range b.slots {
		total += len(b.slots[i].buf)
	}
	return total
}

// AppendTo appends every buffer's items to dst in chunk order and returns
// the extended slice.
func (b *ChunkBuffers[T]) AppendTo(dst []T) []T {
	for i := range b.slots {
		dst = append(dst, b.slots[i].buf...)
	}
	return dst
}
