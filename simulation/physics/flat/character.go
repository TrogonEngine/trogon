//god3:sim

package flat

import (
	"fmt"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// Character is an upright box, capsule or circle that [Space.Step] moves.
// Start from [DefaultCharacter], keep the value between steps and pass it
// to every step: the results of one are read by the next.
//
// Each step moves the character by Velocity times the tick's duration,
// sliding along what blocks it, stepping up ledges up to StepHeight, and
// snapping down to a floor within SnapLength while it walks on one. It
// then writes back Velocity without the part that went into a surface.
// Gameplay adds gravity and input to Velocity; the step never does.
//
// Characters block each other. They do not push or carry each other: one
// on the head of another is an obstacle to the lift below them.
//
// A [Body] that runs into a character stops, whatever its weight. A
// character that walks into one pushes it, up to its own Velocity and with a
// force of at most Push; it feels nothing of the push but that the body is
// in its way. With the same force it stands on a body, and the body carries
// it.
type Character struct {
	ID    uuid.UUID // unique in the space, and not zero
	Shape Shape
	// Position is the origin of Shape. A step moves it. Gameplay may too:
	// the character is then elsewhere, without crossing what is between.
	Position mgl32.Vec2
	// Layer is the layers the character is on, for triggers, queries and
	// other characters; Mask is the layers that block it.
	Layer, Mask uint32

	StepHeight float32
	// MaxSlope is the steepest floor, from horizontal. Steeper surfaces
	// are walls: the character slides along them and does not climb. It is
	// also the steepest ceiling.
	MaxSlope   float32
	SnapLength float32
	// Push is the most force, in N, with which the character pushes bodies
	// and weighs on the one it stands on. With 0 it moves none.
	Push float32
	// TopDown turns the floor off: no steps, snapping or riding, every
	// surface is a wall, and Y is a direction like X.
	TopDown bool

	// Velocity is relative to the floor: what stands on a lift does not
	// have the lift's velocity.
	Velocity mgl32.Vec2
	// DropThrough asks the next step to ignore one-way colliders and to
	// take the character down into the one it stands on. Being inside, it
	// then falls through. The step clears it.
	DropThrough bool

	// The rest are results.

	OnFloor   bool
	OnWall    bool // something steeper than MaxSlope stopped it or pushed it
	OnCeiling bool
	// FloorNormal and WallNormal are zero without a floor or a wall.
	FloorNormal, WallNormal mgl32.Vec2
	// Floor is the collider or character under the feet. The next step
	// rides on it if it is kinematic and moves.
	Floor uuid.UUID
	// FloorVelocity is the velocity of the floor under the feet. Add it to
	// Velocity on a jump to keep a lift's momentum.
	FloorVelocity mgl32.Vec2
}

// DefaultCharacter is a new Character: a box 0.6 m wide and 1.8 m tall
// with its origin at the feet, that climbs 0.35 m steps and 45 degree
// slopes, and pushes one default [Body] over the floor but not two.
func DefaultCharacter() Character {
	return Character{Shape: Box(mgl32.Vec2{0.3, 0.9}).Offset(mgl32.Vec2{0, 0.9}), Layer: 1, Mask: physics.AllLayers,
		StepHeight: 0.35, MaxSlope: math.Pi / 4, SnapLength: 0.2, Push: 600}
}

func (c *Character) check(dt float32) error {
	if c.ID == (uuid.UUID{}) {
		return fmt.Errorf("flat: character at %v has no ID", c.Position)
	}
	fail := func(err error) error { return fmt.Errorf("flat: character %s: %w", c.ID, err) }
	if err := c.Shape.checkSolid(); err != nil {
		return fail(err)
	}
	if c.Shape.kind == kindPolygon {
		return fail(fmt.Errorf("a character is a box, a capsule or a circle, not a polygon"))
	}
	if err := checkPose(c.Position, 0); err != nil {
		return fail(err)
	}
	if !inRange(c.Velocity) || !inRange(mgl32.Vec2{c.Velocity[0] * dt, c.Velocity[1] * dt}) {
		return fail(fmt.Errorf("velocity %v is not finite and within %v", c.Velocity, maxCoord))
	}
	for _, f := range [4]struct {
		name   string
		v, max float32
	}{{"step height", c.StepHeight, maxCoord}, {"max slope", c.MaxSlope, 1.57}, {"snap length", c.SnapLength, maxCoord}, {"push", c.Push, maxCoord}} {
		if !(f.v >= 0 && f.v <= f.max) {
			return fail(fmt.Errorf("%s %v is not from 0 to %v", f.name, f.v, f.max))
		}
	}
	return nil
}

// mover moves one character through the space for one step.
type mover struct {
	s    *Space
	c    *Character
	self int32
	hull *hull
	pos  vec
	dt   float64

	cosMax  float64 // floors have a normal with y at least this
	slop    float64 // how far inside the skin a resting character may be
	drop    bool    // one-way colliders do not block
	walking bool    // it was on a floor and is not jumping
	snap    bool    // it follows the floor down
	rank    int     // the last moved collider that is where the space shows it
	p       poly    // scratch
}

// contact is where a sweep stopped.
type contact struct {
	t    float64 // travelled
	n    vec
	item int32
	hit  bool
}

// sweep finds how far the character gets from its position along the unit
// direction d, up to dist, before it is a skin away from a surface it
// moves into. Surfaces it moves away from or along do not stop it, even
// from inside. The first surface it would get too close to wins, then the
// one that faces it most, then the lowest ID.
func (m *mover) sweep(d vec, dist float64, ignore int32) contact {
	best := contact{t: dist}
	var deep, facing float64
	const pad = skin + graze
	var w walk
	w.along(&m.s.tree, add(m.pos, sub(m.hull.lo, vec{pad, pad})), add(m.pos, add(m.hull.hi, vec{pad, pad})), d, dist)
	for i, ok := w.next(); ok; i, ok = w.next() {
		it := &m.s.items[i]
		if i == m.self || i == ignore || it.Trigger || it.Layer&m.c.Mask == 0 || (it.moved && it.rank > m.rank) {
			continue
		}
		m.p.between(&it.hull, it.pos, m.hull, m.pos)
		im := m.p.cast(d, dist, skin, m.slop)
		if !im.hit {
			continue
		}
		into := dot(d, im.n)
		if im.inside && into >= -1e-9 {
			continue
		}
		if it.OneWay && !m.lands(it, im.sep, im.n) {
			continue
		}
		if best.hit && (im.deep > deep || (im.deep == deep &&
			(into > facing || (into == facing && it.ID.Compare(m.s.items[best.item].ID) > 0)))) {
			continue
		}
		best, deep, facing = contact{t: im.t, n: im.n, item: i, hit: true}, im.deep, into
		w.limit(min(dist, deep) + graze)
	}
	return best
}

// lands reports whether a one-way collider blocks a character that is sep
// away from it and meets a surface with normal n.
func (m *mover) lands(it *item, sep float64, n vec) bool {
	return !m.drop && sep >= 0 && dot(n, it.up) > 0.5
}

func (m *mover) floor(n vec) bool { return n[1] >= m.cosMax }

// touch records a wall or a ceiling.
func (m *mover) touch(n vec) {
	switch {
	case m.c.TopDown || (n[1] < m.cosMax && n[1] > -m.cosMax):
		m.c.OnWall, m.c.WallNormal = true, n.narrow()
	case n[1] < 0:
		m.c.OnCeiling = true
	}
}

// run moves the character: first with what carries and pushes it, then by
// its own velocity.
func (m *mover) run() {
	c := m.c
	start := m.pos
	far := max(math.Abs(start[0]), math.Abs(start[1]))
	m.slop = clamp(far/(1<<23), 1e-4, skin/2)
	// A slope authored at MaxSlope is a floor, whatever its rounding.
	m.cosMax = exact.Cos(min(float64(c.MaxSlope)+0.005, math.Pi/2))
	m.drop = c.DropThrough
	m.walking = c.OnFloor && !c.TopDown && !m.drop && c.Velocity[1] <= 0
	m.snap = m.walking
	dip := 0.0
	if m.drop && c.OnFloor {
		dip = 3 * skin / max(float64(c.FloorNormal[1]), 0.05)
	}
	floor := c.Floor
	c.OnFloor, c.OnWall, c.OnCeiling, c.DropThrough = false, false, false, false
	c.FloorNormal, c.WallNormal, c.FloorVelocity, c.Floor = mgl32.Vec2{}, mgl32.Vec2{}, mgl32.Vec2{}, uuid.UUID{}

	if len(m.s.moved) > 0 || m.s.dyn != nil {
		if !c.TopDown {
			m.ride(floor)
		}
		m.shove(start)
		m.mark()
	}
	m.rank = math.MaxInt
	m.part()

	v := wide(c.Velocity)
	motion := scale(v, m.dt)
	if dip > 0 {
		motion[1] = min(motion[1], -dip)
	}
	if c.TopDown {
		v = m.slide(v, motion)
	} else {
		v = m.walk(v, motion)
	}
	c.Velocity = v.narrow()
	c.Position = m.pos.narrow()
}

// mark records a corner of the character's path, for triggers.
func (m *mover) mark() { m.s.path = append(m.s.path, m.pos) }

// slides is how many surfaces one step follows.
const slides = 8

// slide moves the character by motion without a notion of floor, and
// returns the velocity left.
func (m *mover) slide(v, motion vec) vec {
	var prev vec
	for range slides {
		d, l := normalize(motion)
		if l < 1e-9 {
			break
		}
		h := m.sweep(d, l, -1)
		m.pos = madd(m.pos, d, h.t)
		m.mark()
		if !h.hit {
			break
		}
		m.touch(h.n)
		if h.t > skin {
			prev = vec{}
		}
		motion, v = clip(scale(d, l-h.t), h.n), clip(v, h.n)
		motion, v = corner(motion, prev), corner(v, prev)
		prev = h.n
	}
	return v
}

// clip removes from v the part that goes into a surface with normal n.
func clip(v, n vec) vec {
	if d := dot(v, n); d < 0 {
		return madd(v, n, -d)
	}
	return v
}

// corner stops a v that, clipped by one surface, goes into the other: in
// 2D two surfaces leave no way between them.
func corner(v, prev vec) vec {
	if dot(v, prev) < -1e-12 {
		return vec{}
	}
	return v
}

// clipSteep is clip for a slope too steep to climb: sliding along it may
// carry the character down, but never up faster than it was already going.
// Walking into it stops as at a wall; falling onto it slides down it.
func clipSteep(v, n vec) vec {
	c := clip(v, n)
	if c[1] <= max(v[1], 0) {
		return c
	}
	return clip(v, vec{math.Copysign(1, n[0]), 0})
}

// walk moves the character by motion in a side view, lands it, and returns
// the velocity left.
func (m *mover) walk(v, motion vec) vec {
	from := m.pos[0]
	var prev vec
	for range slides {
		d, l := normalize(motion)
		if l < 1e-9 {
			break
		}
		h := m.sweep(d, l, -1)
		m.pos = madd(m.pos, d, h.t)
		m.mark()
		if !h.hit {
			break
		}
		rem, n := scale(d, l-h.t), h.n
		if h.t > skin {
			prev = vec{}
		}
		switch {
		case m.floor(n):
			// The motion follows the floor at the same horizontal speed, up
			// or down a slope; the velocity only stops falling, so walking
			// up a slope stores no upward speed that would launch the
			// character off the top.
			m.snap, m.walking = true, v[1] <= 0
			rem[1] = max(rem[1], -float64(n[0]*rem[0])/n[1])
			v[1] = max(v[1], 0)
		case m.walking && n[1] > -0.1 && float64(rem[0]*n[0]) < 0 && m.step(&rem):
			motion, prev = rem, vec{}
			v[1] = max(v[1], 0)
			m.mark()
			continue
		case m.walking && m.ledge(h.item, n, m.foot()[1]):
			// Resting on an edge is standing on it. What is left goes away
			// from the edge, or the step above failed and it is a wall.
			if float64(rem[0]*n[0]) < 0 {
				m.c.OnWall, m.c.WallNormal = true, n.narrow()
				rem[0], v[0] = 0, 0
			}
			rem[1], v[1] = max(rem[1], 0), max(v[1], 0)
		default:
			m.touch(n)
			if n[1] > 0 {
				rem, v = clipSteep(rem, n), clipSteep(v, n)
			} else {
				rem, v = clip(rem, n), clip(v, n)
			}
		}
		rem, v = corner(rem, prev), corner(v, prev)
		motion, prev = rem, n
	}
	if v[1] <= 0 {
		m.land(math.Abs(m.pos[0] - from))
		if m.c.OnFloor {
			v[1] = 0
		}
	}
	return v
}

// land finds the floor under the feet and puts the character on it. One
// that walks on a floor follows it down: by SnapLength, or by as much as
// the steepest floor falls over the dx it went.
func (m *mover) land(dx float64) {
	reach := 2 * skin
	if m.snap && m.c.SnapLength > 0 {
		sin, cos := exact.Sincos(float64(m.c.MaxSlope))
		reach += max(float64(m.c.SnapLength), float64(dx*(sin/cos)))
	}
	h := m.sweep(vec{0, -1}, reach, -1)
	if !h.hit {
		return
	}
	high, n := m.pos, h.n
	m.pos[1] -= h.t
	if !m.floor(n) {
		// A round bottom can first touch the lip of the step above: it
		// stays there, clear of the lip, until it is past it.
		if m.snap && m.ledge(h.item, n, m.foot()[1]) {
			n = vec{0, 1}
		} else if f, ok := m.wedge(n); ok && h.t <= 2*skin {
			n = f
		} else {
			m.pos = high
			return
		}
	}
	m.mark()
	m.stand(h.item, n)
}

// stand records the floor.
func (m *mover) stand(i int32, n vec) {
	it := &m.s.items[i]
	m.c.OnFloor, m.c.FloorNormal, m.c.Floor = true, n.narrow(), it.ID
	if it.moved {
		foot := m.foot()
		was := add(it.prior, rotate(turn(it.angle, it.was)).apply(sub(foot, it.pos)))
		if it.was == it.angle {
			was = sub(foot, sub(it.pos, it.prior))
		}
		m.c.FloorVelocity = scale(sub(foot, was), 1/m.dt).narrow()
	}
}

// foot is the middle of the character's bottom.
func (m *mover) foot() vec {
	return vec{m.pos[0] + float64((m.hull.lo[0]+m.hull.hi[0])/2), m.pos[1] + m.hull.lo[1]}
}
