package meshopt

import "math"

const (
	// boundaryWeight scales the planes that hold open borders in place,
	// relative to the area-weighted surface planes.
	boundaryWeight = 10
	// minFlipDot is the smallest cosine between a triangle's normal
	// before and after a collapse; a smaller one rejects the collapse.
	minFlipDot = 0.2
	// maxPasses bounds how often the edge queue is rebuilt to retry
	// collapses that an earlier pass rejected.
	maxPasses = 16
)

// Flags of a position id.
const (
	flagLocked      uint8 = 1 << iota // a vertex here is locked
	flagSeam                          // more than one vertex shares the position
	flagBorder                        // on an open border
	flagNonManifold                   // on an edge used by more than two triangles
	flagRemoved                       // collapsed into another position
)

// Simplify reduces a triangle list by edge collapse, ordered by quadric
// error (Garland–Heckbert). pos holds stride float32s per vertex; xyz are
// the first three. lock[v] true keeps vertex v from moving or being
// removed; lock may be nil, and vertices past its end are not locked.
//
// It collapses edges until the list has at most target indices or no
// collapse stays under maxError (an object-space distance; <=0 means no
// limit). It returns the new index list and the largest error it
// accepted, as an object-space distance: the square root of the
// collapse's mean squared distance to the planes of the triangles merged
// into the kept vertex.
//
// Vertices are never created or moved: each collapse keeps one of the
// edge's two vertices, so the output uses a subset of the original
// vertices and every LOD can share one vertex buffer. Vertices that share
// an exact position are one vertex for topology, so attribute seams do
// not count as borders; a seam vertex is never removed, but other
// vertices may collapse onto it. Open borders are held by extra quadric
// planes and only collapse along the border. A collapse is rejected when
// it would turn a triangle's normal by more than about 78 degrees, make a
// triangle of zero area, or make the surface non-manifold. Triangles that
// become degenerate are dropped, and so are input triangles with two
// corners at one position. The surviving triangles keep their input
// order and winding.
//
// Simplify panics if stride is less than 3, len(indices) is not a
// multiple of 3 or an index is out of range.
func Simplify(pos []float32, stride int, indices []uint32, target int, maxError float32, lock []bool) (out []uint32, err float32) {
	s := newSimplifier(pos, stride, indices, lock)
	limit := math.Inf(1)
	if maxError > 0 {
		limit = mul(float64(maxError), float64(maxError))
	}
	s.run(target, limit)
	return s.triangles(), float32(math.Sqrt(s.worst))
}

// run collapses edges until at most target indices are left, no collapse
// costs at most limit, or none is possible. The target only says where it
// stops, so a later run to a lower target, with the same limit, goes on from
// there and ends as if it had started from the full mesh.
func (s *simplifier) run(target int, limit float64) {
	for !s.done && s.live*3 > target {
		if !s.inPass {
			if s.passes == maxPasses {
				s.done = true
				return
			}
			s.passes++
			s.inPass, s.collapses = true, 0
			s.queueAll()
		}
		for len(s.h) > 0 && s.live*3 > target {
			e := s.h.pop()
			if s.flags[e.from]&flagRemoved != 0 || s.flags[e.to]&flagRemoved != 0 ||
				s.ver[e.from] != e.vf || s.ver[e.to] != e.vt {
				continue // stale
			}
			if e.cost > limit {
				s.done = true // every current edge costs at least this much
				return
			}
			qv, ok := s.valid(e.from, e.to)
			if !ok {
				continue
			}
			s.collapse(e.from, e.to, qv)
			s.worst = max(s.worst, e.cost)
			s.collapses++
			to := e.to
			s.neighbors(to, func(b int32) { s.push(to, b) })
		}
		if len(s.h) == 0 {
			s.inPass = false
			s.done = s.collapses == 0
		}
	}
}

// queueAll starts a pass: it queues every edge of the current mesh.
func (s *simplifier) queueAll() {
	s.h = s.h[:0]
	for a := range int32(len(s.adj)) {
		if s.flags[a]&flagRemoved != 0 || len(s.adj[a]) == 0 {
			continue
		}
		s.neighbors(a, func(b int32) {
			if b > a {
				s.push(a, b)
			}
		})
	}
}

// triangles returns a copy of the live triangles, in input order.
func (s *simplifier) triangles() []uint32 {
	out := make([]uint32, 0, 3*s.live)
	for t := range s.dead {
		if !s.dead[t] {
			out = append(out, s.tri[3*t], s.tri[3*t+1], s.tri[3*t+2])
		}
	}
	return out
}

