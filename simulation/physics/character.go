//god3:sim

package physics

import (
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// mover moves one character body through the space.
type mover struct {
	sp     *space
	id     uuid.UUID
	b      *physics.CharacterBody
	cosMax float32 // floors have a normal with y at least this
}

// capsule returns the body's segment with the feet at pos.
func (m *mover) capsule(pos vec3) (vec3, vec3) {
	a := add(pos, vec3{0, m.b.Radius, 0})
	return a, add(a, vec3{0, m.b.Height, 0})
}

func (m *mover) sweep(pos, dir vec3, dist float32) sweepHit {
	p, q := m.capsule(pos)
	return m.sp.sweep(p, q, m.b.Radius, dir, dist, m.b.Mask, m.id)
}

func (m *mover) floor(n vec3) bool { return n[1] >= m.cosMax }

// move moves the body from pos by its velocity for dt seconds and returns
// where it ends. It updates the body's Velocity, OnFloor and FloorNormal.
func (m *mover) move(pos vec3, dt float32) vec3 {
	b := m.b
	m.cosMax = float32(exact.Cos(float64(clamp(b.MaxSlope, 0, 1.5707964))))
	wasOnFloor := b.OnFloor
	onFloor, floorN := false, vec3{}

	pos = m.depenetrate(pos, &onFloor, &floorN)

	v := b.Velocity
	if !finite3(v) {
		v = vec3{}
	}
	motion := scale(v, dt)
	var prevN vec3
	havePrev := false
	for range 4 {
		dir, l := normalize(motion)
		if l < 1e-6 {
			break
		}
		h := m.sweep(pos, dir, l)
		pos = madd(pos, dir, h.dist)
		if !h.hit {
			break
		}
		rem := scale(dir, l-h.dist)
		n := h.normal
		switch {
		case m.floor(n):
			onFloor, floorN = true, n
		case (wasOnFloor || onFloor) && n[1] > -0.1 && b.StepHeight > 0:
			if p, ok := m.stepUp(pos, rem); ok {
				pos, onFloor, floorN = p, true, vec3{0, 1, 0}
				motion = vec3{} // what the step did not carry is dropped this tick
				continue
			}
		}
		if !m.floor(n) {
			m.sp.shove(h, v, dt)
		}
		switch {
		case m.floor(n):
			// The motion follows the floor at the same horizontal speed, up
			// or down a slope; the velocity only stops falling, so walking
			// up a slope or over a ledge's edge stores no upward speed that
			// would launch the body off the top.
			if dot(rem, n) < 0 {
				rem[1] = -(float32(n[0]*rem[0]) + float32(n[2]*rem[2])) / n[1]
			}
			v[1] = max(v[1], 0)
		case n[1] > 0: // a slope too steep to climb
			rem, v = clipSteep(rem, n), clipSteep(v, n)
		default:
			rem, v = clip(rem, n), clip(v, n)
		}
		if havePrev && dot(rem, prevN) < 0 { // in a crease: slide along it
			c, l := normalize(cross(prevN, n))
			if l > 0 {
				rem = scale(c, dot(rem, c))
				v = scale(c, dot(v, c))
			}
		}
		motion, prevN, havePrev = rem, n, true
	}

	// Stay on the floor walking down steps and slopes; or, standing still,
	// find the floor under the feet.
	if !onFloor && v[1] <= 0 {
		reach := float32(2 * skin)
		if wasOnFloor {
			reach = max(reach, b.SnapLength)
		}
		if h := m.sweep(pos, vec3{0, -1, 0}, reach); h.hit {
			normal := h.normal
			// A capsule descending a stair can first touch the upper tread's
			// lip at a steep angle. Check the support directly under the feet
			// but keep the capsule at the first contact, clear of the lip.
			if wasOnFloor && !m.floor(normal) && normal[1] > 0 && b.StepHeight > 0 {
				origin := add(pos, vec3{0, skin, 0})
				support, ok := m.sp.ray(origin, vec3{0, -1, 0}, min(reach, b.StepHeight)+skin, b.Mask, m.id)
				if ok && m.floor(support.Normal) {
					normal = support.Normal
				}
			}
			if m.floor(normal) {
				pos = add(pos, vec3{0, -h.dist, 0})
				onFloor, floorN = true, normal
			}
		}
	}
	if onFloor && v[1] < 0 {
		v[1] = 0
	}
	b.Velocity, b.OnFloor, b.FloorNormal = v, onFloor, floorN
	return pos
}

// clip removes from v the part that goes into a surface with normal n.
func clip(v, n vec3) vec3 {
	if d := dot(v, n); d < 0 {
		return madd(v, n, -d)
	}
	return v
}

// clipSteep is clip for a slope too steep to climb: sliding along it may
// carry the body down, but never up faster than it was already going.
// Walking into it stops as at a vertical wall; falling onto it slides
// down it.
func clipSteep(v, n vec3) vec3 {
	c := clip(v, n)
	if c[1] <= max(v[1], 0) {
		return c
	}
	nh, l := normalize(vec3{n[0], 0, n[2]})
	if l == 0 {
		return c
	}
	return clip(v, nh)
}

// stepUp tries to carry the remaining motion over a ledge: up by at most
// StepHeight, across, and down onto a floor. It reports false, and the
// body stays where it is, when that does not land on a floor or makes no
// headway.
func (m *mover) stepUp(pos, rem vec3) (vec3, bool) {
	dir, l := normalize(vec3{rem[0], 0, rem[2]})
	if l < 1e-5 {
		return pos, false
	}
	up := m.sweep(pos, vec3{0, 1, 0}, m.b.StepHeight)
	p1 := add(pos, vec3{0, up.dist, 0})
	fw := m.sweep(p1, dir, l)
	if fw.dist < 1e-4 {
		return pos, false
	}
	p2 := madd(p1, dir, fw.dist)
	dn := m.sweep(p2, vec3{0, -1, 0}, up.dist+float32(2*skin))
	if !dn.hit {
		return pos, false
	}
	if !m.floor(dn.normal) {
		// The capsule's round bottom rests on the ledge's edge, whose
		// contact normal is tilted. It is a step if just past the edge
		// there is floor within reach; a steep slope has none.
		o := add(madd(dn.point, dir, 0.02), vec3{0, 0.05, 0})
		h, ok := m.sp.ray(o, vec3{0, -1, 0}, 0.1, m.b.Mask, m.id)
		if !ok || !m.floor(h.Normal) || h.Point[1] > pos[1]+m.b.StepHeight+skin {
			return pos, false
		}
	}
	return add(p2, vec3{0, -dn.dist, 0}), true
}

// depenetrate pushes the body out of anything it overlaps (a door that
// closed on it, a platform that rose into it), a few steps at most.
func (m *mover) depenetrate(pos vec3, onFloor *bool, floorN *vec3) vec3 {
	for range 4 {
		p, q := m.capsule(pos)
		pad := vec3{m.b.Radius, m.b.Radius, m.b.Radius}
		m.sp.candidates(sub(vmin(p, q), pad), add(vmax(p, q), pad), m.b.Mask, m.id)
		var deepest contact
		found := false
		for _, i := range m.sp.cand {
			c := m.sp.distance(m.sp.at(i), p, q, m.b.Radius)
			if c.dist < -1e-5 && (!found || c.dist < deepest.dist) {
				deepest, found = c, true
			}
		}
		if len(m.sp.grounds) > 0 {
			c, _, ok := m.sp.groundDistance(p, q, m.b.Radius, 0, m.b.Mask)
			if ok && c.dist < -1e-5 && (!found || c.dist < deepest.dist) {
				deepest, found = c, true
			}
		}
		if !found {
			break
		}
		pos = madd(pos, deepest.normal, skin-deepest.dist)
		if m.floor(deepest.normal) {
			*onFloor, *floorN = true, deepest.normal
		}
	}
	return pos
}
