package gi

import "math"

// Node is a node of a [BVH], 32 bytes so the renderer can upload the
// nodes as they are. Min and Max bound the node's triangles. A node with
// Count > 0 is a leaf: its triangles are Order[LeftOrFirst :
// LeftOrFirst+Count]. Otherwise it has two children, Nodes[LeftOrFirst]
// and Nodes[LeftOrFirst+1].
type Node struct {
	Min         [3]float32
	LeftOrFirst uint32
	Max         [3]float32
	Count       uint32
}

// BVH is a bounding volume hierarchy over a triangle mesh. Nodes[0] is
// the root; a BVH of no triangles has no nodes. Order holds triangle
// indices, grouped by leaf. The BVH does not keep the mesh: its methods
// take the positions and triangles it was built from.
type BVH struct {
	Nodes []Node
	Order []uint32
}

// Build parameters.
const (
	sahBins     = 16
	maxLeafSize = 4
	// costTraverse is the cost of visiting a node relative to testing a
	// triangle, in the surface area heuristic.
	costTraverse = 1
	// baryEps widens triangles by this much in barycentric terms, so a
	// ray does not slip through the shared edge of two triangles.
	baryEps = 1e-6
)

// bvhBuilder is the scratch of [BuildBVH].
type bvhBuilder struct {
	lo, hi, cen []vec3
	order       []uint32
	nodes       []Node
}

// BuildBVH builds a BVH over the triangles tris, whose corners index pos,
// with the binned surface area heuristic (Wald, "On fast Construction of
// SAH-based Bounding Volume Hierarchies", 2007). The build is
// deterministic: the same mesh gives the same BVH.
func BuildBVH(pos [][3]float32, tris [][3]uint32) *BVH {
	n := len(tris)
	if n == 0 {
		return &BVH{}
	}
	b := &bvhBuilder{
		lo:    make([]vec3, n),
		hi:    make([]vec3, n),
		cen:   make([]vec3, n),
		order: make([]uint32, n),
		nodes: make([]Node, 1, 2*n),
	}
	for i, t := range tris {
		p0, p1, p2 := pos[t[0]], pos[t[1]], pos[t[2]]
		b.lo[i] = vmin(p0, vmin(p1, p2))
		b.hi[i] = vmax(p0, vmax(p1, p2))
		b.cen[i] = scale(add(b.lo[i], b.hi[i]), 0.5)
		b.order[i] = uint32(i)
	}
	b.build(0, 0, n)
	return &BVH{Nodes: b.nodes, Order: b.order}
}

func emptyBounds() (vec3, vec3) {
	inf := float32(math.Inf(1))
	return vec3{inf, inf, inf}, vec3{-inf, -inf, -inf}
}

func area(lo, hi vec3) float32 {
	e := sub(hi, lo)
	return e[0]*e[1] + e[1]*e[2] + e[2]*e[0]
}

// build fills node ni with triangles order[first : first+count] and
// splits it when that is cheaper by the surface area heuristic.
func (b *bvhBuilder) build(ni, first, count int) {
	lo, hi := emptyBounds()
	clo, chi := emptyBounds()
	for _, t := range b.order[first : first+count] {
		lo, hi = vmin(lo, b.lo[t]), vmax(hi, b.hi[t])
		clo, chi = vmin(clo, b.cen[t]), vmax(chi, b.cen[t])
	}
	b.nodes[ni].Min, b.nodes[ni].Max = lo, hi
	leaf := func() {
		b.nodes[ni].LeftOrFirst = uint32(first)
		b.nodes[ni].Count = uint32(count)
	}
	if count <= 1 {
		leaf()
		return
	}
	axis, split, cost := b.bestSplit(first, count, clo, chi, area(lo, hi))
	mid := first + count/2
	if axis < 0 {
		// Every centroid is the same point: split by index if too many.
		if count <= maxLeafSize {
			leaf()
			return
		}
	} else {
		if cost >= float32(count) && count <= maxLeafSize {
			leaf()
			return
		}
		mid = b.partition(first, count, axis, split, clo, chi)
		if mid == first || mid == first+count {
			mid = first + count/2
		}
	}
	left := len(b.nodes)
	b.nodes = append(b.nodes, Node{}, Node{})
	b.nodes[ni].LeftOrFirst = uint32(left)
	b.nodes[ni].Count = 0
	b.build(left, first, mid-first)
	b.build(left+1, mid, first+count-mid)
}

