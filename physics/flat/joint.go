//god3:sim

package flat

import (
	"fmt"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

// JointKind says what a [Joint] leaves free.
type JointKind uint8

// Joint kinds.
const (
	// Pin holds the two anchors together: a hinge, an axle, a chain link.
	// Its position is the angle of A against B, and winds up over turns.
	Pin JointKind = iota
	// Distance holds the anchors Length apart: a rod. With Limits it
	// leaves them free from Lower to Upper apart: 0 to the length of a
	// rope. With a Frequency it is a spring that pulls to Length, within
	// the Limits if it has them. It has no motor. Its position is the
	// distance.
	Distance
	// Slider lets anchor A move along Axis from anchor B, and keeps A from
	// turning against B: a lift, a piston, a drawer. Its position is how
	// far A is along Axis.
	Slider
)

// Joint ties body A to B, which is another body, a collider or, when zero,
// the world. A collider that moves takes A along. A joint is gone once
// either end is removed.
type Joint struct {
	ID   uuid.UUID // unique among the space's joints, and not zero
	Kind JointKind
	A, B uuid.UUID
	// AnchorA and AnchorB are points in the frames of A and B, and of the
	// world when B is zero. See [Space.LocalPoint].
	AnchorA, AnchorB mgl32.Vec2
	// Axis is a slider's direction in B's frame, of any length but 0.
	Axis mgl32.Vec2
	// Angle is the rotation of A against B that counts as 0 for a pin, and
	// that a slider keeps.
	Angle float32

	// Limits keeps the position from Lower to Upper, in radians for a pin
	// and else in metres.
	Limits       bool
	Lower, Upper float32
	// Motor drives a pin at MotorSpeed, in rad/s, or a slider, in m/s, with
	// a torque in N·m or a force in N of up to MotorMax. A speed of 0 is a
	// brake.
	Motor      bool
	MotorSpeed float32
	MotorMax   float32

	// Length is that of a Distance joint. Frequency, in Hz, makes it a
	// spring, whose stiffness follows from the masses, and Damping is the
	// spring's damping ratio: 0 swings on, 1 settles without overshoot.
	Length, Frequency, Damping float32

	// Collide lets A and B collide with each other.
	Collide bool
}

// JointState is what the last step found out about a joint.
type JointState struct {
	// Position and Speed are those of A against B: see [JointKind].
	Position, Speed float32
	// Force, in N, and Torque, in N·m, are what the joint did to A at its
	// anchor, limits, motor and spring included. To make a joint break,
	// remove it once they are too much.
	Force  mgl32.Vec2
	Torque float32
}

// joint is a Joint in a space.
type joint struct {
	Joint
	a, b   int32 // items; b is -1 for the world
	la, lb vec   // the anchors from each side's centre, in its frame
	dir    vec   // the axis, unit
	angle  float64
	state  JointState

	// The impulses of a substep.
	point               vec // of the pin; or across the slider, and what keeps it straight
	along               float64
	motor, lower, upper float64

	// Of this step.
	sa, sb     int32 // slots
	on         bool
	ra, rb, d0 vec // the anchors from the centres, and A's from B's
	axis       vec
	tilt       float64 // how far A is from Angle, at the start of the step
	force      vec
	torque     float64
}

func (j *Joint) check() error {
	if j.ID == (uuid.UUID{}) {
		return fmt.Errorf("flat: joint between %s and %s has no ID", j.A, j.B)
	}
	fail := func(format string, args ...any) error {
		return fmt.Errorf("flat: joint %s: "+format, append([]any{j.ID}, args...)...)
	}
	if j.Kind > Slider {
		return fail("unknown kind %d", j.Kind)
	}
	if j.A == j.B {
		return fail("it ties %s to itself", j.A)
	}
	if !inRange(j.AnchorA) || !inRange(j.AnchorB) {
		return fail("anchors %v and %v are not finite and within %v", j.AnchorA, j.AnchorB, maxCoord)
	}
	if j.Kind == Slider {
		if _, l := normalize(wide(j.Axis)); !inRange(j.Axis) || l == 0 {
			return fail("axis %v is not a direction", j.Axis)
		}
	}
	for _, f := range [7]struct {
		name     string
		v, least float32
	}{{"angle", j.Angle, -maxCoord}, {"lower limit", j.Lower, -maxCoord}, {"upper limit", j.Upper, -maxCoord},
		{"motor speed", j.MotorSpeed, -maxCoord}, {"length", j.Length, 0}, {"frequency", j.Frequency, 0}, {"damping", j.Damping, 0}} {
		if !(f.v >= f.least && f.v <= maxCoord) {
			return fail("%s %v is not from %v to %v", f.name, f.v, f.least, maxCoord)
		}
	}
	if !(j.MotorMax >= 0 && j.MotorMax <= maxMass) {
		return fail("motor maximum %v is not from 0 to %v", j.MotorMax, float64(maxMass))
	}
	if j.Limits && j.Lower > j.Upper {
		return fail("lower limit %v is over the upper limit %v", j.Lower, j.Upper)
	}
	if j.Kind == Distance {
		if j.Motor {
			return fail("a distance joint has no motor")
		}
		if j.Limits && j.Lower < 0 {
			return fail("lower limit %v is a negative distance", j.Lower)
		}
		if !j.Limits && j.Frequency == 0 && j.Length < minSize {
			return fail("length %v is under %v: use a pin", j.Length, minSize)
		}
	} else if j.Frequency != 0 {
		return fail("only a distance joint is a spring")
	}
	return nil
}

// AddJoint ties a body to something and wakes it. It fails, and changes
// nothing, when the joint is malformed, its ID is taken, or an end is not
// there.
func (s *Space) AddJoint(j Joint) error {
	n, err := s.newJoint(j)
	if err != nil {
		return err
	}
	k, ok := s.joint(j.ID)
	if ok {
		return fmt.Errorf("flat: joint %s: the ID is taken", j.ID)
	}
	s.dyn.joints = slices.Insert(s.dyn.joints, k, n)
	s.dyn.checked = false
	s.wakeJoint(&n)
	return nil
}

// SetJoint replaces a joint with the same ID, to change its motor, say, and
// wakes what it ties.
func (s *Space) SetJoint(j Joint) error {
	k, ok := s.joint(j.ID)
	if !ok {
		return fmt.Errorf("flat: set: no joint %s", j.ID)
	}
	n, err := s.newJoint(j)
	if err != nil {
		return err
	}
	old := &s.dyn.joints[k]
	s.wakeJoint(old)
	if n.a == old.a && n.b == old.b && n.Kind == old.Kind { // it goes on from its impulses
		if n.Angle == old.Angle {
			n.angle = old.angle
		}
		n.state = old.state
		n.point, n.along, n.motor, n.lower, n.upper = old.point, old.along, old.motor, old.lower, old.upper
	}
	*old = n
	s.dyn.checked = false
	s.wakeJoint(old)
	return nil
}

// newJoint checks a joint and finds its ends.
func (s *Space) newJoint(j Joint) (joint, error) {
	if err := j.check(); err != nil {
		return joint{}, err
	}
	a := s.find(j.A)
	if a == nil {
		return joint{}, fmt.Errorf("flat: joint %s: no body %s", j.ID, j.A)
	}
	n := joint{Joint: j, a: a.item, b: -1}
	if j.Kind == Slider {
		n.dir, _ = normalize(wide(j.Axis))
	}
	if j.B != (uuid.UUID{}) {
		i, ok := s.byID[j.B]
		switch {
		case !ok:
			return joint{}, fmt.Errorf("flat: joint %s: no body or collider %s", j.ID, j.B)
		case s.items[i].character:
			return joint{}, fmt.Errorf("flat: joint %s: a joint cannot hold character %s", j.ID, j.B)
		case s.items[i].Trigger:
			return joint{}, fmt.Errorf("flat: joint %s: a joint cannot hold on to trigger %s", j.ID, j.B)
		}
		n.b = i
	}
	n.angle = turn(float64(j.Angle), a.angle-s.heldAt(n.b))
	n.measure(s)
	return n, nil
}

// heldAt returns the rotation of item i, or of the world.
func (s *Space) heldAt(i int32) float64 {
	if i < 0 {
		return 0
	}
	return math.Remainder(s.items[i].angle, 2*math.Pi)
}

// joint returns the place of a joint in dynamics.joints, or where it would
// be.
func (s *Space) joint(id uuid.UUID) (int, bool) {
	if s.dyn == nil {
		return 0, false
	}
	return slices.BinarySearchFunc(s.dyn.joints, id, func(j joint, id uuid.UUID) int { return j.ID.Compare(id) })
}

// Joint returns a joint and what the last step found out about it.
func (s *Space) Joint(id uuid.UUID) (Joint, JointState, bool) {
	k, ok := s.joint(id)
	if !ok {
		return Joint{}, JointState{}, false
	}
	j := &s.dyn.joints[k]
	return j.Joint, j.state, true
}

// RemoveJoint takes a joint out of the space and reports whether it was
// there.
func (s *Space) RemoveJoint(id uuid.UUID) bool {
	k, ok := s.joint(id)
	if !ok {
		return false
	}
	s.wakeJoint(&s.dyn.joints[k])
	s.dyn.joints = slices.Delete(s.dyn.joints, k, k+1)
	s.dyn.checked = false
	return true
}

func (s *Space) wakeJoint(j *joint) {
	s.wake(&s.dyn.bodies[s.items[j.a].body-1])
	if j.b >= 0 && s.items[j.b].body > 0 {
		s.wake(&s.dyn.bodies[s.items[j.b].body-1])
	}
}

// unjoin removes the joints of an item that goes.
func (s *Space) unjoin(i int32) {
	d := s.dyn
	if d == nil || len(d.joints) == 0 {
		return
	}
	s.tug(i)
	d.joints = slices.DeleteFunc(d.joints, func(j joint) bool { return j.a == i || j.b == i })
	d.checked = false
}

// tug wakes what is joined to item i.
func (s *Space) tug(i int32) {
	if s.dyn == nil || s.dyn.asleep == 0 {
		return
	}
	for k := range s.dyn.joints {
		if j := &s.dyn.joints[k]; j.a == i || j.b == i {
			s.wakeJoint(j)
		}
	}
}

// sides returns the two ends as they are now: centre, rotation, angle.
func (s *Space) sides(j *joint) (ca vec, ra rotation, cb vec, rb rotation) {
	a := &s.dyn.bodies[s.items[j.a].body-1]
	ca, ra = a.com, a.rot
	rb = rotation{1, 0}
	if j.b >= 0 {
		it := &s.items[j.b]
		if it.body > 0 {
			b := &s.dyn.bodies[it.body-1]
			cb, rb = b.com, b.rot
		} else {
			cb, rb = it.pos, spun(s.heldAt(j.b))
		}
	}
	return ca, ra, cb, rb
}

// measure sets the joint's position from where its ends are.
func (j *joint) measure(s *Space) {
	if j.Kind == Pin {
		j.state.Position = float32(j.angle)
		return
	}
	ca, ra, cb, rb := s.sides(j)
	j.anchor(s)
	d := sub(add(ca, ra.apply(j.la)), add(cb, rb.apply(j.lb)))
	if j.Kind == Slider {
		j.state.Position = float32(dot(d, rb.apply(j.dir)))
	} else {
		j.state.Position = float32(length(d))
	}
}

// anchor sets the anchors from the centres of mass.
func (j *joint) anchor(s *Space) {
	j.la = sub(wide(j.AnchorA), s.dyn.bodies[s.items[j.a].body-1].center)
	j.lb = wide(j.AnchorB)
	if j.b >= 0 && s.items[j.b].body > 0 {
		j.lb = sub(j.lb, s.dyn.bodies[s.items[j.b].body-1].center)
	}
}
