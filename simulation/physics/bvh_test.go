package physics

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// boxes returns n axis-aligned boxes of half extents half, box i centred
// at at(i).
func boxes(n int, at func(i int) vec3, half vec3) []shape {
	out := make([]shape, n)
	for i := range out {
		out[i] = boxShape(byte(i+1), at(i), half, ident())
	}
	return out
}

func bruteOverlap(shapes []shape, lo, hi vec3) []int32 {
	var want []int32
	for i := range shapes {
		if overlaps(lo, hi, shapes[i].lo, shapes[i].hi) {
			want = append(want, int32(i))
		}
	}
	return want
}

func sortedOverlap(t *bvh, shapes []shape, lo, hi vec3) []int32 {
	got := t.overlap(shapes, lo, hi, nil)
	slices.Sort(got)
	return got
}

// checkTree checks what the traversal relies on: every shape is in exactly
// one leaf of at most bvhLeaf shapes, and every node's bounds hold its
// children's and its shapes'.
func checkTree(t *testing.T, tree *bvh, shapes []shape) {
	t.Helper()
	if len(shapes) == 0 {
		if len(tree.nodes) != 0 || len(tree.idx) != 0 {
			t.Fatalf("empty tree has %d nodes, %d indices", len(tree.nodes), len(tree.idx))
		}
		return
	}
	contains := func(lo, hi, ilo, ihi vec3) bool {
		for k := range 3 {
			if ilo[k] < lo[k] || ihi[k] > hi[k] {
				return false
			}
		}
		return true
	}
	seen := make([]int, len(shapes))
	reached := make([]bool, len(tree.nodes))
	var walk func(i int32)
	walk = func(i int32) {
		reached[i] = true
		n := &tree.nodes[i]
		if n.left < 0 {
			if n.right >= 0 || n.count < 1 || n.count > bvhLeaf {
				t.Fatalf("leaf %d: %+v", i, *n)
			}
			for _, s := range tree.idx[n.first : n.first+n.count] {
				seen[s]++
				if !contains(n.lo, n.hi, shapes[s].lo, shapes[s].hi) {
					t.Fatalf("leaf %d does not hold shape %d", i, s)
				}
			}
			return
		}
		if n.count != 0 || n.right < 0 {
			t.Fatalf("inner node %d: %+v", i, *n)
		}
		for _, c := range [2]int32{n.left, n.right} {
			if c <= i {
				t.Fatalf("node %d has child %d before it", i, c)
			}
			if !contains(n.lo, n.hi, tree.nodes[c].lo, tree.nodes[c].hi) {
				t.Fatalf("node %d does not hold child %d", i, c)
			}
			walk(c)
		}
	}
	walk(0)
	for s, k := range seen {
		if k != 1 {
			t.Fatalf("shape %d is in %d leaves", s, k)
		}
	}
	for i, ok := range reached {
		if !ok {
			t.Fatalf("node %d is not reachable", i)
		}
	}
}

func TestBVHEmpty(t *testing.T) {
	var tree bvh
	tree.build(nil)
	checkTree(t, &tree, nil)
	out := []int32{7}
	if got := tree.overlap(nil, vec3{-1e9, -1e9, -1e9}, vec3{1e9, 1e9, 1e9}, out); !slices.Equal(got, []int32{7}) {
		t.Fatalf("empty tree overlap = %v", got)
	}

	// A tree rebuilt with fewer shapes forgets the old ones.
	shapes := randomShapes(rand.New(rand.NewPCG(5, 6)), 100)
	tree.build(shapes)
	tree.build(nil)
	if got := tree.overlap(nil, vec3{-1e9, -1e9, -1e9}, vec3{1e9, 1e9, 1e9}, nil); len(got) != 0 {
		t.Fatalf("emptied tree found %v", got)
	}
	tree.build(shapes[:3])
	checkTree(t, &tree, shapes[:3])
	if got := sortedOverlap(&tree, shapes[:3], vec3{-1e9, -1e9, -1e9}, vec3{1e9, 1e9, 1e9}); !slices.Equal(got, []int32{0, 1, 2}) {
		t.Fatalf("rebuilt tree found %v", got)
	}
}

func TestBVHSizes(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	for _, n := range []int{1, 2, bvhLeaf, bvhLeaf + 1, 2*bvhLeaf + 1, 33, 257} {
		shapes := randomShapes(r, n)
		var tree bvh
		tree.build(shapes)
		checkTree(t, &tree, shapes)
		all := sortedOverlap(&tree, shapes, vec3{-1e9, -1e9, -1e9}, vec3{1e9, 1e9, 1e9})
		if len(all) != n {
			t.Fatalf("%d shapes: a box around everything found %d", n, len(all))
		}
		if n <= bvhLeaf && len(tree.nodes) != 1 {
			t.Fatalf("%d shapes: %d nodes, want one leaf", n, len(tree.nodes))
		}
	}
}

// Shapes with the same centre (a stack of identical colliders) or on one
// line still split, by index, into a valid tree.
func TestBVHDegenerateCentres(t *testing.T) {
	for name, at := range map[string]func(int) vec3{
		"same":   func(int) vec3 { return vec3{3, 1, -2} },
		"line x": func(i int) vec3 { return vec3{float32(i), 0, 0} },
		"line z": func(i int) vec3 { return vec3{0, 0, float32(-i)} },
		"plane":  func(i int) vec3 { return vec3{float32(i % 5), 0, float32(i / 5)} },
	} {
		t.Run(name, func(t *testing.T) {
			shapes := boxes(40, at, vec3{.5, .5, .5})
			var tree bvh
			tree.build(shapes)
			checkTree(t, &tree, shapes)
			r := rand.New(rand.NewPCG(9, 10))
			for range 100 {
				c := vec3{r.Float32()*12 - 4, r.Float32()*4 - 2, r.Float32()*12 - 10}
				e := vec3{r.Float32(), r.Float32(), r.Float32()}
				lo, hi := sub(c, e), add(c, e)
				if got, want := sortedOverlap(&tree, shapes, lo, hi), bruteOverlap(shapes, lo, hi); !slices.Equal(got, want) {
					t.Fatalf("box %v-%v: BVH %v, brute force %v", lo, hi, got, want)
				}
			}
		})
	}
}

