//god3:sim

package physics

// contactHull pairs the projected geometry with the topology used to
// clip its contact faces. Ordinary boxes keep their four-sided faces.
type contactHull struct {
	polytope
	h   *ConvexHull
	box hull
}

// solid poses a part in the frame centred on origin. An unregistered
// collider participates as a single box, with the same SAT and clipping.
func (s *hullScratch) solid(sh *shape, parts Compound, i int, origin vec3) contactHull {
	if len(parts) == 0 {
		b := frame(sh)
		b.c = sub(b.c, origin)
		for k := range 8 {
			s.points[k] = b.corner(k)
		}
		copy(s.normals[:], b.ax[:])
		return contactHull{polytope{s.points[:8], s.normals[:3], s.normals[:3]}, nil, b}
	}
	p := parts[i]
	at := add(sub(sh.center, origin), rotate(sh.rot, p.Position))
	q, _ := s.pose(p.Hull, at, mulQuat(sh.rot, p.Rotation))
	return contactHull{polytope: q, h: p.Hull}
}

// compoundPair handles a non-mesh pair with at least one registration. A true
// result with no points means the proxy boxes met in an empty opening.
func (sp *space) compoundPair(a, b *shape, margin float32) bool {
	if len(sp.compounds) == 0 || a.tri || b.tri {
		return false
	}
	if len(sp.parts(a))+len(sp.parts(b)) == 0 {
		return false
	}
	s := &sp.d.found
	switch {
	case a.round():
		s.roundCompound(a, b, sp.parts(b), margin)
		return true
	case b.round():
		s.flip = true
		s.roundCompound(b, a, sp.parts(a), margin)
		s.flip = false
		return true
	}
	// The solid pieces first: their points are merged about a's centre.
	rounded := false
	for i := range a.pieces() {
		x := a.piece(i)
		for j := range b.pieces() {
			y := b.piece(j)
			if x.round() || y.round() {
				rounded = true
				continue
			}
			s.compound(&x, &y, sp.solids(&x), sp.solids(&y), a.center, margin)
		}
	}
	s.shift(a.center)
	if !rounded {
		return true
	}
	for i := range a.pieces() {
		if x := a.piece(i); x.round() {
			s.roundCompound(&x, b, sp.parts(b), margin)
		}
	}
	s.flip = true
	for j := range b.pieces() {
		if y := b.piece(j); y.round() {
			s.roundCompound(&y, a, sp.parts(a), margin)
		}
	}
	s.flip = false
	return true
}

// compound adds the contacts of two solids, relative to origin.
func (s *patches) compound(a, b *shape, pa, pb Compound, origin vec3, margin float32) {
	var sa, sb hullScratch
	for i := range max(1, len(pa)) {
		x := sa.solid(a, pa, i, origin)
		for j := range max(1, len(pb)) {
			y := sb.solid(b, pb, j, origin)
			if n, depth, ok := x.contact(y.polytope, margin); ok {
				s.convex(&x, &y, n, depth, margin)
			}
		}
	}
}

// shift moves the points found so far by the origin they are relative to.
func (s *patches) shift(origin vec3) {
	// Clip and merge points near the origin before returning them in
	// world space for the lever arms and persistent contact cache.
	for i := range s.count {
		t := &s.list[i]
		for j := range t.count {
			t.pts[j].p = add(t.pts[j].p, origin)
		}
	}
}

// facing chooses the face normal closest to dir among faces incident
// on the support point. This keeps a distant bevel from being clipped
// against the reference face of the other shape.
func (h *contactHull) facing(dir vec3) vec3 {
	if h.h == nil {
		return h.box.facing(neg(dir)).n
	}
	at := 0
	for i, v := range h.points {
		if dot(v, dir) > dot(h.points[at], dir) {
			at = i
		}
	}
	var n vec3
	best := float32(-2)
	for i, f := range h.h.faces {
		if f.a == at || f.b == at || f.c == at {
			if d := dot(h.normals[i], dir); d > best {
				n, best = h.normals[i], d
			}
		}
	}
	return n
}

// nextFace returns each triangle of a coplanar surface, or one box face.
func (h *contactHull) nextFace(n vec3, start int) (polygon, int) {
	if h.h == nil {
		if start == 0 {
			return h.box.facing(neg(n)), 1
		}
		return polygon{}, 0
	}
	for i := start; i < len(h.h.faces); i++ {
		if dot(h.normals[i], n) < .999999 {
			continue
		}
		f := h.h.faces[i]
		p := polygon{n: h.normals[i], count: 3}
		p.v[0], p.v[1], p.v[2] = h.points[f.a], h.points[f.b], h.points[f.c]
		return p, i + 1
	}
	return polygon{}, 0
}

func (s *patches) convex(a, b *contactHull, n vec3, depth, margin float32) {
	na, nb := a.facing(neg(n)), b.facing(n)
	da, db := -dot(na, n), dot(nb, n)
	if max(da, db) >= .999999 {
		ref, inc, nr, ni := a, b, na, nb
		if db > da {
			ref, inc, nr, ni = b, a, nb, na
		}
		hit := false
		for r, i := ref.nextFace(nr, 0); i != 0; r, i = ref.nextFace(nr, i) {
			for p, j := inc.nextFace(ni, 0); j != 0; p, j = inc.nextFace(ni, j) {
				if s.faces(&r, &p, ref == b, false, margin) {
					hit = true
				}
			}
		}
		if hit || depth < 0 {
			return // apart and not one over the other: they only pass
		}
	}
	// An edge cross axis (or a corner that overlaps beside the face)
	// contributes one point between the two supporting features.
	p, q := a.supportEdge(neg(n))
	u, v := b.supportEdge(n)
	x, y := closestSegments(p, q, u, v)
	s.edges(n, x, y, -depth)
}

// supportEdge finds both ends of the extreme edge. A vertex alone gives
// a zero-length segment. Allow for rounding in the projected coordinates.
func (h *contactHull) supportEdge(dir vec3) (vec3, vec3) {
	lo, hi := h.project(dir)
	tol := float32(2e-6 * max(abs(lo), abs(hi), hi-lo))
	var a, b vec3
	best := float32(-1)
	for _, p := range h.points {
		if hi-dot(p, dir) > tol {
			continue
		}
		if best < 0 {
			a, b, best = p, p, 0
			continue
		}
		da, db := sub(p, a), sub(p, b)
		if x, y := dot(da, da), dot(db, db); max(x, y) > best {
			if x >= y {
				b, best = p, x
			} else {
				a, best = p, y
			}
		}
	}
	return a, b
}
