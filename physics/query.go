//god3:sim

package physics

import (
	"cmp"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/physics"
)

// Capsule casts, all-hits ray casts and overlap queries. They share the
// broadphase of RayCast and SphereCast (candidates), and add the trigger
// colliders when a Filter asks for them.

// query fills sp.cand like candidates, for no ignored shape, and adds the
// trigger colliders on a layer in f.Mask whose bounds overlap [lo, hi]
// when f.Triggers is set. A trigger's index is len(statics)+len(dyn)+i.
func (sp *space) query(lo, hi vec3, f physics.Filter) {
	sp.candidates(lo, hi, f.Mask, uuid.UUID{})
	if !f.Triggers {
		return
	}
	n := len(sp.statics) + len(sp.dyn)
	for i := range sp.trig {
		s := &sp.trig[i]
		if s.layer&f.Mask != 0 && overlaps(lo, hi, s.lo, s.hi) {
			sp.cand = append(sp.cand, int32(n+i))
		}
	}
}

// CapsuleCast implements [physics.Space].
func (sp *space) CapsuleCast(a, b mgl32.Vec3, radius float32, dir mgl32.Vec3, maxDist float32, mask uint32) (physics.Hit, bool) {
	d, l := normalize(dir)
	if l == 0 || !(maxDist > 0) || !(radius >= 0) || !finite(radius) || !finite3(a) || !finite3(b) || !finite3(d) {
		return physics.Hit{}, false
	}
	h := sp.sweep(a, b, radius, d, maxDist, mask, uuid.UUID{})
	if !h.hit {
		return physics.Hit{}, false
	}
	return physics.Hit{Entity: h.id, Point: h.point, Normal: h.normal, Distance: h.dist}, true
}

// RayCastAll implements [physics.Space]. Every candidate shape is cast
// against in RayCast's order; an entity's hit is its nearest, the first
// in that order on a tie (a mesh's shared edge), so the first hit is
// RayCast's when f.Triggers is off.
func (sp *space) RayCastAll(origin, dir mgl32.Vec3, maxDist float32, f physics.Filter, dst []physics.Hit) []physics.Hit {
	d, l := normalize(dir)
	if l == 0 || !(maxDist > 0) || !finite3(origin) || !finite3(d) {
		return dst
	}
	end := madd(origin, d, maxDist)
	sp.query(vmin(origin, end), vmax(origin, end), f)
	sp.hits = sp.hits[:0]
	for _, i := range sp.cand {
		s := sp.at(i)
		if t, n, ok := sp.colliderRay(s, origin, d, maxDist); ok {
			sp.hits = append(sp.hits, physics.Hit{Entity: s.id, Point: madd(origin, d, t), Normal: n, Distance: t})
		}
	}
	if len(sp.grounds) > 0 {
		sp.hits = sp.rayGroundsAll(origin, d, maxDist, f.Mask, sp.hits)
	}
	// Stable: equal entity and distance keep the cast order.
	slices.SortStableFunc(sp.hits, byEntityThenDistance)
	first := len(dst)
	for i := range sp.hits {
		if i > 0 && sp.hits[i].Entity == sp.hits[i-1].Entity {
			continue
		}
		dst = append(dst, sp.hits[i])
	}
	slices.SortFunc(dst[first:], byDistanceThenEntity)
	return dst
}

func byEntityThenDistance(a, b physics.Hit) int {
	if c := compareUUID(a.Entity, b.Entity); c != 0 {
		return c
	}
	return cmp.Compare(a.Distance, b.Distance)
}

func byDistanceThenEntity(a, b physics.Hit) int {
	if c := cmp.Compare(a.Distance, b.Distance); c != 0 {
		return c
	}
	return compareUUID(a.Entity, b.Entity)
}

// OverlapSphere implements [physics.Space]. A radius of 0 is a point.
func (sp *space) OverlapSphere(center mgl32.Vec3, radius float32, f physics.Filter, dst []uuid.UUID) []uuid.UUID {
	return sp.OverlapCapsule(center, center, radius, f, dst)
}

// OverlapCapsule implements [physics.Space].
func (sp *space) OverlapCapsule(a, b mgl32.Vec3, radius float32, f physics.Filter, dst []uuid.UUID) []uuid.UUID {
	if !(radius >= 0) || !finite(radius) || !finite3(a) || !finite3(b) {
		return dst
	}
	q := shape{a: a, b: b, radius: radius}
	q.bounds()
	return sp.overlap(&q, f, dst)
}

// OverlapBox implements [physics.Space]. A zero rotation is the identity;
// a negative half extent is invalid.
func (sp *space) OverlapBox(center mgl32.Vec3, rot mgl32.Quat, halfExtents mgl32.Vec3, f physics.Filter, dst []uuid.UUID) []uuid.UUID {
	if !finite3(center) || !finite3(halfExtents) || !(halfExtents[0] >= 0 && halfExtents[1] >= 0 && halfExtents[2] >= 0) {
		return dst
	}
	q := shape{box: true, center: center, rot: normQuat(rot), half: halfExtents}
	q.bounds()
	if !finite3(q.lo) || !finite3(q.hi) {
		return dst
	}
	return sp.overlap(&q, f, dst)
}

// overlap appends the entities of the candidates that overlap q, sorted
// by ID. Candidates are visited in index order: within the statics, the
// dynamic list and the triggers that is stable-ID order, so a mesh's
// triangles are consecutive and the rest of them are skipped once one
// overlaps.
func (sp *space) overlap(q *shape, f physics.Filter, dst []uuid.UUID) []uuid.UUID {
	sp.query(q.lo, q.hi, f)
	slices.Sort(sp.cand)
	first := len(dst)
	for _, i := range sp.cand {
		s := sp.at(i)
		if len(dst) > first && dst[len(dst)-1] == s.id {
			continue
		}
		if sp.colliderOverlap(q, s) {
			dst = append(dst, s.id)
		}
	}
	if len(sp.grounds) > 0 {
		dst = sp.overlapGrounds(q, f.Mask, dst)
	}
	// The lists are each in ID order; merge them, and drop an entity
	// found in two (a collider and a character on one entity).
	found := dst[first:]
	slices.SortFunc(found, compareUUID)
	return dst[:first+len(slices.Compact(found))]
}