// simplifier is the state of one simplification. It works on welded
// position ids; tri keeps the vertex of every corner for the output.
type simplifier struct {
	topology
	first []uint32 // position id -> its first vertex
	pp    []vec3   // position id -> position
	flags []uint8
	q     []quadric
	ver   []uint32 // bumped when a position's quadric changes
	tri   []uint32 // corner vertices
	live  int      // live triangles

	worst     float64 // the largest cost accepted
	passes    int     // passes started
	inPass    bool    // h holds the rest of a pass
	collapses int     // in this pass
	done      bool    // nothing more to collapse

	mark1, mark2 []uint32
	stamp        uint32
	h            edgeHeap
}

func newSimplifier(pos []float32, stride int, indices []uint32, lock []bool) *simplifier {
	nv := checkInput(pos, stride, indices)
	vpid, first, count := weld(pos, stride, nv)
	np := len(first)
	s := &simplifier{
		topology: newTopology(indices, vpid, np),
		first:    first,
		pp:       make([]vec3, np),
		flags:    make([]uint8, np),
		q:        make([]quadric, np),
		ver:      make([]uint32, np),
		tri:      append([]uint32(nil), indices...),
		mark1:    make([]uint32, np),
		mark2:    make([]uint32, np),
	}
	for p := range np {
		s.pp[p] = at(pos, stride, first[p])
		if count[p] > 1 {
			s.flags[p] |= flagSeam
		}
	}
	for v, l := range lock[:min(len(lock), nv)] {
		if l {
			s.flags[vpid[v]] |= flagLocked
		}
	}
	for t, d := range s.dead {
		if d {
			continue
		}
		s.live++
		c := s.tp[3*t : 3*t+3]
		p0, p1, p2 := s.pp[c[0]], s.pp[c[1]], s.pp[c[2]]
		n, l, ok := p1.sub(p0).cross(p2.sub(p0)).normalize()
		if !ok {
			continue // zero area: no plane
		}
		pq := planeQuadric(n, -n.dot(p0), l/2)
		for _, p := range c {
			s.q[p] = s.q[p].add(pq)
		}
		for k := range 3 {
			a, b := c[k], c[(k+1)%3]
			switch sh := s.shared(a, b); {
			case sh == 1:
				s.flags[a] |= flagBorder
				s.flags[b] |= flagBorder
				// A plane through the border edge, perpendicular to the
				// triangle, keeps the border from moving sideways.
				e := s.pp[b].sub(s.pp[a])
				en, _, ok := e.cross(n).normalize()
				if !ok {
					continue
				}
				bq := planeQuadric(en, -en.dot(s.pp[a]), mul(e.dot(e), boundaryWeight))
				s.q[a] = s.q[a].add(bq)
				s.q[b] = s.q[b].add(bq)
			case sh > 2:
				s.flags[a] |= flagNonManifold
				s.flags[b] |= flagNonManifold
			}
		}
	}
	// A closed mesh has 3/2 edges per triangle, and every collapse queues
	// its kept position's edges again: room for twice the triangles holds
	// the queue without growing it in most passes.
	s.h = make(edgeHeap, 0, 2*s.live)
	return s
}

// nextStamp starts a new marking round.
func (s *simplifier) nextStamp() uint32 {
	s.stamp++
	if s.stamp == 0 {
		clear(s.mark1)
		clear(s.mark2)
		s.stamp = 1
	}
	return s.stamp
}

// neighbors calls fn once for every position that shares a live triangle
// with a, in triangle order.
func (s *simplifier) neighbors(a int32, fn func(b int32)) {
	st := s.nextStamp()
	for _, t := range s.adj[a] {
		if s.dead[t] {
			continue
		}
		for _, b := range s.tp[3*t : 3*t+3] {
			if b != a && s.mark1[b] != st {
				s.mark1[b] = st
				fn(b)
			}
		}
	}
}

// movable reports whether p may collapse onto q, by p's flags alone.
func (s *simplifier) movable(p, q int32) bool {
	if s.flags[p]&(flagLocked|flagSeam|flagNonManifold) != 0 {
		return false
	}
	// A border vertex moves only along the border.
	return s.flags[p]&flagBorder == 0 || s.shared(p, q) == 1
}

// push queues the cheaper allowed direction of edge (a, b).
func (s *simplifier) push(a, b int32) {
	q := s.q[a].add(s.q[b])
	ab, ba := s.movable(a, b), s.movable(b, a)
	var cab, cba float64
	if ab {
		cab = q.err(s.pp[b])
	}
	if ba {
		cba = q.err(s.pp[a])
	}
	switch {
	case ab && (!ba || cab <= cba):
		s.h.push(edge{cost: cab, from: a, to: b, vf: s.ver[a], vt: s.ver[b]})
	case ba:
		s.h.push(edge{cost: cba, from: b, to: a, vf: s.ver[b], vt: s.ver[a]})
	}
}

