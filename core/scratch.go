package core

import (
	"reflect"
	"sync"
)

// Each page is an ordinary typed slice, so the GC sees pointer fields and
// growing the arena never relocates a slice handed out earlier in the frame.
// The lock protects reservations only. Frame and world boundaries are serial.
type scratchArena struct {
	mu    sync.Mutex
	types map[reflect.Type]scratchPages
	used  bool
}

type scratchPages interface{ reset() }
type pages[T any] struct {
	blocks   [][]T
	current  int
	pageSize int
}

func (a *scratchArena) take[T any](n int) []T {
	if n < 0 {
		panic("core: negative scratch length")
	}
	if n == 0 {
		return nil
	}
	t := reflect.TypeFor[T]()
	if t.Size() == 0 {
		return make([]T, n)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.used = true
	p, ok := a.types[t].(*pages[T])
	if !ok {
		if a.types == nil {
			a.types = make(map[reflect.Type]scratchPages)
		}
		p = &pages[T]{pageSize: max(1, 4096/int(t.Size()))}
		a.types[t] = p
	}
	for p.current < len(p.blocks) {
		b := p.blocks[p.current]
		if n <= cap(b)-len(b) {
			end := len(b) + n
			p.blocks[p.current] = b[:end]
			return b[len(b):end:end]
		}
		p.current++
	}
	b := make([]T, n, max(n, p.pageSize))
	p.blocks = append(p.blocks, b)
	return b[:n:n]
}

// Keep at most 1 MiB of pages per type across frames. Drop large spikes
// without clearing them: no page that is dropped will be handed out again.
func (p *pages[T]) reset() {
	keep := (1 << 20) / int(reflect.TypeFor[T]().Size())
	out := p.blocks[:0]
	for _, b := range p.blocks {
		if cap(b) > keep {
			continue
		}
		keep -= cap(b)
		clear(b)
		out = append(out, b[:0])
	}
	clear(p.blocks[len(out):])
	p.blocks, p.current = out, 0
}

func (a *scratchArena) reset() {
	if !a.used {
		return
	}
	for _, p := range a.types {
		p.reset()
	}
	a.used = false
}

func (a *scratchArena) release() {
	a.types = nil
	a.used = false
}

// FrameSlice returns n zero values. Slices from update remain valid through
// drawing until the next update. Draw slices expire at the next draw or
// update, whichever comes first. Never retain them across that boundary.
// Parallel systems may reserve independent slices.
func (a *App) FrameSlice[T any](n int) []T {
	if a.frame.updating {
		return a.frame.updateScratch.take[T](n)
	}
	if a.frame.drawing {
		return a.frame.drawScratch.take[T](n)
	}
	panic("core: FrameSlice outside a frame")
}

// FrameSlice reserves temporary storage in the active frame half.
func (c *SystemCtx) FrameSlice[T any](n int) []T {
	return c.app.FrameSlice[T](n)
}

// SceneSlice returns n zero values owned by this world's current epoch.
// Release all references before Restarted or destruction. Use FrameSlice
// instead for per-frame temporaries; scene storage accumulates until restart.
func (w *World) SceneSlice[T any](n int) []T {
	if !w.alive {
		panic("core: SceneSlice on a destroyed world")
	}
	return w.scratch.take[T](n)
}