// binOf returns the bin of centroid c along axis.
func binOf(c, clo, chi vec3, axis int) int {
	k := float32(sahBins) / (chi[axis] - clo[axis])
	i := int((c[axis] - clo[axis]) * k)
	return min(max(i, 0), sahBins-1)
}

// bestSplit returns the cheapest split of a node: the axis, the first bin
// on the right, and its cost relative to one triangle test. The axis is
// -1 when the centroids do not spread on any axis.
func (b *bvhBuilder) bestSplit(first, count int, clo, chi vec3, parent float32) (int, int, float32) {
	type bin struct {
		lo, hi vec3
		n      int
	}
	bestAxis, bestSplit := -1, 0
	bestCost := float32(math.Inf(1))
	if parent <= 0 {
		parent = 1
	}
	for axis := range 3 {
		if !(chi[axis] > clo[axis]) {
			continue
		}
		var bins [sahBins]bin
		for i := range bins {
			bins[i].lo, bins[i].hi = emptyBounds()
		}
		for _, t := range b.order[first : first+count] {
			k := binOf(b.cen[t], clo, chi, axis)
			bins[k].lo = vmin(bins[k].lo, b.lo[t])
			bins[k].hi = vmax(bins[k].hi, b.hi[t])
			bins[k].n++
		}
		// rightCost[s] is area×count of bins s.. on the right.
		var rightCost [sahBins]float32
		lo, hi := emptyBounds()
		n := 0
		for s := sahBins - 1; s > 0; s-- {
			lo, hi = vmin(lo, bins[s].lo), vmax(hi, bins[s].hi)
			n += bins[s].n
			if n > 0 {
				rightCost[s] = area(lo, hi) * float32(n)
			}
		}
		lo, hi = emptyBounds()
		n = 0
		for s := 1; s < sahBins; s++ {
			lo, hi = vmin(lo, bins[s-1].lo), vmax(hi, bins[s-1].hi)
			n += bins[s-1].n
			if n == 0 || n == count {
				continue
			}
			c := costTraverse + (area(lo, hi)*float32(n)+rightCost[s])/parent
			if c < bestCost {
				bestAxis, bestSplit, bestCost = axis, s, c
			}
		}
	}
	return bestAxis, bestSplit, bestCost
}

// partition moves the triangles whose centroid bin is below split to the
// front of order[first : first+count] and returns where the rest start.
func (b *bvhBuilder) partition(first, count, axis, split int, clo, chi vec3) int {
	i, j := first, first+count-1
	for i <= j {
		if binOf(b.cen[b.order[i]], clo, chi, axis) < split {
			i++
		} else {
			b.order[i], b.order[j] = b.order[j], b.order[i]
			j--
		}
	}
	return i
}

// invDir returns 1/d per component, with zero components replaced by a
// large finite value so the slab test never computes 0×∞.
func invDir(d vec3) vec3 {
	var r vec3
	for i, c := range d {
		if c > -1e-30 && c < 1e-30 {
			if c < 0 {
				r[i] = -1e30
			} else {
				r[i] = 1e30
			}
			continue
		}
		r[i] = 1 / c
	}
	return r
}

// slab returns where the ray o + t·d (inv = 1/d) enters node n, and
// whether it does so before tmax and not behind the origin.
func slab(n *Node, o, inv vec3, tmax float32) (float32, bool) {
	t1 := (n.Min[0] - o[0]) * inv[0]
	t2 := (n.Max[0] - o[0]) * inv[0]
	near, far := min(t1, t2), max(t1, t2)
	t1 = (n.Min[1] - o[1]) * inv[1]
	t2 = (n.Max[1] - o[1]) * inv[1]
	near, far = max(near, min(t1, t2)), min(far, max(t1, t2))
	t1 = (n.Min[2] - o[2]) * inv[2]
	t2 = (n.Max[2] - o[2]) * inv[2]
	near, far = max(near, min(t1, t2)), min(far, max(t1, t2))
	// Widen the far side by a few ulps (Ize, "Robust BVH Ray Traversal",
	// 2013) so rounding never culls a box the ray grazes.
	far *= 1 + 4e-7
	return near, far >= max(near, 0) && near < tmax
}

