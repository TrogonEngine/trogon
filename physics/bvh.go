//god3:sim

package physics

import (
	"cmp"
	"slices"
)

// bvh is a bounding volume hierarchy over static shapes. It is built from
// shapes sorted by stable ID, and splits at the median with ties broken by
// that order, so the same colliders give the same tree in every build.
type bvh struct {
	nodes []bvhNode
	idx   []int32 // shape indices, leaves' ranges into it
	stack []int32 // traversal scratch
	// Separate from nodes so queries still traverse a compact tree.
	leaf    []int32 // shape index -> leaf
	meta    []refitInfo
	centers []vec3 // scratch only during a rebuild
}

type refitInfo struct {
	span   centroidRange
	parent int32
	dirty  bool
}

type bvhNode struct {
	lo, hi       vec3
	left, right  int32 // children; -1 in a leaf
	first, count int32 // a leaf's range of idx
}

const bvhLeaf = 4

func (t *bvh) build(shapes []shape) {
	// A refit is safe only if a fresh median build would visit the same
	// shapes in the same order, including ties within leaves.
	if len(shapes) == len(t.idx) && len(shapes) > bvhLeaf {
		if _, ok := t.refit(shapes, 0); ok {
			return
		}
	}
	t.rebuild(shapes)
}

func (t *bvh) rebuild(shapes []shape) {
	t.nodes = t.nodes[:0]
	t.meta = t.meta[:0]
	t.leaf = slices.Grow(t.leaf[:0], len(shapes))[:len(shapes)]
	t.idx = t.idx[:0]
	t.centers = slices.Grow(t.centers[:0], len(shapes))[:len(shapes)]
	for i := range shapes {
		t.idx = append(t.idx, int32(i))
		t.centers[i] = centroid(&shapes[i])
	}
	if len(shapes) > 0 {
		t.node(shapes, 0, int32(len(shapes)))
	}
}

func (t *bvh) node(shapes []shape, first, count int32) int32 {
	n := bvhNode{left: -1, right: -1, first: first, count: count}
	self := int32(len(t.nodes))
	t.nodes = append(t.nodes, n)
	t.meta = append(t.meta, refitInfo{parent: -1})
	if count <= bvhLeaf {
		for _, index := range t.idx[first : first+count] {
			t.leaf[index] = self
		}
		t.refit(shapes, self)
		return self
	}
	ids := t.idx[first : first+count]
	clo, chi := t.centers[ids[0]], t.centers[ids[0]]
	for _, i := range ids[1:] {
		c := t.centers[i]
		clo, chi = vmin(clo, c), vmax(chi, c)
	}
	t.partition(ids, splitAxis(sub(chi, clo)))
	half := count / 2
	l := t.node(shapes, first, half)
	r := t.node(shapes, first+half, count-half)
	t.nodes[self].left, t.nodes[self].right, t.nodes[self].count = l, r, 0
	t.nodes[self].lo = vmin(t.nodes[l].lo, t.nodes[r].lo)
	t.nodes[self].hi = vmax(t.nodes[l].hi, t.nodes[r].hi)
	t.meta[l].parent, t.meta[r].parent = self, self
	span := t.meta[l].span
	span.include(t.meta[r].span)
	t.meta[self].span = span
	return self
}

// Only leaf children observe the parent's sort order. Elsewhere the two
// subtrees need exactly the median sets, and will choose their own axes.
// Stable IDs make the order total. Bound partition work on poor pivots.
func (t *bvh) partition(ids []int32, axis int) {
	compare := func(a, b int32) int {
		if c := cmp.Compare(t.centers[a][axis], t.centers[b][axis]); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	}
	mid, budget := len(ids)/2, 4*len(ids)
	for len(ids) > 16 && budget >= len(ids) {
		budget -= len(ids)
		last := len(ids) - 1
		pivot := len(ids) / 2
		ids[last], ids[pivot] = ids[pivot], ids[last]
		key := ids[last]
		at := 0
		for j, v := range ids[:last] {
			if compare(v, key) < 0 {
				ids[at], ids[j] = v, ids[at]
				at++
			}
		}
		ids[last], ids[at] = ids[at], key
		switch {
		case at == mid || at+1 == mid:
			return
		case at > mid:
			ids = ids[:at]
		default:
			ids = ids[at+1:]
			mid -= at + 1
		}
	}
	slices.SortFunc(ids, compare)
}

func centroid(s *shape) vec3 { return scale(add(s.lo, s.hi), 0.5) }

