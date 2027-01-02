package worlds

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
)

func newWindow(t testing.TB, seed uint64, size int32) *Window {
	t.Helper()
	g, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	w, err := g.Window(seed, size)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func move(t testing.TB, w *Window, workers int, cells ...procedural.Cell) []procedural.Cell {
	t.Helper()
	made, err := w.Move(context.Background(), cells, workers)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func square(c procedural.Cell, r int32) []procedural.Cell {
	var out []procedural.Cell
	for z := c.Z - r; z <= c.Z+r; z++ {
		for x := c.X - r; x <= c.X+r; x++ {
			out = append(out, procedural.Cell{X: x, Z: z})
		}
	}
	return out
}

// sameAsFixed compares every patch the window holds with the fixed
// patches: samples and ring, and meshes at mixed levels, bit for bit.
func sameAsFixed(t *testing.T, w *Window, p *Patches, rnd *rand.Rand) {
	t.Helper()
	for c, held := range w.held {
		for z := c.Z*w.size - 1; z <= (c.Z+1)*w.size+1; z++ {
			for x := c.X*w.size - 1; x <= (c.X+1)*w.size+1; x++ {
				h, b := held.At(x, z)
				if fh, fb := p.sample(x, z); h != fh || b != fb {
					t.Fatalf("patch %v at %d,%d: %d %v, fixed %d %v", c, x, z, h, b, fh, fb)
				}
			}
		}
		for lod := range w.Levels() {
			s := Seams{rnd.IntN(w.Levels()), rnd.IntN(w.Levels()), rnd.IntN(w.Levels()), rnd.IntN(w.Levels())}
			m, err := w.Mesh(c, lod, s)
			if err != nil {
				t.Fatal(err)
			}
			f := mesh(t, p, c, lod, s)
			if !slices.Equal(m.Indices, f.Indices) || !slices.EqualFunc(m.Vertices, f.Vertices, func(a, b Vertex) bool { return bitsOf(a) == bitsOf(b) }) {
				t.Fatalf("patch %v level %d seams %v: mesh differs from the fixed one", c, lod, s)
			}
		}
	}
}

// A window that wanders holds what a fixed Patches holds there, with and
// without roads, evaluates each patch that comes in once and leaves those
// that stay alone.
func TestWindowMatchesPatches(t *testing.T) {
	g, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	roads, err := g.Roads(DefaultRoadConfig())
	if err != nil {
		t.Fatal(err)
	}
	net, err := roads.Generate(context.Background(), 42, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int32{8, 32} {
		for _, stamped := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dm/roads=%v", size, stamped), func(t *testing.T) {
				fixed := generate(t, 42, size, procedural.Region{MinX: -128, MinZ: -128, MaxX: 128, MaxZ: 128}, 0)
				w := newWindow(t, 42, size)
				if stamped {
					if err := fixed.Stamp(net.Stamps()); err != nil {
						t.Fatal(err)
					}
					if _, err := fixed.Update(context.Background(), 0); err != nil {
						t.Fatal(err)
					}
					if err := w.Stamp(net.Stamps()); err != nil {
						t.Fatal(err)
					}
				}
				rnd := rand.New(rand.NewPCG(1, uint64(size)))
				at := procedural.Cell{}
				for step := range 12 {
					want := square(at, 1)
					had := map[procedural.Cell]*Patch{}
					for _, c := range want {
						if p, ok := w.Patch(c); ok {
							had[c] = p
						}
					}
					rnd.Shuffle(len(want), func(i, j int) { want[i], want[j] = want[j], want[i] })
					made := move(t, w, 1+step%4, want...)
					if w.Len() != 9 || len(made) != 9-len(had) || !slices.IsSortedFunc(made, compareCells) {
						t.Fatalf("at %v: holds %d, made %v, kept %d", at, w.Len(), made, len(had))
					}
					for c, p := range had {
						if now, _ := w.Patch(c); now != p {
							t.Fatalf("patch %v stayed and was made again", c)
						}
					}
					sameAsFixed(t, w, fixed, rnd)
					at.X = min(max(at.X+rnd.Int32N(3)-1, -2), 1)
					at.Z = min(max(at.Z+rnd.Int32N(3)-1, -2), 1)
				}
			})
		}
	}
}

