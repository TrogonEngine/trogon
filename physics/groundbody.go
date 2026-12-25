//god3:sim

package physics

import "slices"

// The contacts of rigid bodies with the grounds, for narrow and meet.

// tread adds the manifolds of body i with the grounds near it, one set for
// each ground in stable-ID order.
func (d *dynamics) tread(sp *space, b *body, i int, old []manifold, with partner) {
	base := b.com
	pad := vec3{b.margin + pace, b.margin + pace, b.margin + pace}
	if !sp.around(base, sub(sub(b.sh.lo, base), pad), add(sub(b.sh.hi, base), pad), b.sh.mask, -1) {
		return
	}
	sp.gather()
	s := &sp.soil
	if parts := sp.parts(&b.sh); len(parts) > 0 {
		sp.groundParts(&b.sh, parts, b.margin)
	} else if b.sh.parts != nil {
		s.kept = s.kept[:0]
		for k := range b.sh.parts.parts {
			p := b.sh.partOf(k)
			sp.touch(&p, base, b.margin)
			s.kept = append(s.kept, s.marks...)
		}
		s.marks = append(s.marks[:0], s.kept...)
	} else {
		sp.touch(&b.sh, base, b.margin)
	}
	if len(s.marks) == 0 {
		return
	}
	with.slot = int32(len(d.slots) - 1)
	for _, at := range s.near {
		with.id = sp.grounds[at].id
		if d.apart(b, with.id) {
			continue
		}
		d.found.count = 0
		for k := range s.marks {
			if m := &s.marks[k]; m.at == at {
				d.found.add(m.normal, add(base, madd(m.point, m.normal, float32(m.dist*0.5))), m.dist)
			}
		}
		d.keep(b, i, old, with)
	}
}

// touch fills in s.marks for a shape, no compound, as round does.
func (sp *space) touch(sh *shape, base vec3, reach float32) {
	switch {
	case sh.box:
		h := frame(sh)
		h.c = sub(h.c, base)
		sp.boxy(&h, reach)
	case sh.cvx != nil:
		sp.hully(sh, base, reach)
	default:
		sp.round(sub(sh.a, base), sub(sh.b, base), sh.radius, reach)
	}
}

// hully is round for a hull, as boxy is for a box: the corners of the face
// that most faces a surface lie on it, peaks on its faces, and its lowest
// edges on creases.
func (sp *space) hully(sh *shape, base vec3, reach float32) {
	s := &sp.soil
	s.marks = s.marks[:0]
	c := sh.cvx
	var g solid
	g.place(sh, sh.center, sh.rot)
	at := sub(sh.center, base)
	var corners [maxHullPoints]vec3
	var sunk [maxHullPoints]bool
	for k, v := range c.verts {
		corners[k] = add(at, rotate(sh.rot, v))
	}
	// The corners of the face that most faces n.
	facing := func(n vec3) []uint8 { return g.ring(g.facing(unrotate(sh.rot, n))) }
	for k := range c.verts {
		var m mark
		if m, sunk[k] = sp.under(corners[k]); sunk[k] && slices.Contains(facing(m.normal), uint8(k)) {
			s.marks = append(s.marks, m)
		}
	}
	for i := range s.facets {
		f := &s.facets[i]
		if dot(sub(at, f.a), f.n)+g.low(unrotate(sh.rot, f.n)) > reach {
			continue
		}
		for _, x8 := range facing(f.n) {
			k := int(x8)
			x := corners[k]
			if sunk[k] {
				continue
			}
			if d := dot(sub(x, f.a), f.n); d >= -1e-4 && d <= reach {
				if y := madd(x, f.n, -d); f.holds(y, rim) {
					s.mark(d, f.n, y, f.at)
				}
			}
		}
	}
	for i := range s.peaks {
		k := &s.peaks[i]
		w := unrotate(sh.rot, sub(k.p, at))
		outside, out := 0, 0
		for j := range c.faces {
			if dot(c.faces[j].n, w)-c.faces[j].d > 0 {
				outside, out = outside+1, j
			}
		}
		if outside > 1 {
			continue
		}
		best, n, found := float32(0), vec3{}, false
		for j := range c.faces {
			if outside == 1 && j != out {
				continue
			}
			d := dot(c.faces[j].n, w) - c.faces[j].d
			if d > reach || (found && d <= best) {
				continue
			}
			if u := neg(rotate(sh.rot, c.faces[j].n)); k.allows(u) {
				best, n, found = d, u, true
			}
		}
		if found {
			s.mark(best, n, k.p, k.at)
		}
	}
	// An edge of the hull on a crease, as for a box: only what is lowest
	// along the crease's normal, and only if nothing else holds a hull
	// that is deep in the ground.
	deep := -0.5 * c.inner
	sure := len(s.marks)
	for i := range s.creases {
		cr := &s.creases[i]
		edge := sub(cr.b, cr.a)
		var best mark
		found := false
		for _, e := range c.edges {
			p, q := corners[e.a], corners[e.b]
			x := cross(sub(q, p), edge)
			if dot(x, x) < float32(1e-3*dot(edge, edge))*dot(sub(q, p), sub(q, p)) {
				continue
			}
			n, _ := normalize(x)
			if !cr.allows(n) {
				if n = neg(n); !cr.allows(n) {
					continue
				}
			}
			// The edge leads towards the crease.
			nl := unrotate(sh.rot, n)
			if low := g.low(nl); dot(c.verts[e.a], nl) > low+samePoint || dot(c.verts[e.b], nl) > low+samePoint {
				continue
			}
			d := dot(sub(p, cr.a), n)
			if d > reach || (found && d <= best.dist) {
				continue
			}
			if _, _, u, v, ok := cr.across(p, sub(q, p), edge, 0.03); ok && (d >= 0 || sp.buried(madd(p, sub(q, p), u))) {
				best = mark{contact: contact{dist: d, normal: n, point: madd(cr.a, edge, v)}, at: cr.at}
				found = true
			}
		}
		if found && (best.dist >= deep || sure == 0) {
			s.marks = append(s.marks, best)
		}
	}
}

