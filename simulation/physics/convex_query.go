//god3:sim

package physics

import (
	"errors"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// ConvexPart places a convex hull in metres. Rotation is about the input
// points' origin, followed by Position. A zero quaternion is the identity.
type ConvexPart struct {
	Hull     *ConvexHull
	Position mgl32.Vec3
	Rotation mgl32.Quat
}

// Compound is the union of one or more hulls in a shared local frame.
// Use [SetCompound] for rigid-body contacts or [Compound.Overlap] for queries.
type Compound []ConvexPart

// polytope is expressed relative to the first hull's origin to keep
// projections precise far from the world origin.
type polytope struct {
	points, normals, edges []vec3
}

// A triangulated convex hull of N vertices has 2N-4 faces and 3N-6 edges.
type hullScratch struct {
	points  [MaxConvexPoints]vec3
	normals [2*MaxConvexPoints - 4]vec3
	edges   [3*MaxConvexPoints - 6]vec3
}

func (s *hullScratch) pose(h *ConvexHull, offset vec3, rotation quat) (polytope, bool) {
	if h == nil || len(h.points) < 4 || !finite3(offset) || !finite3(rotation.V) || !finite(rotation.W) {
		return polytope{}, false
	}
	r := normQuat(rotation)
	for i, p := range h.points {
		s.points[i] = add(offset, rotate(r, p))
		if !finite3(s.points[i]) {
			return polytope{}, false
		}
	}
	for i, f := range h.faces {
		s.normals[i] = rotate(r, f.normal)
	}
	for i, e := range h.edges {
		s.edges[i] = rotate(r, e)
	}
	return polytope{s.points[:len(h.points)], s.normals[:len(h.faces)], s.edges[:len(h.edges)]}, true
}

// Penetration returns the direction and distance to move a out of b,
// with both poses in the same frame. Touching, separated or invalid
// parts return zero values and false.
func (a ConvexPart) Penetration(b ConvexPart) (normal mgl32.Vec3, depth float32, ok bool) {
	var sa, sb hullScratch
	x, valid := sa.pose(a.Hull, vec3{}, a.Rotation)
	if !valid {
		return vec3{}, 0, false
	}
	y, valid := sb.pose(b.Hull, sub(b.Position, a.Position), b.Rotation)
	if !valid {
		return vec3{}, 0, false
	}
	return x.penetration(y)
}

func (p polytope) project(n vec3) (float32, float32) {
	lo := dot(p.points[0], n)
	hi := lo
	for _, v := range p.points[1:] {
		d := dot(v, n)
		lo, hi = min(lo, d), max(hi, d)
	}
	return lo, hi
}

func (p polytope) bounds() (lo, hi vec3) {
	lo, hi = p.points[0], p.points[0]
	for _, v := range p.points[1:] {
		lo, hi = vmin(lo, v), vmax(hi, v)
	}
	return lo, hi
}

// ball returns a ball inside p. Its normals name every face plane, perhaps
// only up to sign, so the nearest support on either side bounds the radius.
func (p polytope) ball() (vec3, float32) {
	var c vec3
	for _, v := range p.points {
		c = add(c, v)
	}
	c = scale(c, 1/float32(len(p.points)))
	r := float32(math.Inf(1))
	for _, n := range p.normals {
		lo, hi := p.project(n)
		at := dot(c, n)
		r = min(r, hi-at, at-lo)
	}
	if !(r > 0) || !finite(r) {
		return c, 0
	}
	return c, r
}

func (a polytope) penetration(b polytope) (vec3, float32, bool) {
	n, depth, ok := a.contact(b, 0)
	if !ok || depth <= 0 {
		return vec3{}, 0, false
	}
	return n, depth, true
}

// Faces and all cross-products of edge directions cover the separating
// axes. Compare both ways out on each axis for containment as well. A
// negative depth within the solver's speculative margin is a small gap.
func (a polytope) contact(b polytope, margin float32) (vec3, float32, bool) {
	if len(a.points) == 0 || len(b.points) == 0 {
		return vec3{}, 0, false
	}
	// Most pairs are far apart. Their bounds show it without an axis search.
	al, ah := a.bounds()
	bl, bh := b.bounds()
	for i := range 3 {
		if al[i]-bh[i] > margin || bl[i]-ah[i] > margin {
			return vec3{}, 0, false
		}
	}
	best := float32(math.Inf(1))
	var normal vec3
	overlap := func(n vec3) bool {
		axis, l := normalize(n)
		if l == 0 {
			return true
		}
		al, ah := a.project(axis)
		bl, bh := b.project(axis)
		if !(al-bh <= margin && bl-ah <= margin) {
			return false
		}
		if d := bh - al; d < best {
			best, normal = d, axis
		}
		if d := ah - bl; d < best {
			best, normal = d, neg(axis)
		}
		return true
	}
	for _, normals := range [2][]vec3{a.normals, b.normals} {
		for _, n := range normals {
			if !overlap(n) {
				return vec3{}, 0, false
			}
		}
	}
	// The balls inside the two shapes bound the overlap on any axis from
	// below. Skip the projections where that already exceeds the best.
	ca, ra := a.ball()
	cb, rb := b.ball()
	between, inner := sub(cb, ca), ra+rb
	slack := float32(1e-5 * (inner + length(between)))
	for _, e := range a.edges {
		for _, f := range b.edges {
			n := cross(e, f)
			if room := inner - best - slack; room > 0 && float32(room*room)*dot(n, n) > float32(dot(between, n)*dot(between, n)) {
				continue
			}
			if !overlap(n) {
				return vec3{}, 0, false
			}
		}
	}
	if !finite(best) {
		return vec3{}, 0, false
	}
	return normal, best, true
}

// Overlap appends each overlapping entity once in stable ID order. Position
// and rotation place the entire compound. Layers, optional triggers, mesh
// surfaces, solid terrain and touching follow physics.Space.OverlapBox.
// For [SetCompound] registrations this tests each part of the target.
// Pass the space installed by this plugin and call on the simulation thread.
// Invalid input returns the original slice and an error.
func (parts Compound) Overlap(world physics.Space, position mgl32.Vec3, rotation mgl32.Quat, f physics.Filter, dst []uuid.UUID) ([]uuid.UUID, error) {
	sp, ok := world.(*space)
	if !ok || sp == nil {
		return dst, errors.New("physics: compound query requires this plugin's space")
	}
	if len(parts) == 0 || !finite3(position) || !finite3(rotation.V) || !finite(rotation.W) {
		return dst, errors.New("physics: empty compound or invalid pose")
	}
	r := normQuat(rotation)
	original := dst
	start := len(dst)
	var scratch hullScratch
	for _, part := range parts {
		origin := add(position, rotate(r, part.Position))
		if !finite3(origin) || !finite3(part.Rotation.V) || !finite(part.Rotation.W) {
			return original, errors.New("physics: invalid part pose")
		}
		q, valid := scratch.pose(part.Hull, vec3{}, mulQuat(r, normQuat(part.Rotation)))
		if !valid {
			return original, errors.New("physics: invalid convex part")
		}
		lo, hi := q.bounds()
		if !finite3(add(origin, lo)) || !finite3(add(origin, hi)) {
			return original, errors.New("physics: compound bounds overflow")
		}
		sp.query(add(origin, lo), add(origin, hi), f)
		slices.Sort(sp.cand)
		first := len(dst)
		for _, i := range sp.cand {
			s := sp.at(i)
			if len(dst) > first && dst[len(dst)-1] == s.id {
				continue
			}
			if q.intersects(sp, s, origin, part.Hull) {
				dst = append(dst, s.id)
			}
		}
		for i := range sp.grounds {
			if q.inGround(sp, i, origin, lo, hi, f.Mask) {
				dst = append(dst, sp.grounds[i].id)
			}
		}
	}
	hits := dst[start:]
	slices.SortFunc(hits, compareUUID)
	return dst[:start+len(slices.Compact(hits))], nil
}

func (q polytope) intersects(sp *space, s *shape, origin vec3, h *ConvexHull) bool {
	switch {
	case s.unbuilt():
		return false
	case s.parts != nil:
		for i := range s.pieces() {
			if p := s.piece(i); q.intersects(sp, &p, origin, h) {
				return true
			}
		}
		return false
	case s.cvx != nil:
		var scratch hullScratch
		_, _, ok := q.penetration(scratch.solid(s, s.cvx.solid, 0, origin).polytope)
		return ok
	case s.tri:
		return q.triangle(sub(s.a, origin), sub(s.b, origin), sub(s.c, origin))
	case s.box:
		var scratch hullScratch
		parts := sp.parts(s)
		for i := range max(1, len(parts)) {
			target := scratch.solid(s, parts, i, origin)
			if _, _, ok := q.penetration(target.polytope); ok {
				return true
			}
		}
		return false
	}
	// Clip the centre segment against the open hull. For a rounded
	// segment also test its distance to each boundary triangle. A
	// zero-radius segment lying on an edge only touches the hull.
	p, r := sub(s.a, origin), sub(s.b, origin)
	enter, exit := float32(0), float32(1)
	for i, f := range h.faces {
		a, b, c := q.points[f.a], q.points[f.b], q.points[f.c]
		u, v := dot(sub(p, a), q.normals[i]), dot(sub(r, a), q.normals[i])
		if min(u, v) >= s.radius {
			return false
		}
		if s.radius > 0 && segmentTriangle(p, r, s.radius, a, b, c).dist < 0 {
			return true
		}
		switch {
		case min(u, v) >= 0:
			enter = 1
		case u >= 0:
			enter = max(enter, u/(u-v))
		case v >= 0:
			exit = min(exit, u/(u-v))
		}
	}
	return enter < exit
}

func (q polytope) triangle(a, b, c vec3) bool {
	points := [3]vec3{a, b, c}
	edges := [3]vec3{sub(b, a), sub(c, b), sub(a, c)}
	normals := [1]vec3{cross(edges[0], edges[1])}
	_, _, ok := q.penetration(polytope{points[:], normals[:], edges[:]})
	return ok
}

// As for box queries, a ground is solid beneath its triangles. A peak or
// wall may cross the hull even when none of its vertices are submerged.
func (q polytope) inGround(sp *space, i int, origin, lo, hi vec3, mask uint32) bool {
	pad := vec3{pace, pace, pace}
	if !sp.around(origin, sub(lo, pad), add(hi, pad), mask, i) {
		return false
	}
	for _, p := range q.points {
		if _, ok := sp.under(p); ok {
			return true
		}
	}
	sp.gather()
	for j := range sp.soil.facets {
		f := &sp.soil.facets[j]
		if q.triangle(f.a, f.b, f.c) || f.kind == wallFacet && q.triangle(f.b, f.d, f.c) {
			return true
		}
	}
	return false
}