// New stamps regenerate exactly the patches held that read one, old or
// new, and patches that come in later have theirs.
func TestWindowStamp(t *testing.T) {
	w := newWindow(t, 7, 8)
	move(t, w, 0, square(procedural.Cell{}, 1)...)
	before, _ := w.Patch(procedural.Cell{X: -1, Z: -1})
	// On the corner of four patches; inside one and in the ring of the next,
	// which reads from x = 7; and outside the window.
	stamps := []Stamp{{Cell: procedural.Cell{X: 0, Z: 0}, HeightCM: 900}, {Cell: procedural.Cell{X: 7, Z: 4}, HeightCM: -50, Path: true},
		{Cell: procedural.Cell{X: 1000, Z: 1000}, HeightCM: 1234}}
	if err := w.Stamp(stamps); err != nil {
		t.Fatal(err)
	}
	if p, _ := w.Patch(procedural.Cell{X: -1, Z: -1}); p != before {
		t.Error("Stamp changed a patch before the Move")
	}
	made := move(t, w, 0, square(procedural.Cell{}, 1)...)
	want := []procedural.Cell{{X: -1, Z: -1}, {X: 0, Z: -1}, {X: -1, Z: 0}, {X: 0, Z: 0}, {X: 1, Z: 0}}
	if !slices.Equal(made, want) {
		t.Fatalf("remade %v, want %v", made, want)
	}
	for _, c := range want[:4] {
		p, _ := w.Patch(c)
		if h, b := p.At(0, 0); h != 900 || b != Path { // the corridor runs along z = 0
			t.Errorf("patch %v has %d %v on the stamp", c, h, b)
		}
	}
	p, _ := w.Patch(procedural.Cell{X: 1, Z: 0})
	if h, b := p.At(7, 4); h != -50 || b != Path {
		t.Errorf("the ring of 1,0 has %d %v on the stamp", h, b)
	}
	far := procedural.Cell{X: 125, Z: 125}
	if made := move(t, w, 0, far); len(made) != 1 || w.Len() != 1 {
		t.Fatalf("made %v, holds %d", made, w.Len())
	}
	p, _ = w.Patch(far)
	if h, _ := p.At(1000, 1000); h != 1234 {
		t.Errorf("a patch that came in later has %d on the stamp", h)
	}
	if err := w.Stamp(nil); err != nil {
		t.Fatal(err)
	}
	if made := move(t, w, 0, far); len(made) != 1 {
		t.Errorf("taking the stamps away remade %v", made)
	}
}

func TestWindowErrors(t *testing.T) {
	g, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int32{0, -8, 1, 3, 256} {
		if _, err := g.Window(1, size); err == nil {
			t.Errorf("accepted patches of %d m", size)
		}
	}
	if _, err := (*Terrain)(nil).Window(1, 8); err == nil {
		t.Error("accepted no terrain")
	}
	if _, _, err := (*Terrain)(nil).Sample(1, procedural.Cell{}); err == nil {
		t.Error("sampled no terrain")
	}
	w := newWindow(t, 1, 32)
	move(t, w, 0, procedural.Cell{})
	if _, err := w.Mesh(procedural.Cell{X: 1}, 0, Seams{}); err == nil {
		t.Error("made the mesh of a patch outside the window")
	}
	if _, err := w.Mesh(procedural.Cell{}, 6, Seams{}); err == nil {
		t.Error("made a mesh at a level there is not")
	}
	if err := w.Stamp([]Stamp{{}, {}}); err == nil {
		t.Error("accepted a cell stamped twice")
	}
	for _, c := range []procedural.Cell{{X: math.MaxInt32 / 32}, {Z: math.MinInt32 / 32}, {X: math.MinInt32, Z: math.MaxInt32}} {
		if _, err := w.Move(context.Background(), []procedural.Cell{c}, 1); err == nil {
			t.Errorf("accepted patch %v", c)
		}
	}
	if err := w.Stamp([]Stamp{{Cell: procedural.Cell{X: math.MinInt32, Z: math.MaxInt32}}}); err != nil {
		t.Errorf("refused a stamp at the edge of the world: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := w.Move(ctx, nil, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled eviction gives %v", err)
	}
	for _, workers := range []int{1, 4} {
		if _, err := w.Move(ctx, square(procedural.Cell{X: 9}, 1), workers); !errors.Is(err, context.Canceled) {
			t.Errorf("a cancelled move gives %v", err)
		}
	}
	if _, ok := w.Patch(procedural.Cell{}); !ok || w.Len() != 1 {
		t.Error("a failed move changed the window")
	}
}