// Bounds that only touch overlap, as [overlaps] has it; so does a point
// query on a face.
func TestBVHTouchingCounts(t *testing.T) {
	shapes := boxes(20, func(i int) vec3 { return vec3{float32(2 * i), 0, 0} }, vec3{1, 1, 1})
	var tree bvh
	tree.build(shapes)
	// Box i spans x in [2i-1, 2i+1]: x = 3 is the face shared by 1 and 2.
	if got := sortedOverlap(&tree, shapes, vec3{3, 0, 0}, vec3{3, 0, 0}); !slices.Equal(got, []int32{1, 2}) {
		t.Fatalf("point on a shared face found %v", got)
	}
	if got := sortedOverlap(&tree, shapes, vec3{39, 1, 1}, vec3{50, 2, 2}); !slices.Equal(got, []int32{19}) {
		t.Fatalf("box touching the last corner found %v", got)
	}
	if got := sortedOverlap(&tree, shapes, vec3{39.001, 0, 0}, vec3{50, 0, 0}); len(got) != 0 {
		t.Fatalf("box past the end found %v", got)
	}
	// An inverted box overlaps nothing.
	if got := tree.overlap(shapes, vec3{5, 1, 1}, vec3{-5, -1, -1}, nil); len(got) != 0 {
		t.Fatalf("inverted box found %v", got)
	}
}

// The same shapes give the same tree, and the same query the same order of
// results, however often the tree is rebuilt.
func TestBVHDeterministic(t *testing.T) {
	shapes := randomShapes(rand.New(rand.NewPCG(11, 12)), 500)
	var a, b bvh
	a.build(shapes)
	b.build(randomShapes(rand.New(rand.NewPCG(1, 1)), 70)) // dirty scratch
	b.build(shapes)
	if !slices.Equal(a.nodes, b.nodes) || !slices.Equal(a.idx, b.idx) {
		t.Fatal("rebuilding the same shapes gave another tree")
	}
	lo, hi := vec3{-4, -1, -4}, vec3{4, 3, 4}
	if x, y := a.overlap(shapes, lo, hi, nil), b.overlap(shapes, lo, hi, nil); !slices.Equal(x, y) || len(x) == 0 {
		t.Fatalf("query order differs: %v and %v", x, y)
	}
}

// overlap appends to out and, once its scratch has grown, allocates nothing.
func TestBVHOverlapAppendsWithoutAllocating(t *testing.T) {
	shapes := randomShapes(rand.New(rand.NewPCG(13, 14)), 400)
	var tree bvh
	tree.build(shapes)
	lo, hi := vec3{-6, -2, -6}, vec3{6, 4, 6}
	want := append([]int32{-1}, sortedOverlap(&tree, shapes, lo, hi)...)
	got := tree.overlap(shapes, lo, hi, []int32{-1})
	slices.Sort(got[1:])
	if !slices.Equal(got, want) {
		t.Fatalf("overlap did not append: %v", got)
	}
	out := make([]int32, 0, len(shapes))
	if n := testing.AllocsPerRun(100, func() { out = tree.overlap(shapes, lo, hi, out[:0]) }); n != 0 {
		t.Fatalf("overlap allocates %v times", n)
	}
}

func BenchmarkBVH(b *testing.B) {
	shapes := randomShapes(rand.New(rand.NewPCG(15, 16)), 4096)
	b.Run("build", func(b *testing.B) {
		var tree bvh
		b.ReportAllocs()
		for b.Loop() {
			tree.build(shapes)
		}
	})
	b.Run("overlap", func(b *testing.B) {
		var tree bvh
		tree.build(shapes)
		r := rand.New(rand.NewPCG(17, 18))
		var qs [256][2]vec3
		for i := range qs {
			c := vec3{r.Float32()*24 - 12, r.Float32()*6 - 2, r.Float32()*24 - 12}
			qs[i] = [2]vec3{sub(c, vec3{1, 1, 1}), add(c, vec3{1, 1, 1})}
		}
		out := make([]int32, 0, 256)
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			q := &qs[i%len(qs)]
			out = tree.overlap(shapes, q[0], q[1], out[:0])
		}
	})
}

// Leaves occupy consecutive ranges of idx in left-first order. Filtering
// idx directly catches traversal reordering even when the hit set agrees.
func TestBVHOverlapOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(93, 11))
	for _, n := range []int{1, 17, 4096} {
		shapes := randomShapes(r, n)
		var tree bvh
		tree.build(shapes)
		for i := range 128 {
			c := shapes[r.IntN(n)].hi
			extent := [...]vec3{{}, {1, 1, 1}, {100, 100, 100}, {2, 0, 4}}[i%4]
			lo, hi := sub(c, extent), add(c, extent)
			want := []int32{-1}
			for _, j := range tree.idx {
				if overlaps(lo, hi, shapes[j].lo, shapes[j].hi) {
					want = append(want, j)
				}
			}
			got := tree.overlap(shapes, lo, hi, []int32{-1})
			if !slices.Equal(got, want) {
				t.Fatalf("n=%d query=%d: unexpected traversal order or hits (%d vs %d)", n, i, len(got), len(want))
			}
		}
	}
}
