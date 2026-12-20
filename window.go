package worlds

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/trogonengine/procedural"
)

// Window holds the terrain patches around something that moves. Unlike
// Patches it has no fixed region: Move names the patches to hold, in any
// shape, and generates only those it does not hold yet. A patch has the
// same samples, normals and seams, bit for bit, as in a Patches of the same
// terrain, seed, size and stamps, whatever the window held before.
//
// Move and Stamp need the Window to themselves; between them the other
// methods may be called from several goroutines.
type Window struct {
	terrain *Terrain
	seed    uint64
	size    int32
	held    map[procedural.Cell]heldPatch
	// stamps are the stamps each patch reads, in row order.
	stamps  map[procedural.Cell][]procedural.Instance
	dirty   map[procedural.Cell]bool // held, with other stamps than it was made from
	epoch   uint64                   // of the last Move
	indices *indices                 // shared with its forks
}

// Patch is the samples of one patch and of the one-metre ring around it. It
// never changes: a Move that regenerates the patch makes another.
type Patch struct{ tile }

// Keep bookkeeping on the window. Two windows can hold the same patch.
type heldPatch struct {
	*Patch
	epoch uint64
}

// At returns the height and biome of the sample at x, z, in world metres.
// Both run from one metre before the patch's lowest corner to one metre
// past its highest.
func (p *Patch) At(x, z int32) (heightCM int32, b Biome) {
	i := (z-p.z0)*p.w + x - p.x0
	return p.height[i], p.biome[i]
}

// Window returns an empty window on patches of size metres, a power of two
// from 2 to 128.
func (t *Terrain) Window(seed uint64, size int32) (*Window, error) {
	if t == nil || t.field == nil {
		return nil, fmt.Errorf("missing terrain")
	}
	if err := checkSize(size); err != nil {
		return nil, err
	}
	return &Window{terrain: t, seed: seed, size: size, held: map[procedural.Cell]heldPatch{},
		stamps: map[procedural.Cell][]procedural.Instance{}, dirty: map[procedural.Cell]bool{}, indices: &indices{}}, nil
}

// Fork returns a window on the same terrain, seed, size and stamps that
// holds those of cells that w, or else the first of sources, can share
// with it, as MoveSharing shares them, and no others. The fork and w share
// nothing that Move or Stamp change: a Move on the fork, which generates
// the rest, may run on another goroutine while w and the sources are in
// use, and a MoveSharing on w can then take the patches from the fork.
func (w *Window) Fork(cells []procedural.Cell, sources ...*Window) *Window {
	f := &Window{terrain: w.terrain, seed: w.seed, size: w.size, held: make(map[procedural.Cell]heldPatch, len(cells)),
		stamps: w.stamps, dirty: map[procedural.Cell]bool{}, indices: w.indices}
	for _, c := range cells {
		p := w.held[c].Patch
		if p == nil || w.dirty[c] {
			p = w.shared(c, sources)
		}
		if p != nil {
			f.held[c] = heldPatch{Patch: p}
		}
	}
	return f
}

// shared returns the patch of c that the first of sources that can share
// it with w holds, or nil.
func (w *Window) shared(c procedural.Cell, sources []*Window) *Patch {
	for _, s := range sources {
		if s == nil || s == w || s.terrain != w.terrain || s.seed != w.seed || s.size != w.size {
			continue
		}
		if p := s.held[c].Patch; p != nil && !s.dirty[c] && slices.Equal(w.stamps[c], s.stamps[c]) {
			return p
		}
	}
	return nil
}

// Levels returns the number of detail levels, as [Patches.Levels].
func (w *Window) Levels() int { return levels(w.size) }

// Len returns the number of patches held.
func (w *Window) Len() int { return len(w.held) }

// Patch returns the samples of a patch, if the window holds it.
func (w *Window) Patch(c procedural.Cell) (*Patch, bool) {
	p, ok := w.held[c]
	return p.Patch, ok
}

// Stamp replaces the previous stamps with s, as [Patches.Stamp], but
// anywhere: a patch that comes into the window later has its stamps too.
// The next Move regenerates the patches held whose stamps changed.
func (w *Window) Stamp(s []Stamp) error {
	in, err := stampInstances(s)
	if err != nil {
		return err
	}
	next := map[procedural.Cell][]procedural.Instance{}
	for _, st := range in {
		// The patches whose samples, ring included, hold the stamp.
		for z := floorDiv(sat(st.Z, -2), w.size); z <= floorDiv(sat(st.Z, 1), w.size); z++ {
			for x := floorDiv(sat(st.X, -2), w.size); x <= floorDiv(sat(st.X, 1), w.size); x++ {
				c := procedural.Cell{X: x, Z: z}
				next[c] = append(next[c], st)
			}
		}
	}
	for c := range w.held {
		if !slices.Equal(w.stamps[c], next[c]) {
			w.dirty[c] = true
		}
	}
	w.stamps = next
	return nil
}

// sat returns a+b, held within int32.
func sat(a, b int32) int32 {
	return int32(min(max(int64(a)+int64(b), math.MinInt32), math.MaxInt32))
}

// Move makes the window hold the patches of cells and no others. It
// generates those it lacks and those stamped since, on workers goroutines,
// or one per CPU when workers is below 1, and returns them in cell order;
// the result does not depend on workers. The patches that stay are not
// evaluated again. On error, including cancellation, the window stays as
// it was.
func (w *Window) Move(ctx context.Context, cells []procedural.Cell, workers int) ([]procedural.Cell, error) {
	added, _, err := w.MoveSharing(ctx, cells, workers, nil)
	return added, err
}