func splitAxis(ext vec3) int {
	axis := 0
	if ext[1] > ext[axis] {
		axis = 1
	}
	if ext[2] > ext[axis] {
		axis = 2
	}
	return axis
}

// A median split is still the same partition iff its last left key
// precedes its first right key along the current widest axis. Track the
// stable shape index at both extremes, so coincident centres work too.
type centroidRange struct {
	lo, hi      vec3
	first, last [3]int32
}

func (a *centroidRange) include(b centroidRange) {
	for k := range 3 {
		if b.lo[k] < a.lo[k] || b.lo[k] == a.lo[k] && b.first[k] < a.first[k] {
			a.lo[k], a.first[k] = b.lo[k], b.first[k]
		}
		if b.hi[k] > a.hi[k] || b.hi[k] == a.hi[k] && b.last[k] > a.last[k] {
			a.hi[k], a.last[k] = b.hi[k], b.last[k]
		}
	}
}

func (t *bvh) refit(shapes []shape, i int32) (centroidRange, bool) {
	return t.fit(shapes, i, false)
}

// Parent validation still checks both partitions and the sort order of
// both leaf children. A changed split axis can invalidate an untouched
// sibling's order. Failure discards all provisional bounds and metadata.
func (t *bvh) refitChanged(shapes []shape, changed []int) {
	if len(t.leaf) != len(shapes) || len(shapes) <= bvhLeaf {
		t.rebuild(shapes)
		return
	}
	for _, key := range changed {
		for j := t.leaf[key]; j >= 0 && !t.meta[j].dirty; j = t.meta[j].parent {
			t.meta[j].dirty = true
		}
	}
	if _, ok := t.fit(shapes, 0, true); !ok {
		t.rebuild(shapes)
	}
}

func (t *bvh) fit(shapes []shape, i int32, sparse bool) (centroidRange, bool) {
	m := &t.meta[i]
	if sparse && !m.dirty {
		return m.span, true
	}
	m.dirty = false
	n := &t.nodes[i]
	if n.left < 0 {
		var span centroidRange
		for j, index := range t.idx[n.first : n.first+n.count] {
			sh := &shapes[index]
			c := centroid(sh)
			ids := [3]int32{index, index, index}
			point := centroidRange{c, c, ids, ids}
			if j == 0 {
				span, n.lo, n.hi = point, sh.lo, sh.hi
			} else {
				span.include(point)
				n.lo, n.hi = vmin(n.lo, sh.lo), vmax(n.hi, sh.hi)
			}
		}
		m.span = span
		return span, true
	}
	a, ok := t.fit(shapes, n.left, sparse)
	if !ok {
		return a, false
	}
	b, ok := t.fit(shapes, n.right, sparse)
	if !ok {
		return b, false
	}
	span := a
	span.include(b)
	k := splitAxis(sub(span.hi, span.lo))
	if a.hi[k] > b.lo[k] || a.hi[k] == b.lo[k] && a.last[k] > b.first[k] {
		return span, false
	}
	left, right := &t.nodes[n.left], &t.nodes[n.right]
	for _, child := range [2]*bvhNode{left, right} {
		// Only leaves retain the order imposed by their parent's sort.
		for j := child.first + 1; j < child.first+child.count; j++ {
			u, v := t.idx[j-1], t.idx[j]
			x, y := centroid(&shapes[u])[k], centroid(&shapes[v])[k]
			if x > y || x == y && u > v {
				return span, false
			}
		}
	}
	n.lo, n.hi = vmin(left.lo, right.lo), vmax(left.hi, right.hi)
	m.span = span
	return span, true
}

// overlap appends to out the indices of shapes (those the tree was built
// from) whose bounds overlap [lo, hi].
func (t *bvh) overlap(shapes []shape, lo, hi vec3, out []int32) []int32 {
	if len(t.nodes) == 0 {
		return out
	}
	// Visit left immediately and defer only the right subtree. This
	// keeps the original left-first order without pushing both children.
	stack := t.stack[:0]
	i := int32(0)
	for {
		n := &t.nodes[i]
		if overlapInPlace(&lo, &hi, &n.lo, &n.hi) {
			if n.left >= 0 {
				stack = append(stack, n.right)
				i = n.left
				continue
			}
			for _, j := range t.idx[n.first : n.first+n.count] {
				if overlapInPlace(&lo, &hi, &shapes[j].lo, &shapes[j].hi) {
					out = append(out, j)
				}
			}
		}
		if len(stack) == 0 {
			t.stack = stack
			return out
		}
		i = stack[len(stack)-1]
		stack = stack[:len(stack)-1]
	}
}
