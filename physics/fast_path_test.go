package physics

import (
	"cmp"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// A full sort at every level is the reference for both median selection
// and sparse refitting. Leaf order matters to deterministic queries.
func referenceOrder(shapes []shape, order []int32) {
	if len(order) <= bvhLeaf {
		return
	}
	lo := centroid(&shapes[order[0]])
	hi := lo
	for _, i := range order {
		c := centroid(&shapes[i])
		lo, hi = vmin(lo, c), vmax(hi, c)
	}
	axis := splitAxis(sub(hi, lo))
	slices.SortFunc(order, func(a, b int32) int {
		if d := cmp.Compare(centroid(&shapes[a])[axis], centroid(&shapes[b])[axis]); d != 0 {
			return d
		}
		return cmp.Compare(a, b)
	})
	m := len(order) / 2
	referenceOrder(shapes, order[:m])
	referenceOrder(shapes, order[m:])
}

func TestMedianAndSparseRefitMatchFullSort(t *testing.T) {
	r := rand.New(rand.NewPCG(6, 13))
	var tree bvh
	for _, n := range []int{1, 4, 5, 9, 17, 18, 33, 99, 512, 1031} {
		shapes := boxes(n, func(i int) vec3 { return vec3{float32(i % 7), 0, float32(i % 3)} }, vec3{.25, .5, .75})
		tree.build(shapes)
		for tick := range 50 {
			i := r.IntN(n)
			if tick < 25 {
				shapes[i].lo[1] -= .01
				shapes[i].hi[1] += .01
			} else {
				shapes[i].lo = vec3{float32(r.IntN(15)), float32(r.IntN(35)), float32(r.IntN(10))}
				shapes[i].hi = add(shapes[i].lo, vec3{1, 2, 3})
			}
			tree.refitChanged(shapes, []int{i})
			want := make([]int32, n)
			for j := range want {
				want[j] = int32(j)
			}
			referenceOrder(shapes, want)
			var fresh bvh
			fresh.rebuild(shapes)
			if !slices.Equal(tree.idx, want) || !slices.Equal(tree.nodes, fresh.nodes) {
				t.Fatalf("n=%d step=%d", n, tick)
			}
			for leaf, id := range tree.leaf {
				node := tree.nodes[id]
				if !slices.Contains(tree.idx[node.first:node.first+node.count], int32(leaf)) {
					t.Fatal("stale leaf map")
				}
			}
		}
	}
}

func TestRoundedBoxMatchesContact(t *testing.T) {
	rng := rand.New(rand.NewPCG(88, 91))
	vec := func() vec3 { return vec3{rng.Float32()*6 - 3, rng.Float32()*6 - 3, rng.Float32()*6 - 3} }
	for i := range 30000 {
		b := shape{box: true, half: vec3{rng.Float32(), rng.Float32(), rng.Float32()}, center: vec(), rot: normQuat(quat{W: rng.Float32(), V: vec()})}
		s := shape{a: vec(), b: vec()}
		if i%4 == 0 {
			s.b = s.a
		}
		if i%5 == 0 {
			b.rot = ident()
			b.half[1] = 0
		}
		if i%7 == 0 {
			s.b = add(s.a, vec3{0, 1, 0})
		}
		d := max(0, segmentBox(s.a, s.b, 0, b.center, b.rot, b.half).dist)
		for _, radius := range []float32{0, rng.Float32(), d, math.Nextafter32(d, math.MaxFloat32), math.Nextafter32(d, 0)} {
			s.radius = radius
			want := segmentBox(s.a, s.b, radius, b.center, b.rot, b.half).dist < 0
			if overlapOne(&b, &s) != want || overlapOne(&s, &b) != want {
				t.Fatalf("case %d radius=%g want=%v box=%+v segment=%+v", i, radius, want, b, s)
			}
		}
	}
}