// MoveSharing is Move with read-only sources of immutable patches, tried in
// order. It returns all additions and replacements, and how many patches
// it took from the sources. Only the same terrain, seed, patch size and
// per-cell stamps can share. Either window can drop its reference
// independently after the call.
func (w *Window) MoveSharing(ctx context.Context, cells []procedural.Cell, workers int, sources ...*Window) ([]procedural.Cell, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	reused := 0
	w.epoch++
	var todo []procedural.Cell
	kept := 0
	for _, c := range cells {
		if p := w.held[c]; p.Patch != nil && !w.dirty[c] {
			if p.epoch != w.epoch {
				p.epoch = w.epoch
				w.held[c] = p
				kept++
			}
			continue
		}
		lo, hi := int64(min(c.X, c.Z))*int64(w.size)-1, (int64(max(c.X, c.Z))+1)*int64(w.size)+2
		if lo < math.MinInt32 || hi > math.MaxInt32 {
			return nil, 0, fmt.Errorf("patch %d,%d too close to the int32 limits", c.X, c.Z)
		}
		todo = append(todo, c)
	}
	slices.SortFunc(todo, compareCells)
	todo = slices.Compact(todo)
	needed := todo
	if len(sources) > 0 {
		needed = nil
		for _, c := range todo {
			if w.shared(c, sources) == nil {
				needed = append(needed, c)
			}
		}
		reused = len(todo) - len(needed)
	}
	var made []*Patch
	if len(needed) > 0 {
		var err error
		made, err = w.generate(ctx, needed, workers)
		if err != nil {
			return nil, 0, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	i := 0
	for _, c := range todo {
		var p *Patch
		if i < len(needed) && c == needed[i] {
			p = made[i]
			i++
		} else {
			p = w.shared(c, sources)
		}
		w.held[c] = heldPatch{p, w.epoch}
		delete(w.dirty, c)
	}
	kept += len(todo)
	if len(w.held) != kept {
		for c, p := range w.held {
			if p.epoch != w.epoch {
				delete(w.held, c)
				delete(w.dirty, c)
			}
		}
	}
	return todo, reused, nil
}

func (w *Window) generate(ctx context.Context, todo []procedural.Cell, workers int) ([]*Patch, error) {
	if workers < 1 {
		workers = runtime.GOMAXPROCS(0)
	}
	made, errs := make([]*Patch, len(todo)), make([]error, len(todo))
	var next atomic.Int64
	work := func() {
		for i := next.Add(1) - 1; i < int64(len(todo)); i = next.Add(1) - 1 {
			made[i], errs[i] = w.patch(ctx, todo[i])
		}
	}
	if workers = min(workers, len(todo)); workers == 1 {
		work()
	} else {
		var wg sync.WaitGroup
		for range workers {
			wg.Go(work)
		}
		wg.Wait()
	}
	for i, err := range errs {
		if err != nil {
			return nil, fmt.Errorf("patch %d,%d: %w", todo[i].X, todo[i].Z, err)
		}
	}
	return made, nil
}

func (w *Window) patch(ctx context.Context, c procedural.Cell) (*Patch, error) {
	x0, z0, n := c.X*w.size-1, c.Z*w.size-1, w.size+3
	p := &Patch{tile: tile{x0: x0, z0: z0, w: n, height: make([]int32, 0, n*n), biome: make([]Biome, 0, n*n)}}
	r := procedural.Region{MinX: x0, MinZ: z0, MaxX: x0 + n, MaxZ: z0 + n}
	err := w.terrain.walk(ctx, w.seed, r, w.stamps[c], func(_, _, h int32, b Biome) {
		p.height, p.biome = append(p.height, h), append(p.biome, b)
	})
	return p, err
}

func compareCells(a, b procedural.Cell) int {
	if a.Z != b.Z {
		return int(a.Z) - int(b.Z)
	}
	return int(a.X) - int(b.X)
}

// Mesh builds a patch the window holds, as [Patches.Mesh].
func (w *Window) Mesh(c procedural.Cell, lod int, seams Seams) (Mesh, error) {
	p, ok := w.held[c]
	if !ok {
		return Mesh{}, fmt.Errorf("patch %d,%d outside the window", c.X, c.Z)
	}
	return buildMesh(w.size, c, lod, seams, p.At, w.indices, nil)
}

// MeshInto is Mesh with the vertices in dst, which it grows as needed, for
// a caller that reuses them.
func (w *Window) MeshInto(dst []Vertex, c procedural.Cell, lod int, seams Seams) (Mesh, error) {
	p, ok := w.held[c]
	if !ok {
		return Mesh{}, fmt.Errorf("patch %d,%d outside the window", c.X, c.Z)
	}
	return buildMesh(w.size, c, lod, seams, p.At, w.indices, dst)
}

// Sample returns the generated height and biome at c, without stamps: the
// same as a patch that holds it, for code that needs a few points only.
func (t *Terrain) Sample(seed uint64, c procedural.Cell) (heightCM int32, b Biome, err error) {
	if t == nil || t.field == nil {
		return 0, 0, fmt.Errorf("missing terrain")
	}
	if c.X == math.MaxInt32 || c.Z == math.MaxInt32 {
		return 0, 0, fmt.Errorf("sample %d,%d too close to the int32 limits", c.X, c.Z)
	}
	r := procedural.Region{MinX: c.X, MinZ: c.Z, MaxX: c.X + 1, MaxZ: c.Z + 1}
	err = t.walk(context.Background(), seed, r, nil, func(_, _, h int32, g Biome) { heightCM, b = h, g })
	return heightCM, b, err
}
