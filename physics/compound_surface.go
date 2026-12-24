//god3:sim

package physics

import "math"

// round measures the separation from a rounded segment to one solid.
// Outside, the closest point is on a boundary triangle. When the centre
// segment penetrates, use the minimum separating translation of the bare
// segment, then add the radius. This also covers a capsule entirely inside.
func (h *contactHull) round(p, q vec3, r float32) contact {
	segment := polytope{points: []vec3{p, q}, edges: []vec3{sub(q, p)}}
	if n, d, ok := segment.contact(h.polytope, 0); ok {
		a, b := h.supportEdge(n)
		x := p
		if dot(n, q) < dot(n, p) {
			x = q
		}
		y := madd(x, n, d)
		if abs(dot(n, sub(q, p))) < 1e-5 {
			_, y = closestSegments(madd(p, n, d), madd(q, n, d), a, b)
			if dot(h.facing(n), n) > .99999 {
				y = madd(p, n, d)
			}
		}
		return contact{dist: -d - r, normal: n, point: y}
	}
	best := contact{dist: math.MaxFloat32}
	for _, f := range h.h.faces {
		c := segmentTriangle(p, q, r, h.points[f.a], h.points[f.b], h.points[f.c])
		if c.dist < best.dist {
			best = c
		}
	}
	return best
}

func (sp *space) distance(s *shape, p, q vec3, r float32) contact {
	parts := sp.parts(s)
	if len(parts) == 0 {
		return s.distance(p, q, r)
	}
	var scratch hullScratch
	best := contact{dist: math.MaxFloat32}
	for i := range parts {
		h := scratch.solid(s, parts, i, s.center)
		c := h.round(sub(p, s.center), sub(q, s.center), r)
		if c.dist < best.dist {
			best = c
		}
	}
	best.point = add(best.point, s.center)
	return best
}

func (s *patches) roundCompound(a, b *shape, parts Compound, margin float32) {
	var scratch hullScratch
	for i := range parts {
		h := scratch.solid(b, parts, i, b.center)
		c := h.round(sub(a.a, b.center), sub(a.b, b.center), a.radius)
		if c.dist > margin {
			continue
		}
		if a.a != a.b {
			for f, k := h.nextFace(c.normal, 0); k != 0; f, k = h.nextFace(c.normal, k) {
				for j := range f.count {
					f.v[j] = add(f.v[j], b.center)
				}
				s.lying(a, &f, margin)
			}
		}
		s.add(c.normal, add(b.center, madd(c.point, c.normal, c.dist/2)), c.dist)
	}
}

func trianglePoly(a, b, c vec3) polytope {
	edges := []vec3{sub(b, a), sub(c, b), sub(a, c)}
	n, _ := normalize(cross(edges[0], edges[1]))
	return polytope{[]vec3{a, b, c}, []vec3{n}, edges}
}

// Mesh triangles have two sides. Clip the incident face on the side
// selected by SAT and discard artificial edges between adjacent triangles.
func (s *patches) meshParts(a *shape, parts Compound, run trail, margin float32) {
	var scratch hullScratch
	for i := range parts {
		h := scratch.solid(a, parts, i, a.center)
		for k, index := range run.idx {
			t := &run.shapes[index]
			tri := trianglePoly(sub(t.a, a.center), sub(t.b, a.center), sub(t.c, a.center))
			n, d, ok := h.contact(tri, margin)
			if !ok {
				continue
			}
			ref := triangleFace(t, madd(t.a, n, 1))
			hit := false
			if dot(n, ref.n) > .99999 {
				dir := h.facing(neg(n))
				for p, j := h.nextFace(dir, 0); j != 0; p, j = h.nextFace(dir, j) {
					for v := range p.count {
						p.v[v] = add(p.v[v], a.center)
					}
					if s.faces(&ref, &p, true, false, margin) {
						hit = true
					}
				}
			}
			if hit {
				continue
			}
			x, y := h.supportEdge(neg(n))
			u, v := add(a.center, x), add(a.center, y)
			c := segmentTriangle(madd(u, n, d), madd(v, n, d), 0, t.a, t.b, t.c)
			if dot(n, ref.n) < samePlane && run.covered(k, c.point, n, ref.n) {
				continue
			}
			s.add(n, madd(c.point, n, -d/2), -d)
		}
	}
}

// Use the terrain's exposed features, so a flat cell diagonal or the
// shared boundary between two tiles never acts as a wall.
func (sp *space) groundParts(sh *shape, parts Compound, reach float32) {
	s := &sp.soil
	s.marks = s.marks[:0]
	var scratch hullScratch
	for i := range parts {
		h := scratch.solid(sh, parts, i, s.base)
		for _, x := range h.points {
			if m, ok := sp.under(x); ok {
				s.marks = append(s.marks, m)
				continue
			}
			for _, f := range s.facets {
				if d := dot(sub(x, f.a), f.n); d >= -1e-4 && d <= reach {
					if y := madd(x, f.n, -d); f.holds(y, rim) {
						s.mark(d, f.n, y, f.at)
					}
				}
			}
		}
		for _, p := range s.peaks {
			best := float32(-math.MaxFloat32)
			var n vec3
			for j, f := range h.h.faces {
				if d := dot(sub(p.p, h.points[f.a]), h.normals[j]); d > best {
					best, n = d, neg(h.normals[j])
				}
			}
			if best <= reach && p.allows(n) {
				s.mark(best, n, p.p, p.at)
			}
		}
		for _, c := range s.creases {
			edge := sub(c.b, c.a)
			for _, e := range h.h.segments {
				x := h.points[e[0]]
				along := sub(h.points[e[1]], x)
				n, d, u, v, ok := c.across(x, along, edge, 1e-4)
				if !ok || d > reach {
					continue
				}
				lo, _ := h.project(n)
				if dot(x, n)-lo <= rim && (d >= 0 || sp.buried(madd(x, along, u))) {
					s.mark(d, n, madd(c.a, edge, v), c.at)
				}
			}
		}
	}
}