// hitTriangle intersects the ray o + t·d with triangle abc, both sides
// (Möller and Trumbore, 1997). It reports a hit with 0 < t < tmax and
// the barycentric coordinates of b and c.
func hitTriangle(a, b, c, o, d vec3, tmax float32) (t, u, v float32, ok bool) {
	e1, e2 := sub(b, a), sub(c, a)
	p := cross(d, e2)
	det := dot(e1, p)
	if det == 0 {
		return 0, 0, 0, false
	}
	inv := 1 / det
	s := sub(o, a)
	u = dot(s, p) * inv
	if !(u >= -baryEps && u <= 1+baryEps) {
		return 0, 0, 0, false
	}
	q := cross(s, e1)
	v = dot(d, q) * inv
	if !(v >= -baryEps && u+v <= 1+baryEps) {
		return 0, 0, 0, false
	}
	t = dot(e2, q) * inv
	if !(t > 0 && t < tmax) {
		return 0, 0, 0, false
	}
	return t, u, v, true
}

// stackEntry is a node to visit and where the ray enters it.
type stackEntry struct {
	node uint32
	t    float32
}

// Intersect returns the nearest hit of the ray o + t·d with 0 < t < tmax:
// its distance t (in units of d's length), the triangle's index, and the
// barycentric coordinates u, v of its second and third corners. tri is
// -1 and t is tmax when the ray hits nothing. Triangles are two-sided.
// pos and tris are the mesh the BVH was built from.
func (b *BVH) Intersect(pos [][3]float32, tris [][3]uint32, o, d [3]float32, tmax float32) (t float32, tri int32, u, v float32) {
	t, tri = tmax, -1
	if len(b.Nodes) == 0 {
		return t, tri, 0, 0
	}
	inv := invDir(d)
	if _, ok := slab(&b.Nodes[0], o, inv, t); !ok {
		return t, tri, 0, 0
	}
	var buf [64]stackEntry
	stack := buf[:0]
	ni := uint32(0)
	for {
		n := &b.Nodes[ni]
		if n.Count > 0 {
			for _, k := range b.Order[n.LeftOrFirst : n.LeftOrFirst+n.Count] {
				c := tris[k]
				if ht, hu, hv, ok := hitTriangle(pos[c[0]], pos[c[1]], pos[c[2]], o, d, t); ok {
					t, tri, u, v = ht, int32(k), hu, hv
				}
			}
		} else {
			l, r := n.LeftOrFirst, n.LeftOrFirst+1
			tl, okl := slab(&b.Nodes[l], o, inv, t)
			tr, okr := slab(&b.Nodes[r], o, inv, t)
			switch {
			case okl && okr:
				if tr < tl {
					l, r, tl, tr = r, l, tr, tl
				}
				stack = append(stack, stackEntry{r, tr})
				ni = l
				continue
			case okl:
				ni = l
				continue
			case okr:
				ni = r
				continue
			}
		}
		next := false
		for len(stack) > 0 {
			e := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if e.t < t {
				ni, next = e.node, true
				break
			}
		}
		if !next {
			return t, tri, u, v
		}
	}
}

// Occluded reports whether the ray o + t·d hits any triangle, either
// side, with 0 < t < tmax. pos and tris are the mesh the BVH was built
// from.
func (b *BVH) Occluded(pos [][3]float32, tris [][3]uint32, o, d [3]float32, tmax float32) bool {
	if len(b.Nodes) == 0 {
		return false
	}
	inv := invDir(d)
	if _, ok := slab(&b.Nodes[0], o, inv, tmax); !ok {
		return false
	}
	var buf [64]uint32
	stack := append(buf[:0], 0)
	for len(stack) > 0 {
		n := &b.Nodes[stack[len(stack)-1]]
		stack = stack[:len(stack)-1]
		if n.Count > 0 {
			for _, k := range b.Order[n.LeftOrFirst : n.LeftOrFirst+n.Count] {
				c := tris[k]
				if _, _, _, ok := hitTriangle(pos[c[0]], pos[c[1]], pos[c[2]], o, d, tmax); ok {
					return true
				}
			}
			continue
		}
		for _, c := range [2]uint32{n.LeftOrFirst, n.LeftOrFirst + 1} {
			if _, ok := slab(&b.Nodes[c], o, inv, tmax); ok {
				stack = append(stack, c)
			}
		}
	}
	return false
}