// valid checks collapsing p onto q against the current mesh and returns
// the vertex at q that replaces p's vertex.
func (s *simplifier) valid(p, q int32) (uint32, bool) {
	// The triangles on the edge, and the vertex of q they use.
	shared := 0
	qv := uint32(math.MaxUint32)
	for _, t := range s.adj[p] {
		if s.dead[t] || !s.has(t, q) {
			continue
		}
		shared++
		for k := range 3 {
			if s.tp[3*int(t)+k] == q {
				v := s.tri[3*int(t)+k]
				if qv != math.MaxUint32 && qv != v {
					return 0, false // q's vertex differs across the edge: a seam
				}
				qv = v
			}
		}
	}
	if shared == 0 || (s.flags[p]&flagBorder != 0 && shared != 1) {
		return 0, false
	}

	// Link condition: p and q may share no neighbors other than the
	// apexes of the edge's triangles, or the collapse pinches the surface.
	st := s.nextStamp()
	for _, t := range s.adj[p] {
		if !s.dead[t] {
			for _, b := range s.tp[3*t : 3*t+3] {
				s.mark1[b] = st
			}
		}
	}
	common := 0
	for _, t := range s.adj[q] {
		if s.dead[t] {
			continue
		}
		for _, b := range s.tp[3*t : 3*t+3] {
			if b != p && b != q && s.mark2[b] != st {
				s.mark2[b] = st
				if s.mark1[b] == st {
					common++
				}
			}
		}
	}
	if common != shared {
		return 0, false
	}

	// Normals must not flip or collapse to zero.
	to := s.pp[q]
	for _, t := range s.adj[p] {
		if s.dead[t] || s.has(t, q) {
			continue
		}
		c := s.tp[3*t : 3*t+3]
		var before, after [3]vec3
		for k := range 3 {
			before[k] = s.pp[c[k]]
			after[k] = before[k]
			if c[k] == p {
				after[k] = to
			}
		}
		n0 := before[1].sub(before[0]).cross(before[2].sub(before[0]))
		n1 := after[1].sub(after[0]).cross(after[2].sub(after[0]))
		l0 := n0.dot(n0)
		if l0 == 0 {
			continue // already zero area in the input
		}
		d := n0.dot(n1)
		if d <= 0 || mul(d, d) <= mul(minFlipDot*minFlipDot, mul(l0, n1.dot(n1))) {
			return 0, false
		}
	}
	return qv, true
}

// collapse moves p onto q, whose vertex qv replaces p's vertex.
func (s *simplifier) collapse(p, q int32, qv uint32) {
	for _, t := range s.adj[p] {
		if s.dead[t] {
			continue
		}
		c := s.tp[3*t : 3*t+3]
		if s.has(t, q) {
			s.dead[t] = true
			s.live--
			for _, r := range c {
				if r != p && r != q {
					s.compact(r)
				}
			}
			continue
		}
		for k := range 3 {
			if c[k] == p {
				c[k] = q
				s.tri[3*int(t)+k] = qv
			}
		}
		s.adj[q] = append(s.adj[q], t)
	}
	s.adj[p] = nil
	s.flags[p] |= flagRemoved
	s.q[q] = s.q[q].add(s.q[p])
	s.ver[q]++
	s.compact(q)
}

// edge is a queued collapse of from onto to, valid while both versions
// match.
type edge struct {
	cost     float64
	from, to int32
	vf, vt   uint32
}

// edgeHeap is a 4-ary min-heap of edges by cost, ties broken by ids so
// the order is total. Written for edge rather than with container/heap,
// pushing and popping neither box an edge in an interface nor call Less
// and Swap through one, and four children a node halve the heap's depth,
// so a pop touches fewer cache lines. Any heap pops the same sequence of
// live edges: no two live edges are equal, and stale ones are skipped.
type edgeHeap []edge

// less orders edges by cost, then from, then to.
func (a *edge) less(b *edge) bool {
	if a.cost != b.cost {
		return a.cost < b.cost
	}
	if a.from != b.from {
		return a.from < b.from
	}
	return a.to < b.to
}

func (h *edgeHeap) push(e edge) {
	*h = append(*h, e)
	q := *h
	j := len(q) - 1
	for j > 0 {
		i := (j - 1) / 4 // parent
		if !e.less(&q[i]) {
			break
		}
		q[j] = q[i]
		j = i
	}
	q[j] = e
}

func (h *edgeHeap) pop() edge {
	q := *h
	top := q[0]
	n := len(q) - 1
	e := q[n]
	*h = q[:n]
	q = q[:n]
	i := 0
	for {
		c := 4*i + 1
		if c >= n {
			break
		}
		// The least of up to four children.
		m := c
		for k := c + 1; k < min(c+4, n); k++ {
			if q[k].less(&q[m]) {
				m = k
			}
		}
		if !q[m].less(&e) {
			break
		}
		q[i] = q[m]
		i = m
	}
	if n > 0 {
		q[i] = e
	}
	return top
}
