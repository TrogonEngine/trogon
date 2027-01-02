//god3:sim

package flat

import "math"

// tree is a dynamic tree of bounds, balanced by rotations. Its shape
// depends on the order of insertions, so it only proposes candidates:
// every query picks among them by distance and ID.
type tree struct {
	nodes []node
	root  int32 // 1-based into nodes, so that the zero tree is empty
	free  int32
}

type node struct {
	lo, hi      vec
	parent      int32 // or the next free node
	left, right int32 // 0 in a leaf
	height      int32
	item        int32
}

func (t *tree) at(i int32) *node { return &t.nodes[i-1] }

func (t *tree) alloc() int32 {
	if i := t.free; i != 0 {
		t.free = t.at(i).parent
		*t.at(i) = node{}
		return i
	}
	t.nodes = append(t.nodes, node{})
	return int32(len(t.nodes))
}

func (t *tree) release(i int32) {
	*t.at(i) = node{parent: t.free}
	t.free = i
}

func perimeter(lo, hi vec) float64 { return (hi[0] - lo[0]) + (hi[1] - lo[1]) }

// insert adds a leaf for an item and returns it.
func (t *tree) insert(item int32, lo, hi vec) int32 {
	leaf := t.alloc()
	n := t.at(leaf)
	n.lo, n.hi, n.item = lo, hi, item
	if t.root == 0 {
		t.root = leaf
		return leaf
	}
	// Descend to the cheapest sibling by the surface-area heuristic.
	sib := t.root
	for t.at(sib).left != 0 {
		s := t.at(sib)
		joined := perimeter(vmin(s.lo, lo), vmax(s.hi, hi))
		inherit := 2 * (joined - perimeter(s.lo, s.hi))
		cost := func(c int32) float64 {
			n := t.at(c)
			p := perimeter(vmin(n.lo, lo), vmax(n.hi, hi)) + inherit
			if n.left != 0 {
				p -= perimeter(n.lo, n.hi)
			}
			return p
		}
		l, r := cost(s.left), cost(s.right)
		if 2*joined < l && 2*joined < r {
			break
		}
		if l < r {
			sib = s.left
		} else {
			sib = s.right
		}
	}
	old := t.at(sib).parent
	p := t.alloc()
	*t.at(p) = node{parent: old, left: sib, right: leaf}
	t.replace(old, sib, p)
	t.at(sib).parent, t.at(leaf).parent = p, p
	t.refit(p)
	return leaf
}

// replace makes b the child of parent that a was, or the root.
func (t *tree) replace(parent, a, b int32) {
	switch {
	case parent == 0:
		t.root = b
	case t.at(parent).left == a:
		t.at(parent).left = b
	default:
		t.at(parent).right = b
	}
}

func (t *tree) remove(leaf int32) {
	p := t.at(leaf).parent
	t.release(leaf)
	if p == 0 {
		t.root = 0
		return
	}
	n := *t.at(p)
	sib := n.left
	if sib == leaf {
		sib = n.right
	}
	t.replace(n.parent, p, sib)
	t.at(sib).parent = n.parent
	t.release(p)
	t.refit(n.parent)
}

// refit updates bounds and heights from i to the root, balancing on the way.
func (t *tree) refit(i int32) {
	for i != 0 {
		i = t.balance(i)
		t.pull(i)
		i = t.at(i).parent
	}
}

func (t *tree) pull(i int32) {
	n := t.at(i)
	l, r := t.at(n.left), t.at(n.right)
	n.lo, n.hi = vmin(l.lo, r.lo), vmax(l.hi, r.hi)
	n.height = 1 + max(l.height, r.height)
}

// balance lifts the taller child of a over a when it is more than one
// level taller, and returns the subtree's root.
func (t *tree) balance(a int32) int32 {
	n := t.at(a)
	l, r := n.left, n.right
	d := t.at(r).height - t.at(l).height
	if d >= -1 && d <= 1 {
		return a
	}
	up := r
	if d < 0 {
		up = l
	}
	u := t.at(up)
	u.parent = n.parent
	t.replace(n.parent, a, up)
	// The taller grandchild stays under up; a takes the other.
	keep, give := u.left, u.right
	if t.at(give).height > t.at(keep).height {
		keep, give = give, keep
	}
	if up == r {
		n.right = give
	} else {
		n.left = give
	}
	t.at(give).parent = a
	u.left, u.right = a, keep
	n.parent = up
	t.pull(a)
	return up
}

// walk visits the items whose bounds may meet a moving box. The tree's
// height is at most 1.44 times the log of its size, so the stack holds.
type walk struct {
	t          *tree
	lo, hi     vec // bounds of the whole path
	from, d    vec // the box's centre and unit direction, or zero
	ext        vec // half size of the box
	stack      [64]int32
	n          int
	start, end vec // corners of the box at the start
}

// over starts a walk of the items that meet the box lo-hi.
func (w *walk) over(t *tree, lo, hi vec) {
	w.t, w.lo, w.hi, w.d = t, lo, hi, vec{}
	w.n = 0
	if t.root != 0 {
		w.stack[0], w.n = t.root, 1
	}
}

// along starts a walk of the items that meet the box lo-hi as it moves
// along d for dist.
func (w *walk) along(t *tree, lo, hi, d vec, dist float64) {
	w.over(t, lo, hi)
	w.start, w.end, w.d = lo, hi, d
	w.from, w.ext = scale(add(lo, hi), 0.5), scale(sub(hi, lo), 0.5)
	w.limit(dist)
}

// limit shortens the rest of the walk to dist.
func (w *walk) limit(dist float64) {
	m := scale(w.d, dist)
	w.lo, w.hi = add(w.start, vmin(m, vec{})), add(w.end, vmax(m, vec{}))
}

// next returns the next item, or false.
func (w *walk) next() (int32, bool) {
	for w.n > 0 {
		w.n--
		n := w.t.at(w.stack[w.n])
		if n.lo[0] > w.hi[0] || n.hi[0] < w.lo[0] || n.lo[1] > w.hi[1] || n.hi[1] < w.lo[1] {
			continue
		}
		if w.d != (vec{}) {
			c, h := scale(add(n.lo, n.hi), 0.5), add(scale(sub(n.hi, n.lo), 0.5), w.ext)
			away := math.Abs(cross(w.d, sub(c, w.from)))
			if away > float64(math.Abs(w.d[1])*h[0])+float64(math.Abs(w.d[0])*h[1])+graze {
				continue
			}
		}
		if n.left == 0 {
			return n.item, true
		}
		w.stack[w.n], w.stack[w.n+1] = n.right, n.left
		w.n += 2
	}
	return 0, false
}