func TestWindowIdleAllocates(t *testing.T) {
	w := newWindow(t, 1, 32)
	cells := square(procedural.Cell{}, 2)
	move(t, w, 0, cells...)
	if n := testing.AllocsPerRun(20, func() { move(t, w, 0, cells...) }); n != 0 {
		t.Errorf("a move that changes nothing allocates %v times", n)
	}
}

func TestTerrainSample(t *testing.T) {
	p := generate(t, 5, 16, procedural.Region{MinX: -16, MinZ: -16, MaxX: 16, MaxZ: 16}, 0)
	for z := int32(-16); z <= 16; z++ {
		for x := int32(-16); x <= 16; x++ {
			h, b, err := p0(t).Sample(5, procedural.Cell{X: x, Z: z})
			if fh, fb := p.sample(x, z); err != nil || h != fh || b != fb {
				t.Fatalf("at %d,%d: %d %v %v, want %d %v", x, z, h, b, err, fh, fb)
			}
		}
	}
	if _, _, err := p0(t).Sample(5, procedural.Cell{X: math.MaxInt32}); err == nil {
		t.Error("sampled at the int32 limit")
	}
}

func p0(t *testing.T) *Terrain {
	g, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func ExampleTerrain_Window() {
	t, err := New(DefaultConfig())
	if err != nil {
		panic(err)
	}
	w, err := t.Window(42, 32)
	if err != nil {
		panic(err)
	}
	// A window of two patches follows a player along X.
	for x := range int32(3) {
		made, err := w.Move(context.Background(), []procedural.Cell{{X: x}, {X: x + 1}}, 0)
		if err != nil {
			panic(err)
		}
		fmt.Println("generated", made)
	}
	// Output:
	// generated [{0 0} {1 0}]
	// generated [{2 0}]
	// generated [{3 0}]
}

// One step of a 5 by 5 window across a patch edge: five new patches.
func BenchmarkWindowMove(b *testing.B) {
	for _, workers := range []int{1, 0} {
		b.Run(fmt.Sprintf("workers=%d", workers), func(b *testing.B) {
			w := newWindow(b, 42, 32)
			cells := square(procedural.Cell{}, 2)
			move(b, w, 0, cells...)
			b.ReportAllocs()
			for b.Loop() {
				for i := range cells {
					cells[i].X++
				}
				move(b, w, workers, cells...)
			}
		})
	}
}

func BenchmarkWindowMesh(b *testing.B) {
	w := newWindow(b, 42, 32)
	move(b, w, 0, procedural.Cell{})
	b.ReportAllocs()
	for b.Loop() {
		if _, err := w.Mesh(procedural.Cell{}, 0, Seams{}); err != nil {
			b.Fatal(err)
		}
	}
}

// Patches blend the lattice corners themselves; they must get what the
// graph gets sample by sample, and what Walk exports.
func TestPatchesMatchGraph(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PathZ, cfg.PathHeightCM = -13, 400
	g, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	m, err := procedural.Compile([]procedural.Node{{ID: "moisture", Eval: lattice(driest, wettest)}}, "moisture")
	if err != nil {
		t.Fatal(err)
	}
	r := procedural.Region{MinX: -61, MinZ: -35, MaxX: 40, MaxZ: 22}
	for seed := range uint64(5) {
		wet := map[procedural.Cell]int64{}
		if err := m.Walk(context.Background(), seed, r, func(x, z int32, v []int64) error {
			wet[procedural.Cell{X: x, Z: z}] = v[0]
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := g.Walk(context.Background(), seed, r, func(c Cell) error {
			at := procedural.Cell{X: c.X, Z: c.Z}
			h, b, err := g.Sample(seed, at)
			if want := classify(c.HeightCM, wet[at], c.Material == "path"); err != nil || int64(h) != c.HeightCM || b != want {
				return fmt.Errorf("seed %d at %v: %d %v %v, want %d %v", seed, at, h, b, err, c.HeightCM, want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWindowSharing(t *testing.T) {
	a := newWindow(t, 2, 16)
	b, err := a.terrain.Window(a.seed, 16)
	if err != nil {
		t.Fatal(err)
	}
	c := procedural.Cell{}
	move(t, a, 1, c)
	saved, _ := a.Patch(c)
	share := func(want int) {
		t.Helper()
		todo, n, err := b.MoveSharing(t.Context(), []procedural.Cell{c, c}, 1, a)
		if err != nil || len(todo) != 1 || n != want {
			t.Fatal(todo, n, err)
		}
		if p, _ := b.Patch(c); (p == saved) != (want == 1) {
			t.Fatal("unexpected shared sample")
		}
	}
	share(1)
	move(t, a, 1)
	if p, ok := b.Patch(c); !ok || p != saved {
		t.Fatal("other window lost its reference")
	}
	move(t, a, 1, c)
	saved, _ = a.Patch(c)
	if err := b.Stamp([]Stamp{{Cell: c, HeightCM: 9123}}); err != nil {
		t.Fatal(err)
	}
	share(0)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := b.MoveSharing(ctx, nil, 1, a); !errors.Is(err, context.Canceled) || b.Len() != 1 {
		t.Fatal("cancel changed window")
	}
	if err := b.Stamp(nil); err != nil {
		t.Fatal(err)
	}
	share(1)
	b, _ = a.terrain.Window(a.seed+1, 16)
	share(0)
}

// A fork takes what its window and sources can share, generates the rest
// on another goroutine while they move on, and gives it all back to its
// window without generating again.
func TestWindowFork(t *testing.T) {
	a := newWindow(t, 7, 16)
	src, _ := a.terrain.Window(7, 16)
	move(t, a, 1, square(procedural.Cell{}, 1)...)
	move(t, src, 1, procedural.Cell{X: 2})
	other, _ := a.terrain.Window(8, 16) // another seed: never shared
	move(t, other, 1, procedural.Cell{X: 3})
	cells := square(procedural.Cell{X: 2}, 1)
	f := a.Fork(cells, other, src)
	if f.Len() != 4 { // x=1 from a, 2,0 from src
		t.Fatalf("the fork holds %d patches, want 4", f.Len())
	}
	if p, _ := f.Patch(procedural.Cell{X: 2}); p == nil || p != func() *Patch { q, _ := src.Patch(procedural.Cell{X: 2}); return q }() {
		t.Fatal("the fork did not share the source's patch")
	}
	done := make(chan error)
	go func() {
		_, err := f.Move(t.Context(), cells, 2)
		done <- err
	}()
	move(t, a, 1, square(procedural.Cell{X: -2}, 1)...) // a moves on meanwhile
	move(t, src, 1, procedural.Cell{X: 5})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	added, reused, err := a.MoveSharing(t.Context(), cells, 1, src, f)
	if err != nil || reused != len(added) || len(added) != 9 {
		t.Fatalf("%d of %d patches shared, err %v", reused, len(added), err)
	}
	fixed, err := a.terrain.Patches(7, 16, procedural.Region{MinX: 0, MinZ: -16, MaxX: 64, MaxZ: 32})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixed.Update(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	sameAsFixed(t, a, fixed, rand.New(rand.NewPCG(1, 2)))
}

// MeshInto builds what Mesh builds in the buffer it is given.
func TestWindowMeshInto(t *testing.T) {
	w := newWindow(t, 3, 16)
	c := procedural.Cell{X: -1, Z: 2}
	move(t, w, 1, c)
	buf := make([]Vertex, 0, 17*17)
	for lod := range w.Levels() {
		want, err := w.Mesh(c, lod, Seams{lod, lod + 1, lod, lod})
		if err != nil {
			continue // no coarser neighbour at the last level
		}
		got, err := w.MeshInto(buf, c, lod, Seams{lod, lod + 1, lod, lod})
		if err != nil || !slices.Equal(got.Vertices, want.Vertices) || !slices.Equal(got.Indices, want.Indices) || &got.Vertices[0] != &buf[:1][0] {
			t.Fatalf("level %d: MeshInto differs from Mesh or did not use the buffer (%v)", lod, err)
		}
	}
}
