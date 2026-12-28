//god3:sim

package physics

import (
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/physics"
)

// skin is the gap kept between a moving capsule and what it touches, so
// that sliding along a surface does not start inside it.
const skin = 0.005

// space is one world's collision state. It implements [physics.Space].
//
//god3:world
type space struct {
	kin, prior  []shape
	pushes      []translation
	crushed     []physics.Crushed
	statics     []shape // static colliders and mesh triangles, sorted by stable ID
	keys        []shape // the static colliders statics was built from (a mesh is one record)
	scan        []shape // this tick's static colliders, compared with keys
	order       []int   // scan indices in stable ID order, validated each tick
	keyAt       []int   // inverse of order, discarded on restore
	changedKeys []int   // bounded scratch for sparse changes, in scan order
	loading     int     // mesh colliders whose mesh is not loaded yet
	tree        bvh
	grid        dynamicGrid
	dyn         []shape // kinematic colliders, characters and rigid bodies, sorted by stable ID
	trig        []shape // trigger colliders, sorted by stable ID
	rebuilt     uint64  // how many times the BVH was built (for tests)

	// Each pass visits a contiguous prefix of colliders in storage order.
	// visitedWas excludes stale entries after a shorter pass. scanSame counts the
	// statics in scan at the place they had in the last step's scan, of
	// scanWas.
	inputs                           []colliderInput
	colliders                        []seenCollider // geometry and mass at the same index as inputs
	visited, visitedWas              int
	scanSame, scanWas                int
	bodyOrder, charOrder, jointOrder refOrder
	others                           []jointOther // by joint, in stable-ID order

	cand []int32       // query scratch: statics, then len(statics)+dynamic index, then triggers (query)
	hits []physics.Hit // RayCastAll scratch

	boxing boxScratch // BoxCast scratch

	compounds       []compoundBinding // by stable collider ID
	compoundChanged bool              // invalidate prior contact geometry

	pairs, prev []pair
	events      []physics.TriggerEvent

	hasDecks bool
	grounds  []ground   // by ID
	ploughed []ploughed // where grounds changed since the last step, by ID
	soil     soil       // what is near the query under way

	d dynamics // rigid bodies
}

type pair struct{ trigger, other uuid.UUID }

func (sp *space) Crushed() []physics.Crushed { return sp.crushed }

// Events implements [physics.Space].
func (sp *space) Events() []physics.TriggerEvent { return sp.events }

// Loading implements [physics.Space].
func (sp *space) Loading() int { return sp.loading }

// at returns candidate i.
func (sp *space) at(i int32) *shape {
	if int(i) < len(sp.statics) {
		return &sp.statics[i]
	}
	if j := int(i) - len(sp.statics); j < len(sp.dyn) {
		return &sp.dyn[j]
	}
	return &sp.trig[int(i)-len(sp.statics)-len(sp.dyn)]
}

// candidates fills sp.cand with the blocking shapes on a layer in mask
// whose bounds overlap [lo, hi], except ignore.
func (sp *space) candidates(lo, hi vec3, mask uint32, ignore uuid.UUID) {
	sp.cand = sp.tree.overlap(sp.statics, lo, hi, sp.cand[:0])
	n := len(sp.statics)
	if len(sp.dyn) < dynamicThreshold || !sp.indexedCandidates(lo, hi, n) {
		for i := range sp.dyn {
			if overlaps(lo, hi, sp.dyn[i].lo, sp.dyn[i].hi) {
				sp.cand = append(sp.cand, int32(n+i))
			}
		}
	}
	k := 0
	for _, i := range sp.cand {
		s := sp.at(i)
		if s.trigger || s.layer&mask == 0 || (ignore != uuid.UUID{} && s.id == ignore) {
			continue
		}
		sp.cand[k] = i
		k++
	}
	sp.cand = sp.cand[:k]
}

// sweepHit is where a sweep stopped.
type sweepHit struct {
	dist   float32 // travelled
	gap    float32 // from there to the shape
	normal vec3
	point  vec3
	id     uuid.UUID
	hit    bool
}

