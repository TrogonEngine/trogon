//god3:sim

package physics

import (
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// skin is the gap kept between a moving capsule and what it touches, so
// that sliding along a surface does not start inside it.
const skin = 0.005

// graze is how much nearer than skin a cast may come to a shape without
// meeting it: more than rounding, so that a shape that a cast set down on a
// floor slides over the joints of the floor.
const graze = 0.02 * skin

// space is one world's collision state. It implements [physics.Space].
//
//god3:world
type space struct {
	kin, prior  []shape
	pushes      []translation
	crushed     []physics.Crushed
	statics     []shape     // static colliders and mesh triangles, sorted by stable ID
	keys        []shape     // the static colliders statics was built from (a mesh is one record)
	scan        []shape     // this tick's static colliders, compared with keys
	order       []int       // scan indices in stable ID order, validated each tick
	keyAt       []int       // inverse of order, discarded on restore
	changedKeys []int       // bounded scratch for sparse changes, in scan order
	changedIDs  []uuid.UUID // of the keys that the last full comparison found changed, added or gone
	stirs       []shape     // the bounds of the statics that changed in this step, before and after
	stirTree    bvh         // over stirs
	loading     int         // mesh colliders whose mesh is not loaded yet
	tree        bvh
	grid        dynamicGrid
	trigGrid    dynamicGrid
	dyn         []shape // kinematic colliders, characters and rigid bodies, sorted by stable ID
	trig        []shape // trigger colliders, sorted by stable ID
	rebuilt     uint64  // how many times the BVH was built (for tests)

	pushLo, pushHi vec3 // extrema of the displacements used by pushOne, including zero

	// Each pass visits a contiguous prefix of colliders in storage order.
	// visitedWas excludes stale entries after a shorter pass. scanSame counts the
	// statics in scan at the place they had in the last step's scan, of
	// scanWas.
	inputs                           []colliderInput
	colliders                        []seenCollider // geometry and mass at the same index as inputs
	visited, visitedWas              int
	pass                             uint64 // monotonically counts steps for mesh cache eviction
	scanSame, scanWas                int
	bodyOrder, charOrder, jointOrder refOrder
	trigOrder, dynOrder, kinOrder    []int32      // scan indices in stable ID order
	others                           []jointOther // by joint, in stable-ID order

	// This space belongs to one world. A restore discards these handles
	// along with the other scan scratch, even for an identical scene.
	membersKnown bool
	membersAt    uint64
	bodyCount    int
	chars        []charRef
	jointRefs    []charRef // includes broken and temporarily refused joints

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
	sp.cand = sp.grid.overlap(sp.dyn, lo, hi, mask, len(sp.statics), sp.cand)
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
// shape it would enter. Shapes it already touches but moves away from or
// along do not stop it.
func (sp *space) sweep(p, q vec3, r float32, dir vec3, maxDist float32, mask uint32, ignore uuid.UUID) sweepHit {
	return sp.sweepExcept(p, q, r, dir, maxDist, mask, ignore, uuid.UUID{})
}
func (sp *space) sweepExcept(p, q vec3, r float32, dir vec3, maxDist float32, mask uint32, ignore, pusher uuid.UUID) sweepHit {
	lo, hi := sweptBounds(p, q, r, dir, maxDist)
	sp.candidates(lo, hi, mask, ignore)
	h := sweepHit{dist: maxDist}
	if len(sp.cand) > 0 {
		h = sp.advance(p, q, r, dir, maxDist, pusher)
	}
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
	h := sweepHit{dist: maxDist}
	// Cache only a primitive sampled at the final position. Mesh faces
	// can share one ID, so keep the candidate index, not its entity.
	winner := int32(-1)
	for _, i := range sp.cand {
		s := sp.at(i)
		if pusher != (uuid.UUID{}) && s.id == pusher {
			continue
		}
		if s.parts == nil {
			if won, fresh := s.stop(p, q, r, dir, &h); won {
				winner = -1
				if fresh {
					winner = i
				}
			}
			continue
		}
		for j := range s.parts.parts {
			part := s.partOf(j)
			// The nearest part at the stop can differ from the part
			// that shortened the sweep. Recheck the whole compound.
			if won, _ := part.stop(p, q, r, dir, &h); won {
				winner = -1
			}
		}
	}
	if !h.hit {
		if exact.hit {
			return exact
		}
		return h
	}
	if h.dist == 0 || (winner >= 0 && len(sp.cand) == 1) {
		return h
	}
	// Of all that is met on the way, such as the triangles of a floor, the
	// nearest there has the say, as it has where the sweep starts.
	cp, cq := madd(p, dir, h.dist), madd(q, dir, h.dist)
	for _, i := range sp.cand {
		// The second pass can only improve (gap, ID). The original
		// contact cannot win again, even after another face takes over.
		if i == winner {
			continue
		}
		s := sp.at(i)
		if pusher != (uuid.UUID{}) && s.id == pusher {
			continue
		}
		c := s.distance(cp, cq, r)
		if c.dist <= float32(skin*1.5) && dot(dir, c.normal) < -1e-4 &&
			(c.dist < h.gap || (c.dist == h.gap && uuidLess(s.id, h.id))) && s.entered(cp, cq, r, dir, c) {
			h.gap, h.normal, h.point, h.id = c.dist, c.normal, c.point, s.id
		}
	}
	return h
}

// stop ends the sweep h of the rounded segment p-q at s, which is not a
// compound, if it gets there first. The distance between two convex shapes
// is convex in the way one of them goes, so it is never less than along its
// tangent, which gives the next step: beside a wall that the sweep hardly
// nears, the gap alone would take it nowhere. What it touches and moves
// away from or along it never meets.
//
// The results say whether s replaced h and whether its contact was
// measured at h.dist. The last iteration can advance t without sampling
// the new position, in which case advance still needs its second pass.
func (s *shape) stop(p, q vec3, r float32, dir vec3, h *sweepHit) (won, sampled bool) {
	var sample float32
	t, near := float32(0), float32(skin*1.5)
	var c contact
	for range 32 {
		sample = t
		c = s.distanceOne(madd(p, dir, t), madd(q, dir, t), r)
		closing := -dot(dir, c.normal)
		if !(closing > 0) || (c.dist <= float32(skin*1.5) && closing <= 1e-4) {
			return false, false
		}
		if c.dist <= near {
			break
		}
		near = skin * 1.02 // one that starts apart comes all the way
		step := (c.dist - skin) / closing
		if c.dist > 1 {
			// From afar the nearest point of the segment is not exact.
			step *= 0.999
		}
		next := t + step
		if !(next < h.dist) {
			return false, false
		}
		if next == t {
			break
		}
		t = next
	}
	if h.hit && t == h.dist && (c.dist > h.gap || (c.dist == h.gap && !uuidLess(s.id, h.id))) {
		return false, false
	}
	if !s.entered(madd(p, dir, t), madd(q, dir, t), r, dir, c) {
		return false, false
	}
	*h = sweepHit{dist: t, gap: c.dist, normal: c.normal, point: c.point, id: s.id, hit: true}
	return true, sample == t
}

// entered reports whether the rounded segment p-q, whose contact with s is
// c, comes nearer than skin by more than graze if it goes on along dir. It
// takes the steps of stop.
func (s *shape) entered(p, q vec3, r float32, dir vec3, c contact) bool {
	const deep = skin - graze
	t := float32(0)
	for range 16 {
		if c.dist <= deep+graze/8 {
			return true
		}
		closing := -dot(dir, c.normal)
		if !(closing > 0) {
			return false // it was nearest on the way here
		}
		t += (c.dist - deep) / closing
		c = s.distance(madd(p, dir, t), madd(q, dir, t), r)
	}
	return true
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
	restore := sp.snapshot()
	return func() error { restore(sp); return nil }, nil
}

func (sp *space) snapshot() func(*space) {
	saved := space{
		kin: slices.Clone(sp.kin), crushed: slices.Clone(sp.crushed),
		statics: slices.Clone(sp.statics), keys: slices.Clone(sp.keys),
		dyn: slices.Clone(sp.dyn), trig: slices.Clone(sp.trig), loading: sp.loading,
		pairs: slices.Clone(sp.pairs), rebuilt: sp.rebuilt,
		compounds: slices.Clone(sp.compounds), compoundChanged: sp.compoundChanged,
		hasDecks: sp.hasDecks, grounds: slices.Clone(sp.grounds), ploughed: slices.Clone(sp.ploughed),
		d: sp.d.clone(),
	}
	return func(sp *space) {
		pass := sp.pass
		*sp = saved
		sp.pass = pass // the meshes go by it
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
	}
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
