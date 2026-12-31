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
	// Match normalize inline here. Only the direction is needed.
	n := cross(sub(b, a), sub(c, a))
	if l := length(n); l < 1e-12 {
		n = vec3{}
	} else {
		n = scale(n, 1/l)
	}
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
	// Apart: try the endpoints and the three edges in order. Keep the
	// separation vector that gave the best squared distance.
	point := closestOnTriangle(p, a, b, c)
	gap := sub(p, point)
	best := dot(gap, gap)

	// When all vertices share a coordinate, every finite point computed
	// on the face or its edges has that coordinate too. If p is already
	// the nearer end on that axis, its squared gap is a lower bound even
	// after rounding. Matching it is enough since ties keep the first pair.
	floor := a[1] == b[1] && a[1] == c[1] && pointsAway(p[1], q[1], a[1])
	minimum := best == 0 || floor && best == float32(gap[1]*gap[1]) ||
		a[0] == b[0] && a[0] == c[0] && best == float32(gap[0]*gap[0]) && pointsAway(p[0], q[0], a[0]) ||
		a[2] == b[2] && a[2] == c[2] && best == float32(gap[2]*gap[2]) && pointsAway(p[2], q[2], a[2])
	if !minimum {
		refineTrianglePair(p, q, a, b, c, floor, &gap, &point, &best)
	}

	// Same tiny-length rule and product order as normalize.
	d := sqrt(best)
	if d < 1e-12 {
		return contact{dist: 0 - r, normal: scale(n, side), point: point}
	}
	return contact{dist: d - r, normal: scale(gap, 1/d), point: point}
}

// refineTrianglePair checks the other endpoint and all three edges.
// Keep this scratch work off the path for a definitive face contact.
func refineTrianglePair(p, q, a, b, c vec3, floor bool, gap, point *vec3, best *float32) {
	try := func(s, t vec3) {
		w := sub(s, t)
		if d := dot(w, w); d < *best {
			*gap, *point, *best = w, t, d
		}
	}
	// On a horizontal face the Y terms in closestOnTriangle are zero.
	// A vertical capsule projects to the same XZ point at both ends.
	// The farther end cannot improve the distance, but an edge can.
	vertical := floor && same(p[0], q[0]) && same(p[2], q[2])
	if !vertical && !sameVector(&p, &q) {
		try(q, closestOnTriangle(q, a, b, c))
	}

	// For a vertical segment moving away from a horizontal edge,
	// the directions are orthogonal and the closest parameter on
	// p-q is zero. Project onto each edge in XZ, in the same order.
	dy := q[1] - p[1]
	height2 := float32(dy * dy)
	if vertical && height2 > segmentEpsilon && finite(p[1]-a[1]) {
		// Reconstruct even at s=0 to preserve signed zeros.
		start := madd(p, sub(q, p), 0)
		edge := func(u, v vec3) {
			dir := sub(v, u)
			e := float32(dir[0]*dir[0]) + float32(dir[2]*dir[2])
			f := float32(dir[0]*(p[0]-u[0])) + float32(dir[2]*(p[2]-u[2]))
			// Keep the general solver for tiny edges, overflow and
			// f=0, where adding b*s can change the sign of zero.
			if e <= segmentEpsilon || !finite(float32(height2*e)) || !finite(f) || f == 0 {
				try(closestSegments(p, q, u, v))
				return
			}
			// As in closestSegments, leave an underflowed -0 intact.
			t := f / e
			if t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
			try(start, madd(u, dir, t))
		}
		edge(a, b)
		edge(b, c)
		edge(c, a)
	} else {
		try(closestSegments(p, q, a, b))
		try(closestSegments(p, q, b, c))
		try(closestSegments(p, q, c, a))
	}
}

func pointsAway(p, q, plane float32) bool {
	return p > plane && q >= p || p < plane && q <= p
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