// sweep moves the rounded segment p-q of radius r along the unit
// direction dir, up to maxDist, and stops it skin short of the first
// shape it would enter (conservative advancement: it advances by the gap
// to the nearest surface, which nothing can close faster). Shapes it
// already touches but moves away from or along do not stop it.
func (sp *space) sweep(p, q vec3, r float32, dir vec3, maxDist float32, mask uint32, ignore uuid.UUID) sweepHit {
	return sp.sweepExcept(p, q, r, dir, maxDist, mask, ignore, uuid.UUID{})
}
func (sp *space) sweepExcept(p, q vec3, r float32, dir vec3, maxDist float32, mask uint32, ignore, pusher uuid.UUID) sweepHit {
	lo, hi := sweptBounds(p, q, r, dir, maxDist)
	sp.candidates(lo, hi, mask, ignore)
	h := sp.advance(p, q, r, dir, maxDist, pusher)
	if len(sp.grounds) > 0 {
		h = sp.sweepGrounds(p, q, r, dir, mask, h)
	}
	return h
}

// sweptBounds is the bounds of a sweep, with the skin around them.
func sweptBounds(p, q vec3, r float32, dir vec3, maxDist float32) (lo, hi vec3) {
	end := scale(dir, maxDist)
	pad := vec3{r + skin, r + skin, r + skin}
	lo = sub(vmin(vmin(p, q), vmin(add(p, end), add(q, end))), pad)
	hi = add(vmax(vmax(p, q), vmax(add(p, end), add(q, end))), pad)
	return lo, hi
}

// advance is a sweep against the shapes in sp.cand but pusher's.
func (sp *space) advance(p, q vec3, r float32, dir vec3, maxDist float32, pusher uuid.UUID) sweepHit {
	var exact sweepHit
	if len(sp.compounds) > 0 {
		keep := sp.cand[:0]
		for _, i := range sp.cand {
			s := sp.at(i)
			if len(sp.parts(s)) == 0 {
				keep = append(keep, i)
				continue
			}
			if s.id == pusher {
				continue
			}
			h := sp.castRound(s, p, q, r, dir, maxDist)
			if h.hit && (!exact.hit || h.dist < exact.dist || h.dist == exact.dist && uuidLess(h.id, exact.id)) {
				exact = h
			}
		}
		sp.cand = keep
		if exact.hit {
			maxDist = exact.dist
		}
	}
	t := float32(0)
	for range 32 {
		gap := maxDist - t
		var best contact
		var bestID uuid.UUID
		blocked := false
		cp, cq := madd(p, dir, t), madd(q, dir, t)
		for _, i := range sp.cand {
			s := sp.at(i)
			if pusher != (uuid.UUID{}) && s.id == pusher {
				continue
			}
			c := s.distance(cp, cq, r)
			if c.dist <= float32(skin*1.5) {
				if dot(dir, c.normal) < -1e-4 { // moving into it
					if !blocked || c.dist < best.dist || (c.dist == best.dist && uuidLess(s.id, bestID)) {
						best, bestID, blocked = c, s.id, true
					}
				}
				continue
			}
			gap = min(gap, c.dist-skin)
		}
		if blocked {
			return sweepHit{dist: t, gap: best.dist, normal: best.normal, point: best.point, id: bestID, hit: true}
		}
		if gap <= 1e-6 {
			break
		}
		t = min(maxDist, t+gap)
		if t >= maxDist {
			break
		}
	}
	if exact.hit && t >= exact.dist-1e-6 {
		return exact
	}
	return sweepHit{dist: t}
}

func uuidLess(a, b uuid.UUID) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// RayCast implements [physics.Space].
func (sp *space) RayCast(origin, dir mgl32.Vec3, maxDist float32, mask uint32) (physics.Hit, bool) {
	d, l := normalize(dir)
	if l == 0 || !(maxDist > 0) || !finite3(origin) || !finite3(d) {
		return physics.Hit{}, false
	}
	return sp.ray(origin, d, maxDist, mask, uuid.UUID{})
}

// ray is RayCast for a unit direction, skipping the shape ignore.
func (sp *space) ray(origin, d vec3, maxDist float32, mask uint32, ignore uuid.UUID) (physics.Hit, bool) {
	end := madd(origin, d, maxDist)
	sp.candidates(vmin(origin, end), vmax(origin, end), mask, ignore)
	var best physics.Hit
	found := false
	for _, i := range sp.cand {
		s := sp.at(i)
		t, n, ok := sp.colliderRay(s, origin, d, maxDist)
		if !ok || (found && (t > best.Distance || (t == best.Distance && !uuidLess(s.id, best.Entity)))) {
			continue
		}
		best, found = physics.Hit{Entity: s.id, Point: madd(origin, d, t), Normal: n, Distance: t}, true
	}
	if len(sp.grounds) > 0 {
		return sp.rayGrounds(origin, d, maxDist, mask, best, found)
	}
	return best, found
}

