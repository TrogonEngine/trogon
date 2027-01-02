package meshopt

import (
	"fmt"
	"math"
)

// Geometry helpers. Bake output must be the same bytes on every machine
// (rule W9), and Go may fuse a*b+c into one FMA instruction on some CPUs
// (arm64, ppc64, s390x) but not others. An explicit conversion rounds and
// so forbids the fusion: every product below goes through mul. Sqrt is
// correctly rounded everywhere.

type vec3 [3]float64

func mul(a, b float64) float64 { return float64(a * b) }

func (a vec3) add(b vec3) vec3 { return vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a vec3) sub(b vec3) vec3 { return vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func (a vec3) scale(s float64) vec3 {
	return vec3{mul(a[0], s), mul(a[1], s), mul(a[2], s)}
}

func (a vec3) dot(b vec3) float64 {
	return mul(a[0], b[0]) + mul(a[1], b[1]) + mul(a[2], b[2])
}

func (a vec3) cross(b vec3) vec3 {
	return vec3{
		mul(a[1], b[2]) - mul(a[2], b[1]),
		mul(a[2], b[0]) - mul(a[0], b[2]),
		mul(a[0], b[1]) - mul(a[1], b[0]),
	}
}

func (a vec3) length() float64 { return math.Sqrt(a.dot(a)) }

// normalize returns a scaled to unit length and its old length, or ok
// false when it is too short to have a direction.
func (a vec3) normalize() (n vec3, l float64, ok bool) {
	l = a.length()
	if !(l > 1e-30) || math.IsInf(l, 0) {
		return vec3{}, l, false
	}
	return vec3{a[0] / l, a[1] / l, a[2] / l}, l, true
}

func (a vec3) f32() [3]float32 { return [3]float32{float32(a[0]), float32(a[1]), float32(a[2])} }

// at returns the position of vertex v.
func at(pos []float32, stride int, v uint32) vec3 {
	i := int(v) * stride
	return vec3{float64(pos[i]), float64(pos[i+1]), float64(pos[i+2])}
}

// checkInput panics on a malformed mesh and returns its vertex count.
func checkInput(pos []float32, stride int, indices []uint32) int {
	if stride < 3 {
		panic(fmt.Sprintf("meshopt: stride %d is less than 3", stride))
	}
	if len(indices)%3 != 0 {
		panic(fmt.Sprintf("meshopt: %d indices is not a triangle list", len(indices)))
	}
	nv := len(pos) / stride
	for _, v := range indices {
		if int64(v) >= int64(nv) {
			panic(fmt.Sprintf("meshopt: index %d out of range for %d vertices", v, nv))
		}
	}
	return nv
}

// weld gives each distinct position (xyz compared exactly, -0 equal to
// +0) an id, numbered in order of the first vertex that uses it. It
// returns the id of every vertex, the first vertex of every id and how
// many vertices share each id. The map is only looked up, never ranged
// over, so the numbering is deterministic.
func weld(pos []float32, stride, nv int) (vpid []int32, first []uint32, count []int32) {
	canon := func(f float32) uint32 {
		if f == 0 {
			return 0
		}
		return math.Float32bits(f)
	}
	ids := make(map[[3]uint32]int32, nv)
	vpid = make([]int32, nv)
	for v := range nv {
		i := v * stride
		k := [3]uint32{canon(pos[i]), canon(pos[i+1]), canon(pos[i+2])}
		id, ok := ids[k]
		if !ok {
			id = int32(len(first))
			ids[k] = id
			first = append(first, uint32(v))
			count = append(count, 0)
		}
		vpid[v] = id
		count[id]++
	}
	return vpid, first, count
}

// topology is a triangle list over welded position ids with, for every
// id, the triangles that use it.
type topology struct {
	tp   []int32   // corner position ids, three per triangle
	dead []bool    // degenerate or removed triangles
	adj  [][]int32 // position id -> triangles using it (may hold dead ones)
}

// newTopology welds the corners of indices through vpid. Triangles with
// two corners at one position are marked dead.
func newTopology(indices []uint32, vpid []int32, np int) topology {
	nt := len(indices) / 3
	t := topology{tp: make([]int32, 3*nt), dead: make([]bool, nt)}
	deg := make([]int32, np+1)
	for i := range nt {
		a, b, c := vpid[indices[3*i]], vpid[indices[3*i+1]], vpid[indices[3*i+2]]
		t.tp[3*i], t.tp[3*i+1], t.tp[3*i+2] = a, b, c
		if a == b || b == c || a == c {
			t.dead[i] = true
			continue
		}
		deg[a]++
		deg[b]++
		deg[c]++
	}
	back := make([]int32, 3*nt)
	t.adj = make([][]int32, np)
	off := int32(0)
	for p := range np {
		// Full slice expressions: an append to one list must not write
		// into the next.
		t.adj[p] = back[off : off : off+deg[p]]
		off += deg[p]
	}
	for i := range nt {
		if t.dead[i] {
			continue
		}
		for k := range 3 {
			p := t.tp[3*i+k]
			t.adj[p] = append(t.adj[p], int32(i))
		}
	}
	return t
}

func (t *topology) has(tri, p int32) bool {
	return t.tp[3*tri] == p || t.tp[3*tri+1] == p || t.tp[3*tri+2] == p
}

// shared counts the live triangles that use both a and b.
func (t *topology) shared(a, b int32) int {
	n := 0
	for _, tri := range t.adj[a] {
		if !t.dead[tri] && t.has(tri, b) {
			n++
		}
	}
	return n
}

// compact drops dead triangles from p's list.
func (t *topology) compact(p int32) {
	l := t.adj[p]
	w := 0
	for _, tri := range l {
		if !t.dead[tri] {
			l[w] = tri
			w++
		}
	}
	t.adj[p] = l[:w]
}
