//god3:sim

package flat

import (
	"cmp"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// Hit is where a query met a collider.
type Hit struct {
	// ID is the collider's or the character's.
	ID uuid.UUID
	// Point is the contact point, Normal the surface normal there, facing
	// the query.
	Point, Normal mgl32.Vec2
	// Distance is how far the query travelled before the hit.
	Distance float32
}

// Queries see colliders where they are now, and characters where the last
// step left them. An invalid query, with a zero or non-finite direction or
// a malformed shape, finds nothing.

// RayCast returns the nearest collider or character along a ray from
// origin in direction dir (any length but zero) within maxDist, on a layer
// in mask. Triggers are not hit. A ray starting inside a shape hits it at
// distance 0, with its normal against dir. An infinite maxDist is allowed.
func (s *Space) RayCast(origin, dir mgl32.Vec2, maxDist float32, mask uint32) (Hit, bool) {
	return s.Cast(Circle(0), origin, 0, dir, maxDist, mask)
}

// RayCastAll appends to dst every collider and character along the ray,
// one Hit each, sorted by distance then ID, and returns the extended
// slice. It allocates only to grow dst.
func (s *Space) RayCastAll(origin, dir mgl32.Vec2, maxDist float32, f physics.Filter, dst []Hit) []Hit {
	return s.CastAll(Circle(0), origin, 0, dir, maxDist, f, dst)
}

// Cast is RayCast for a shape: a [Circle], a [Capsule], a [Box] or a
// [Polygon] that moves from position, turned by rotation. Something it
// touches at the start, or slides along, is not hit unless the cast moves
// into it.
func (s *Space) Cast(shape Shape, position mgl32.Vec2, rotation float32, dir mgl32.Vec2, maxDist float32, mask uint32) (Hit, bool) {
	q, ok := newQuery(&shape, position, rotation, dir, maxDist)
	if !ok {
		return Hit{}, false
	}
	var best Hit
	found := false
	var w walk
	w.along(&s.tree, q.lo, q.hi, q.d, q.dist)
	for i, ok := w.next(); ok; i, ok = w.next() {
		it := &s.items[i]
		if it.Trigger || it.Layer&mask == 0 {
			continue
		}
		h, ok := q.hit(it)
		if !ok || (found && byDistance(h, best) >= 0) {
			continue
		}
		best, found = h, true
		// Keep what ties with it once the distance is a float32.
		w.limit(min(q.dist, float64(float64(h.Distance)*(1+1e-6))+graze))
	}
	return best, found
}

// CastAll is RayCastAll for a shape.
func (s *Space) CastAll(shape Shape, position mgl32.Vec2, rotation float32, dir mgl32.Vec2, maxDist float32, f physics.Filter, dst []Hit) []Hit {
	q, ok := newQuery(&shape, position, rotation, dir, maxDist)
	if !ok {
		return dst
	}
	first := len(dst)
	var w walk
	w.along(&s.tree, q.lo, q.hi, q.d, q.dist)
	for i, ok := w.next(); ok; i, ok = w.next() {
		it := &s.items[i]
		if (it.Trigger && !f.Triggers) || it.Layer&f.Mask == 0 {
			continue
		}
		if h, ok := q.hit(it); ok {
			dst = append(dst, h)
		}
	}
	slices.SortFunc(dst[first:], byDistance)
	return dst
}

func byDistance(a, b Hit) int {
	if c := cmp.Compare(a.Distance, b.Distance); c != 0 {
		return c
	}
	return a.ID.Compare(b.ID)
}

// Overlap appends to dst the ID of every collider and character that
// overlaps the shape at position, turned by rotation, sorted, and returns
// the extended slice. Touching without overlapping does not count.
func (s *Space) Overlap(shape Shape, position mgl32.Vec2, rotation float32, f physics.Filter, dst []uuid.UUID) []uuid.UUID {
	if shape.check() != nil || checkPose(position, rotation) != nil {
		return dst
	}
	var h hull
	h.place(&shape, rotate(float64(rotation)))
	pos := wide(position)
	first := len(dst)
	var w walk
	w.over(&s.tree, add(pos, h.lo), add(pos, h.hi))
	for i, ok := w.next(); ok; i, ok = w.next() {
		it := &s.items[i]
		if (it.Trigger && !f.Triggers) || it.Layer&f.Mask == 0 {
			continue
		}
		if overlap(&it.hull, it.pos, &h, pos) {
			dst = append(dst, it.ID)
		}
	}
	slices.SortFunc(dst[first:], uuid.UUID.Compare)
	return dst
}

// overlap reports whether two placed hulls overlap by more than rounding.
func overlap(b *hull, bp vec, a *hull, ap vec) bool {
	var p poly
	p.between(b, bp, a, ap)
	sep, _ := p.separation()
	return sep < -graze
}

// query is a cast being answered.
type query struct {
	hull   hull
	pos, d vec
	dist   float64
	slop   float64
	lo, hi vec
	ray    bool
}

func newQuery(shape *Shape, pos mgl32.Vec2, rot float32, dir mgl32.Vec2, maxDist float32) (query, bool) {
	if shape.check() != nil || checkPose(pos, rot) != nil || !(maxDist > 0) {
		return query{}, false
	}
	d, l := normalize(wide(dir))
	if l == 0 || math.IsInf(l, 0) || math.IsNaN(l) {
		return query{}, false
	}
	q := query{pos: wide(pos), d: d, dist: min(float64(maxDist), 8*maxCoord), slop: graze}
	if q.ray = shape.kind == kindCircle && shape.radius == 0; q.ray {
		q.slop = -graze / 10
	}
	q.hull.place(shape, rotate(float64(rot)))
	pad := vec{graze, graze}
	q.lo, q.hi = sub(add(q.pos, q.hull.lo), pad), add(add(q.pos, q.hull.hi), pad)
	return q, true
}

func (q *query) hit(it *item) (Hit, bool) {
	var p poly
	p.between(&it.hull, it.pos, &q.hull, q.pos)
	im := p.cast(q.d, q.dist, 0, q.slop)
	if !im.hit {
		return Hit{}, false
	}
	h := Hit{ID: it.ID, Distance: float32(im.t)}
	at := madd(q.pos, q.d, im.t)
	switch {
	case !q.ray:
		at = contactPoint(&it.hull, it.pos, &q.hull, at, im.n)
	case im.inside:
		at, im.n = add(at, q.hull.v[0]), neg(q.d)
	default:
		at = add(at, q.hull.v[0])
	}
	h.Point, h.Normal = at.narrow(), im.n.narrow()
	return h, true
}