// boxy is round for a box, which lies on faces with its corners, on peaks
// with its faces, and on edges with its edges.
func (sp *space) boxy(h *hull, reach float32) {
	s := &sp.soil
	s.marks = s.marks[:0]
	var corners [8]vec3
	var sunk [8]bool
	for k := range corners {
		corners[k] = h.corner(k)
		var m mark
		if m, sunk[k] = sp.under(corners[k]); sunk[k] && h.faces(k, m.normal) {
			s.marks = append(s.marks, m)
		}
	}
	for i := range s.facets {
		f := &s.facets[i]
		if dot(sub(h.c, f.a), f.n)-h.reach(f.n) > reach {
			continue
		}
		for k, x := range corners {
			if sunk[k] || !h.faces(k, f.n) {
				continue
			}
			if d := dot(sub(x, f.a), f.n); d >= -1e-4 && d <= reach {
				if y := madd(x, f.n, -d); f.holds(y, rim) {
					s.mark(d, f.n, y, f.at)
				}
			}
		}
	}
	for i := range s.peaks {
		k := &s.peaks[i]
		w := sub(k.p, h.c)
		var in vec3
		outside := 0
		for axis := range 3 {
			in[axis] = dot(w, h.ax[axis])
			if abs(in[axis]) > h.h[axis] {
				outside++
			}
		}
		if outside > 1 {
			continue
		}
		best, n, found := float32(0), vec3{}, false
		for axis := range 3 {
			if outside == 1 && abs(in[axis]) <= h.h[axis] {
				continue
			}
			for _, side := range [2]float32{1, -1} {
				d := float32(in[axis]*side) - h.h[axis]
				if d > reach || (found && d <= best) {
					continue
				}
				if u := scale(h.ax[axis], -side); k.allows(u) {
					best, n, found = d, u, true
				}
			}
		}
		if found {
			s.mark(best, n, k.p, k.at)
		}
	}
	// What an edge says of a box deep in the ground is seldom the way out:
	// it only counts if nothing else does.
	deep := -0.5 * min(h.h[0], h.h[1], h.h[2])
	sure := len(s.marks)
	for i := range s.creases {
		c := &s.creases[i]
		edge := sub(c.b, c.a)
		var best mark
		found := false
		for axis := range 3 {
			x := cross(h.ax[axis], edge)
			if dot(x, x) < float32(1e-3*dot(edge, edge)) {
				continue // side by side: the corners and faces say it
			}
			n, _ := normalize(x)
			if !c.allows(n) {
				if n = neg(n); !c.allows(n) {
					continue
				}
			}
			p, q := h.edge(axis, neg(n))
			d := dot(sub(p, c.a), n)
			if d > reach || (found && d <= best.dist) {
				continue
			}
			if _, _, u, v, ok := c.across(p, sub(q, p), edge, 0.03); ok && (d >= 0 || sp.buried(madd(p, sub(q, p), u))) {
				best = mark{contact: contact{dist: d, normal: n, point: madd(c.a, edge, v)}, at: c.at}
				found = true
			}
		}
		if found && (best.dist >= deep || sure == 0) {
			s.marks = append(s.marks, best)
		}
	}
}

// faces reports whether the k-th corner is on the side of the box that most
// faces a surface with normal n.
func (h *hull) faces(k int, n vec3) bool {
	at, most := 0, float32(0)
	for i := range 3 {
		if d := dot(h.ax[i], n); abs(d) > abs(most) {
			at, most = i, d
		}
	}
	return k>>at&1 == 1 == (most < 0)
}

// meetGrounds is the part of meet for the grounds: h is how far the body
// gets without them.
func (sp *space) meetGrounds(b *body, p, q vec3, r float32, dir vec3, h sweepHit) sweepHit {
	if c, _, ok := sp.groundDistance(p, q, r, 1.5*skin, b.sh.mask); !ok || c.dist > 1.5*skin {
		return sp.sweepGrounds(p, q, r, dir, b.sh.mask, h)
	}
	if c, _, ok := sp.groundDistance(b.com, b.com, 0, 0, b.sh.mask); ok && c.dist <= 0 {
		return h // the solver has it
	}
	return sp.sweepGrounds(b.com, b.com, 0, dir, b.sh.mask, h)
}
