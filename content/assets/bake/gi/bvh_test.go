package gi

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
)

// soup returns n random triangles of up to size across in the unit cube.
func soup(r *rand.Rand, n int, size float32) ([][3]float32, [][3]uint32) {
	pos := make([][3]float32, 0, 3*n)
	tris := make([][3]uint32, 0, n)
	for i := range n {
		c := vec3{r.Float32(), r.Float32(), r.Float32()}
		for range 3 {
			pos = append(pos, add(c, vec3{(r.Float32() - 0.5) * size, (r.Float32() - 0.5) * size, (r.Float32() - 0.5) * size}))
		}
		tris = append(tris, [3]uint32{uint32(3 * i), uint32(3*i + 1), uint32(3*i + 2)})
	}
	return pos, tris
}

func randDir(r *rand.Rand) vec3 {
	for {
		d := vec3{r.Float32()*2 - 1, r.Float32()*2 - 1, r.Float32()*2 - 1}
		if l := dot(d, d); l > 1e-4 && l <= 1 {
			return normalize(d)
		}
	}
}

// bruteHit is the reference: every triangle, nearest first, lowest index
// on a tie.
func bruteHit(pos [][3]float32, tris [][3]uint32, o, d vec3, tmax float32) (float32, int32) {
	t, hit := tmax, int32(-1)
	for i, c := range tris {
		if ht, _, _, ok := hitTriangle(pos[c[0]], pos[c[1]], pos[c[2]], o, d, t); ok {
			t, hit = ht, int32(i)
		}
	}
	return t, hit
}

func TestNodeSize(t *testing.T) {
	if n := binary.Size(Node{}); n != 32 {
		t.Fatalf("Node is %d bytes, want 32", n)
	}
}

func TestBVHMatchesBruteForce(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	pos, tris := soup(r, 3000, 0.15)
	b := BuildBVH(pos, tris)
	checkBVH(t, b, len(tris))
	hits := 0
	for i := range 5000 {
		o := vec3{r.Float32()*1.6 - 0.3, r.Float32()*1.6 - 0.3, r.Float32()*1.6 - 0.3}
		d := randDir(r)
		if i%7 == 0 {
			d = vec3{0, 0, 0}
			d[i%3] = 1 // axis-aligned rays exercise the zero components
		}
		tmax := float32(math.Inf(1))
		if i%3 == 0 {
			tmax = r.Float32() * 0.8
		}
		wt, wtri := bruteHit(pos, tris, o, d, tmax)
		gt, gtri, u, v := b.Intersect(pos, tris, o, d, tmax)
		if gtri != wtri && gt != wt {
			t.Fatalf("ray %d: BVH hit %d at %v, brute force %d at %v", i, gtri, gt, wtri, wt)
		}
		if gtri >= 0 {
			hits++
			c := tris[gtri]
			p := add(add(scale(pos[c[0]], 1-u-v), scale(pos[c[1]], u)), scale(pos[c[2]], v))
			if q := madd(o, d, gt); length(sub(p, q)) > 1e-4 {
				t.Fatalf("ray %d: barycentrics give %v, ray gives %v", i, p, q)
			}
		}
		if occ := b.Occluded(pos, tris, o, d, tmax); occ != (wtri >= 0) {
			t.Fatalf("ray %d: Occluded %v, brute force hit %d", i, occ, wtri)
		}
	}
	if hits < 1000 {
		t.Fatalf("only %d of 5000 rays hit: the test is too easy", hits)
	}
}

// checkBVH checks the structure: every triangle in exactly one leaf, and
// every node's box holds its children.
func checkBVH(t *testing.T, b *BVH, n int) {
	t.Helper()
	seen := make([]int, n)
	for _, k := range b.Order {
		seen[k]++
	}
	for i, c := range seen {
		if c != 1 {
			t.Fatalf("triangle %d is in Order %d times", i, c)
		}
	}
	leaves := 0
	for i, nd := range b.Nodes {
		if nd.Count > 0 {
			leaves += int(nd.Count)
			continue
		}
		if i == 0 && len(b.Nodes) == 1 {
			break
		}
		for _, c := range []uint32{nd.LeftOrFirst, nd.LeftOrFirst + 1} {
			ch := b.Nodes[c]
			if vmin(ch.Min, nd.Min) != nd.Min || vmax(ch.Max, nd.Max) != nd.Max {
				t.Fatalf("node %d's child %d is outside it", i, c)
			}
		}
	}
	if leaves != n {
		t.Fatalf("leaves hold %d triangles, want %d", leaves, n)
	}
}

func TestBVHDeterministic(t *testing.T) {
	pos, tris := soup(rand.New(rand.NewPCG(3, 4)), 2000, 0.2)
	a, b := BuildBVH(pos, tris), BuildBVH(pos, tris)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("two builds of one mesh differ")
	}
}

func TestBVHEdgeCases(t *testing.T) {
	if b := BuildBVH(nil, nil); len(b.Nodes) != 0 {
		t.Fatalf("empty mesh: %d nodes", len(b.Nodes))
	} else if _, tri, _, _ := b.Intersect(nil, nil, vec3{}, vec3{1, 0, 0}, 1); tri != -1 {
		t.Fatal("empty BVH reported a hit")
	} else if b.Occluded(nil, nil, vec3{}, vec3{1, 0, 0}, 1) {
		t.Fatal("empty BVH reported occlusion")
	}
	// Many copies of one triangle: no centroid spread, split by index.
	pos := [][3]float32{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}}
	tris := make([][3]uint32, 100)
	for i := range tris {
		tris[i] = [3]uint32{0, 1, 2}
	}
	b := BuildBVH(pos, tris)
	checkBVH(t, b, len(tris))
	tt, tri, _, _ := b.Intersect(pos, tris, vec3{0.2, 0.2, 1}, vec3{0, 0, -1}, 10)
	if tri < 0 || math.Abs(float64(tt-1)) > 1e-6 {
		t.Fatalf("stacked triangles: hit %d at %v, want one at 1", tri, tt)
	}
	// The back face is hit too.
	if _, tri, _, _ := b.Intersect(pos, tris, vec3{0.2, 0.2, -1}, vec3{0, 0, 1}, 10); tri < 0 {
		t.Fatal("back face: no hit")
	}
	if b.Occluded(pos, tris, vec3{0.2, 0.2, 1}, vec3{0, 0, -1}, 0.5) {
		t.Fatal("occluded short of the triangle")
	}
}