// SphereCast implements [physics.Space].
func (sp *space) SphereCast(origin mgl32.Vec3, radius float32, dir mgl32.Vec3, maxDist float32, mask uint32) (physics.Hit, bool) {
	d, l := normalize(dir)
	if l == 0 || !(maxDist > 0) || !(radius >= 0) || !finite3(origin) || !finite3(d) {
		return physics.Hit{}, false
	}
	h := sp.sweep(origin, origin, radius, d, maxDist, mask, uuid.UUID{})
	if !h.hit {
		return physics.Hit{}, false
	}
	return physics.Hit{Entity: h.id, Point: h.point, Normal: h.normal, Distance: h.dist}, true
}

// capture copies the visible geometry too: queries between restore and
// the next physics tick must not see the future branch. Scratch and BVH
// traversal state are rebuilt, and the heights of the grounds, which never
// change, are shared. Restoring itself emits no new events.
func (sp *space) capture() (func() error, error) {
	saved := space{
		kin: slices.Clone(sp.kin), crushed: slices.Clone(sp.crushed),
		statics: slices.Clone(sp.statics), keys: slices.Clone(sp.keys),
		dyn: slices.Clone(sp.dyn), trig: slices.Clone(sp.trig), loading: sp.loading,
		pairs: slices.Clone(sp.pairs), rebuilt: sp.rebuilt,
		compounds: slices.Clone(sp.compounds), compoundChanged: sp.compoundChanged,
		hasDecks: sp.hasDecks, grounds: slices.Clone(sp.grounds), ploughed: slices.Clone(sp.ploughed),
		d: sp.d.clone(),
	}
	return func() error {
		*sp = saved
		sp.kin = slices.Clone(saved.kin)
		sp.crushed = slices.Clone(saved.crushed)
		sp.statics = slices.Clone(saved.statics)
		sp.keys = slices.Clone(saved.keys)
		sp.dyn = slices.Clone(saved.dyn)
		sp.trig = slices.Clone(saved.trig)
		sp.pairs = slices.Clone(saved.pairs)
		sp.compounds = slices.Clone(saved.compounds)
		sp.grounds = slices.Clone(saved.grounds)
		sp.ploughed = slices.Clone(saved.ploughed)
		sp.d = saved.d.clone()
		sp.tree.build(sp.statics)
		return nil
	}, nil
}

// PlaceSphere requires a flat, solid support directly under the centre.
// Reject starting overlaps explicitly: movement sweeps deliberately let
// characters move away from a penetrating surface.
func (sp *space) PlaceSphere(hand, spot vec3, radius float32, mask uint32) (physics.Hit, bool) {
	if !finite3(hand) || !finite3(spot) || !finite(radius) || radius <= 0 || sp.Loading() > 0 {
		return physics.Hit{}, false
	}
	above := vec3{spot[0], hand[1], spot[2]}
	pad := vec3{radius, radius, radius}
	sp.candidates(sub(hand, pad), add(hand, pad), mask, uuid.UUID{})
	for _, i := range sp.cand {
		if sp.distance(sp.at(i), hand, hand, radius).dist < 0 {
			return physics.Hit{}, false
		}
	}
	if len(sp.grounds) > 0 {
		if c, _, ok := sp.groundDistance(hand, hand, radius, 0, mask); ok && c.dist < 0 {
			return physics.Hit{}, false
		}
	}
	if dir, n := normalize(sub(above, hand)); n > 0 {
		if h := sp.sweep(hand, hand, radius, dir, n, mask, uuid.UUID{}); h.hit || h.dist < n {
			return physics.Hit{}, false
		}
	}
	down := vec3{0, -1, 0}
	floor, ok := sp.SphereCast(above, radius, down, above[1]-spot[1]+.5, mask)
	if !ok || floor.Normal[1] < .999 || floor.Point[1] > spot[1]+.32 || floor.Point[1] < spot[1]-.32 {
		return physics.Hit{}, false
	}
	return floor, true
}
