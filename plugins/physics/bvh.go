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
}

type bvhNode struct {
	lo, hi       vec3
	left, right  int32 // children; -1 in a leaf
	first, count int32 // a leaf's range of idx
}

const bvhLeaf = 4

func (t *bvh) build(shapes []shape) {
	t.nodes = t.nodes[:0]
	t.idx = t.idx[:0]
	for i := range shapes {
		t.idx = append(t.idx, int32(i))
	}
	if len(shapes) > 0 {
		t.node(shapes, 0, int32(len(shapes)))
	}
}

func (t *bvh) node(shapes []shape, first, count int32) int32 {
	n := bvhNode{lo: shapes[t.idx[first]].lo, hi: shapes[t.idx[first]].hi, left: -1, right: -1, first: first, count: count}
	clo, chi := centroid(&shapes[t.idx[first]]), centroid(&shapes[t.idx[first]])
	for _, i := range t.idx[first : first+count] {
		n.lo, n.hi = vmin(n.lo, shapes[i].lo), vmax(n.hi, shapes[i].hi)
		c := centroid(&shapes[i])
		clo, chi = vmin(clo, c), vmax(chi, c)
	}
	self := int32(len(t.nodes))
	t.nodes = append(t.nodes, n)
	if count <= bvhLeaf {
		return self
	}
	ext := sub(chi, clo)
	axis := 0
	if ext[1] > ext[axis] {
		axis = 1
	}
	if ext[2] > ext[axis] {
		axis = 2
	}
	slices.SortFunc(t.idx[first:first+count], func(a, b int32) int {
		if c := cmp.Compare(centroid(&shapes[a])[axis], centroid(&shapes[b])[axis]); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	half := count / 2
	l := t.node(shapes, first, half)
	r := t.node(shapes, first+half, count-half)
	t.nodes[self].left, t.nodes[self].right, t.nodes[self].count = l, r, 0
	return self
}

func centroid(s *shape) vec3 { return scale(add(s.lo, s.hi), 0.5) }

// overlap appends to out the indices of shapes (those the tree was built
// from) whose bounds overlap [lo, hi].
func (t *bvh) overlap(shapes []shape, lo, hi vec3, out []int32) []int32 {
	if len(t.nodes) == 0 {
		return out
	}
	t.stack = append(t.stack[:0], 0)
	for len(t.stack) > 0 {
		n := &t.nodes[t.stack[len(t.stack)-1]]
		t.stack = t.stack[:len(t.stack)-1]
		if !overlaps(lo, hi, n.lo, n.hi) {
			continue
		}
		if n.left < 0 {
			for _, i := range t.idx[n.first : n.first+n.count] {
				if overlaps(lo, hi, shapes[i].lo, shapes[i].hi) {
					out = append(out, i)
				}
			}
			continue
		}
		t.stack = append(t.stack, n.right, n.left)
	}
	return out
}
