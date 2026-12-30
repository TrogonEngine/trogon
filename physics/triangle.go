//god3:sim

package physics

import "math"

// Triangle shapes: the triangles of mesh colliders, double-sided.

// closestOnTriangle returns the point of triangle a-b-c closest to p
// (Ericson, Real-Time Collision Detection, 5.1.5).
func closestOnTriangle(p, a, b, c vec3) vec3 {
	ab, ac, ap := sub(b, a), sub(c, a), sub(p, a)
	d1, d2 := dot(ab, ap), dot(ac, ap)
	if d1 <= 0 && d2 <= 0 {
		return a
	}
	bp := sub(p, b)
	d3, d4 := dot(ab, bp), dot(ac, bp)
	if d3 >= 0 && d4 <= d3 {
		return b
	}
	vc := float32(d1*d4) - float32(d3*d2)
	if vc <= 0 && d1 >= 0 && d3 <= 0 {
		return madd(a, ab, d1/(d1-d3))
	}
	cp := sub(p, c)
	d5, d6 := dot(ab, cp), dot(ac, cp)
	if d6 >= 0 && d5 <= d6 {
		return c
	}
	vb := float32(d5*d2) - float32(d1*d6)
	if vb <= 0 && d2 >= 0 && d6 <= 0 {
		return madd(a, ac, d2/(d2-d6))
	}
	va := float32(d3*d6) - float32(d5*d4)
	if va <= 0 && d4-d3 >= 0 && d5-d6 >= 0 {
		return madd(b, sub(c, b), (d4-d3)/((d4-d3)+(d5-d6)))
	}
	denom := 1 / (va + vb + vc)
	return madd(madd(a, ab, float32(vb*denom)), ac, float32(vc*denom))
}

// inTriangle reports whether x, on the triangle's plane with normal n, is
// inside it or on its edges.
func inTriangle(x, a, b, c, n vec3) bool {
	return dot(cross(sub(b, a), sub(x, a)), n) >= 0 &&
		dot(cross(sub(c, b), sub(x, b)), n) >= 0 &&
		dot(cross(sub(a, c), sub(x, c)), n) >= 0
}

// segmentTriangle returns the contact between the rounded segment p-q of
// radius r and the triangle a-b-c.
func segmentTriangle(p, q vec3, r float32, a, b, c vec3) contact {
	n, _ := normalize(cross(sub(b, a), sub(c, a)))
	sp, sq := dot(sub(p, a), n), dot(sub(q, a), n)
	// The side the segment is on: that of its midpoint.
	side := float32(1)
	if sp+sq < 0 {
		side = -1
	}
	if (sp <= 0 && sq >= 0) || (sp >= 0 && sq <= 0) {
		x := p
		if sp != sq {
			x = madd(p, sub(q, p), sp/(sp-sq))
		}
		if inTriangle(x, a, b, c, n) {
			// The segment passes through the triangle: push it out to the
			// midpoint's side, by the depth of the end across.
			depth := max(0, float32(-side*sp), float32(-side*sq))
			return contact{dist: -(r + depth), normal: scale(n, side), point: x}
		}
	}
	// Apart: the closest pair has an end of the segment or an edge of the
	// triangle in it.
	bs, bt := p, closestOnTriangle(p, a, b, c)
	w := sub(bs, bt)
	best := dot(w, w)
	try := func(s, t vec3) {
		w := sub(s, t)
		if d := dot(w, w); d < best {
			bs, bt, best = s, t, d
		}
	}
	// A sphere has just one endpoint. Testing it again cannot improve best.
	if !sameVector(&p, &q) {
		try(q, closestOnTriangle(q, a, b, c))
	}
	s1, t1 := closestSegments(p, q, a, b)
	try(s1, t1)
	s1, t1 = closestSegments(p, q, b, c)
	try(s1, t1)
	s1, t1 = closestSegments(p, q, c, a)
	try(s1, t1)
	nn, d := normalize(sub(bs, bt))
	if d == 0 {
		nn = scale(n, side)
	}
	return contact{dist: d - r, normal: nn, point: bt}
}

// rayTriangle returns where a ray from o along the unit direction d meets
// the triangle a-b-c within maxDist, from either side, with the normal
// facing back along the ray. The side of an edge that the ray passes comes
// from the two ends of the edge alone, with the same bits but for the sign
// in the triangle beyond it: no ray goes through between the two.
func rayTriangle(o, d vec3, maxDist float32, a, b, c vec3) (float32, vec3, bool) {
	from, dir := wide3(o), wide3(d)
	pa, pb, pc := sub64(wide3(a), from), sub64(wide3(b), from), sub64(wide3(c), from)
	u, v, w := dot64(dir, cross64(pb, pc)), dot64(dir, cross64(pc, pa)), dot64(dir, cross64(pa, pb))
	if (u < 0 || v < 0 || w < 0) && (u > 0 || v > 0 || w > 0) {
		return 0, vec3{}, false
	}
	n := cross64(sub64(pb, pa), sub64(pc, pa))
	det := dot64(n, dir)
	if math.Abs(det) < 1e-12 {
		return 0, vec3{}, false
	}
	t := float32(dot64(n, pa) / det)
	if !(t >= 0 && t <= maxDist) {
		return 0, vec3{}, false
	}
	if det > 0 {
		n = scale64(n, -1)
	}
	n, _ = norm64(n)
	return t, narrow3(n), true
}
