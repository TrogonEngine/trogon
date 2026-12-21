package anim

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Chain is a run of joints, each below the one before, whose last joint
// reaches for a target, such as a spine, a tail or an arm with a shoulder.
// Joints between them follow rigidly, and the last keeps its model-space
// rotation. A solver makes at most Iterations passes, and stops sooner once
// the last joint is within Tolerance of the target, in model units. A
// target out of reach has the chain point straight at it, as far as the
// limits let it.
//
// The chain solvers give the same bits on every processor.
type Chain struct {
	Joints []int // from the body outwards, at least 2
	// Limits, one for each joint but the last, bound how far they turn. Nil
	// leaves them free.
	Limits []Limit
	// Pole, unless zero, is the model-space direction in which the chain
	// bends, as a limb's.
	Pole       mgl32.Vec3
	Iterations int
	Tolerance  float32
	// Scratch is what a solve works in, see [NewChainScratch]. Chains that
	// are solved one after another may share one.
	Scratch *ChainScratch
}

// ChainScratch is the working memory of the chain solvers, so that they
// allocate nothing.
type ChainScratch struct{ joints []chainJoint }

// NewChainScratch returns scratch for chains of up to n joints.
func NewChainScratch(n int) *ChainScratch { return &ChainScratch{make([]chainJoint, max(n, 0))} }

type chainJoint struct {
	joint  int
	link   frame   // from the joint before to this one's parent
	parent frame   // this one's parent, in model space
	local  frame   // the joint's own transform, its rotation solved
	start  quat    // the rotation the pose had
	held   quat    // the model-space rotation it had, for the end
	at     frame   // the joint, in model space
	bone   vec3    // to the next joint, in this one's space
	length float64 // of that bone
	goal   vec3    // where FABRIK takes the joint
}

// Limit bounds how far a joint of a chain turns from its bind rotation. A
// local rotation of bind·d is limited by d, which turns the joint in its
// own space.
type Limit struct {
	// Hinge, unless zero, is the one axis the joint turns about, such as a
	// knee's, in its own space. Min and Max bound the angle about it, in
	// radians from -π to π.
	Hinge    mgl32.Vec3
	Min, Max float32
	// Without a hinge, Swing is how far d may turn the bone to the next
	// joint of the chain away from where it is at bind, and Twist how far
	// d may turn about that bone either way. Both are radians up to π.
	Swing, Twist float32
}

// Free is the limit of a joint that turns any way.
var Free = Limit{Swing: math.Pi, Twist: math.Pi}

// CCD solves a chain by cyclic coordinate descent: from the last joint
// inwards, each turns so that the end points at the target. It is cheap and
// keeps the joints near the end busiest, as a tail or a finger.
type CCD struct {
	Chain
	Target mgl32.Vec3
	Weight float32
}

// FABRIK solves a chain by moving its joints forwards and backwards along
// the bones, then turning them to match. It spreads a bend more evenly than
// CCD, as a spine or a neck.
type FABRIK struct {
	Chain
	Target mgl32.Vec3
	Weight float32
}

func (c CCD) Validate(r *Rig) error    { return c.Chain.validate(r, c.Weight) }
func (f FABRIK) Validate(r *Rig) error { return f.Chain.validate(r, f.Weight) }

// mostAngle is π, and a little for rounding.
const mostAngle = float32(math.Pi) + 1e-6

func (c Chain) validate(r *Rig, weight float32) error {
	if len(c.Joints) < 2 {
		return fmt.Errorf("chain has %d joints, needs at least 2", len(c.Joints))
	}
	for i, j := range c.Joints {
		if !r.has(j) || i > 0 && (j == c.Joints[i-1] || !r.descends(j, c.Joints[i-1])) {
			return fmt.Errorf("chain joint %d does not continue the chain", j)
		}
	}
	if c.Limits != nil && len(c.Limits) != len(c.Joints)-1 {
		return fmt.Errorf("chain has %d limits for %d joints that turn", len(c.Limits), len(c.Joints)-1)
	}
	for i, l := range c.Limits {
		if err := l.validate(); err != nil {
			return fmt.Errorf("chain joint %d: %w", c.Joints[i], err)
		}
	}
	if !finiteVec(c.Pole) {
		return fmt.Errorf("chain at joint %d has pole %v", c.Joints[0], c.Pole)
	}
	if c.Iterations < 1 || !(c.Tolerance >= 0) || !finite(c.Tolerance) {
		return fmt.Errorf("chain at joint %d has %d iterations and tolerance %v", c.Joints[0], c.Iterations, c.Tolerance)
	}
	if c.Scratch == nil || len(c.Scratch.joints) < len(c.Joints) {
		return fmt.Errorf("chain at joint %d needs scratch for %d joints", c.Joints[0], len(c.Joints))
	}
	if !finite(weight) {
		return fmt.Errorf("chain at joint %d has weight %v", c.Joints[0], weight)
	}
	return nil
}

func (l Limit) validate() error {
	if !finiteVec(l.Hinge) || !finite(l.Min, l.Max, l.Swing, l.Twist) {
		return fmt.Errorf("limit %+v is not finite", l)
	}
	if l.Hinge != (mgl32.Vec3{}) {
		if length2(l.Hinge) < 1e-12 || !(-mostAngle <= l.Min && l.Min <= l.Max && l.Max <= mostAngle) {
			return fmt.Errorf("hinge limits %v to %v are out of range", l.Min, l.Max)
		}
		return nil
	}
	if !(l.Swing >= 0 && l.Swing <= mostAngle && l.Twist >= 0 && l.Twist <= mostAngle) {
		return fmt.Errorf("swing %v and twist %v are out of range", l.Swing, l.Twist)
	}
	return nil
}

func (c CCD) Apply(r *Rig, p Pose) {
	s := c.start(r, p, c.Target, c.Weight)
	if s == nil {
		return
	}
	target, n := toVec(c.Target), len(s)
	if c.stretch(r, s, target) {
		c.finish(p, s, c.Weight)
		return
	}
	c.bend(r, s, target)
	for range c.Iterations {
		if c.reached(s, target) {
			break
		}
		for i := n - 2; i >= 0; i-- {
			at := s[i].at.pos
			from := s[n-1].at.pos.minus(at).direction(vec3{})
			to := target.minus(at).direction(vec3{})
			if from != (vec3{}) && to != (vec3{}) {
				c.turn(r, s, i, turnBetween(from, to))
			}
		}
		if c.Pole != (mgl32.Vec3{}) {
			c.swing(r, s, target)
		}
	}
	c.finish(p, s, c.Weight)
}

func (f FABRIK) Apply(r *Rig, p Pose) {
	s := f.start(r, p, f.Target, f.Weight)
	if s == nil {
		return
	}
	target, n := toVec(f.Target), len(s)
	if f.stretch(r, s, target) {
		f.finish(p, s, f.Weight)
		return
	}
	f.bend(r, s, target)
	root := s[0].at.pos
	for i := range s {
		s[i].goal = s[i].at.pos
	}
	pole := toVec(f.Pole)
	for range f.Iterations {
		if s[n-1].goal.minus(target).length() <= float64(f.Tolerance) {
			break
		}
		if pole != (vec3{}) {
			f.face(s, pole)
		}
		s[n-1].goal = target
		for i := n - 2; i >= 0; i-- {
			was := s[i].at.pos.minus(s[i+1].at.pos).direction(vec3{})
			s[i].goal = s[i+1].goal.plus(s[i].goal.minus(s[i+1].goal).direction(was).times(s[i].length))
		}
		s[0].goal = root
		for i := range n - 1 {
			was := s[i+1].at.pos.minus(s[i].at.pos).direction(vec3{})
			s[i+1].goal = s[i].goal.plus(s[i+1].goal.minus(s[i].goal).direction(was).times(s[i].length))
		}
		if f.Limits != nil {
			// Limits act on turns, so each pass starts from where they leave
			// the joints.
			f.aim(r, s)
			for i := range s {
				s[i].goal = s[i].at.pos
			}
		}
	}
	if f.Limits == nil {
		f.aim(r, s)
	}
	f.finish(p, s, f.Weight)
}

// start fills the scratch from the pose. It returns nil when there is
// nothing to do: no weight, a target that is not finite, or one that the
// chain reaches already.
func (c Chain) start(r *Rig, p Pose, target mgl32.Vec3, weight float32) []chainJoint {
	n := len(c.Joints)
	if !(weight > 0) || !finiteVec(target) || c.Scratch == nil || len(c.Scratch.joints) < n || n < 2 {
		return nil
	}
	s := c.Scratch.joints[:n]
	above := identityFrame()
	for k := r.Joints[c.Joints[0]].Parent; k >= 0; k = r.Joints[k].Parent {
		above = toFrame(p[k]).then(above)
	}
	for i, j := range c.Joints {
		s[i] = chainJoint{joint: j, parent: above, local: toFrame(p[j])}
		s[i].start = s[i].local.rot
		if i > 0 {
			link := identityFrame()
			for k := r.Joints[j].Parent; k != c.Joints[i-1]; k = r.Joints[k].Parent {
				link = toFrame(p[k]).then(link)
			}
			s[i].link, s[i].parent = link, s[i-1].at.then(link)
			s[i-1].bone = link.then(s[i].local).pos
		}
		s[i].at = s[i].parent.then(s[i].local)
		if !s[i].at.pos.ok() || !s[i].at.rot.ok() {
			return nil
		}
		if i > 0 {
			s[i-1].length = s[i].at.pos.minus(s[i-1].at.pos).length()
		}
	}
	if c.reached(s, toVec(target)) {
		return nil
	}
	s[n-1].held = s[n-1].at.rot
	return s
}

func (c Chain) reached(s []chainJoint, target vec3) bool {
	return s[len(s)-1].at.pos.minus(target).length() <= float64(c.Tolerance)
}

// stretch points the chain straight at a target out of its reach, and
// reports whether it was.
func (c Chain) stretch(r *Rig, s []chainJoint, target vec3) bool {
	root, reach, n := s[0].at.pos, 0.0, len(s)
	for i := range n - 1 {
		reach += s[i].length
	}
	if target.minus(root).length() < reach {
		return false
	}
	way := target.minus(root).direction(s[n-1].at.pos.minus(root).direction(vec3{}))
	s[0].goal = root
	for i := 1; i < n; i++ {
		s[i].goal = s[i-1].goal.plus(way.times(s[i-1].length))
	}
	c.aim(r, s)
	return true
}

// bend gets the chain ready to solve. A straight chain cannot bend by
// turning its joints towards a target in line with it, so one that has to
// bends a little towards the pole first. A bent one swings towards it.
func (c Chain) bend(r *Rig, s []chainJoint, target vec3) {
	line, pole, out, reach := c.across(s, target)
	if line == (vec3{}) || out.length() > 1e-4*reach {
		c.swing(r, s, target)
		return
	}
	if target.minus(s[0].at.pos).length() >= reach*(1-1e-6) {
		return
	}
	if pole == (vec3{}) {
		pole = line.normal()
	}
	// The first joint leans towards the pole and the next leans back.
	axis := line.cross(pole)
	c.turn(r, s, 0, about(axis, .05))
	c.turn(r, s, 1, about(axis, -.1))
}

// swing turns the chain about the line from its root to the target, which
// keeps the end as far from the target, until it bends towards the pole.
func (c Chain) swing(r *Rig, s []chainJoint, target vec3) {
	line, pole, out, _ := c.across(s, target)
	if line != (vec3{}) && pole != (vec3{}) && out != (vec3{}) {
		c.turn(r, s, 0, turnBetween(out.direction(pole), pole))
	}
}

// across returns the line from the root to the target, the pole square to
// it, how far the inner joints are off it put together, and the reach. It
// has no line for a chain of two, which does not bend.
func (c Chain) across(s []chainJoint, target vec3) (line, pole, out vec3, reach float64) {
	n := len(s)
	root := s[0].at.pos
	for i := range n - 1 {
		reach += s[i].length
	}
	if n < 3 {
		return
	}
	line = target.minus(root).direction(s[n-1].at.pos.minus(root).direction(vec3{}))
	pole = toVec(c.Pole).direction(vec3{}).across(line).direction(vec3{})
	for i := 1; i < n-1; i++ {
		out = out.plus(s[i].at.pos.minus(root).across(line))
	}
	if out.length() <= 1e-9*reach {
		out = vec3{}
	}
	return line, pole, out, reach
}

// face turns each inner FABRIK goal about the line through its neighbours,
// which keeps the bones' lengths, until it is on the side of the pole.
func (c Chain) face(s []chainJoint, pole vec3) {
	for i := 1; i < len(s)-1; i++ {
		a := s[i-1].goal
		line := s[i+1].goal.minus(a).direction(vec3{})
		side := pole.across(line).direction(vec3{})
		if line == (vec3{}) || side == (vec3{}) {
			continue
		}
		off := s[i].goal.minus(a)
		along := line.times(off.dot(line))
		s[i].goal = a.plus(along).plus(side.times(off.minus(along).length()))
	}
}

// aim turns each joint, from the body out, so that its bone points at the
// goal of the next. Each places the next two joints again, which the
// next starts from.
func (c Chain) aim(r *Rig, s []chainJoint) {
	n := len(s)
	for i := range n - 1 {
		at := s[i].at.pos
		from := s[i+1].at.pos.minus(at).direction(vec3{})
		to := s[i+1].goal.minus(at).direction(vec3{})
		if from != (vec3{}) && to != (vec3{}) {
			c.set(r, s, i, turnBetween(from, to))
			place(s, i, min(i+2, n-1))
		}
	}
}

// turn adds a model-space turn to joint i, within its limit, and turns the
// joints after it with it. That is quicker than to place them from their
// parents, and the same but for rounding; finish places them all before it
// writes the pose.
func (c Chain) turn(r *Rig, s []chainJoint, i int, by quat) {
	was := s[i].at.rot
	c.set(r, s, i, by)
	place(s, i, i)
	by, pivot := s[i].at.rot.mul(was.conj()), s[i].at.pos
	for k := i + 1; k < len(s); k++ {
		s[k].parent.rot, s[k].at.rot = by.mul(s[k].parent.rot), by.mul(s[k].at.rot)
		s[k].parent.pos = pivot.plus(by.rotate(s[k].parent.pos.minus(pivot)))
		s[k].at.pos = pivot.plus(by.rotate(s[k].at.pos.minus(pivot)))
	}
}

// set adds a model-space turn to the local rotation of joint i, within its
// limit.
func (c Chain) set(r *Rig, s []chainJoint, i int, by quat) {
	local := s[i].parent.rot.conj().mul(by.mul(s[i].at.rot)).unit()
	if c.Limits != nil {
		local = c.Limits[i].clamp(toQuat(r.Joints[s[i].joint].Bind.Rotation).unit(), local, s[i].bone)
	}
	s[i].local.rot = local
}

// place finds joints first to last in model space, from the parent of the
// first.
func place(s []chainJoint, first, last int) {
	for i := first; i <= last; i++ {
		if i > first {
			s[i].parent = s[i-1].at.then(s[i].link)
		}
		s[i].at = s[i].parent.then(s[i].local)
	}
}

// finish blends the solved rotations with the pose's by weight and writes
// them. The end joint keeps its model-space rotation.
func (c Chain) finish(p Pose, s []chainJoint, weight float32) {
	n := len(s)
	if w := float64(min(weight, 1)); w < 1 {
		for i := range n - 1 {
			s[i].local.rot = s[i].start.slerp(s[i].local.rot, w)
		}
	}
	place(s, 0, n-1)
	s[n-1].local.rot = s[n-1].parent.rot.conj().mul(s[n-1].held).unit()
	for i := range s {
		if !s[i].local.rot.ok() || !s[i].at.pos.ok() {
			return
		}
	}
	for i := range s {
		p[s[i].joint].Rotation = s[i].local.rot.mgl()
	}
}

// clamp limits a local rotation, given the joint's rotation at bind and its
// bone.
func (l Limit) clamp(bind, local quat, bone vec3) quat {
	d := bind.conj().mul(local).unit()
	if l.Hinge != (mgl32.Vec3{}) {
		axis := toVec(l.Hinge).direction(vec3{0, 1, 0})
		d = about(axis, within(d.angleAbout(axis), float64(l.Min), float64(l.Max)))
		return bind.mul(d).unit()
	}
	if l.Swing >= math.Pi && l.Twist >= math.Pi {
		return local
	}
	// d is a swing of the bone after a twist about it.
	axis := bone.direction(vec3{0, 1, 0})
	along := axis.times(d.axis().dot(axis))
	twist := quat{d[0], along[0], along[1], along[2]}.unit()
	swing := d.mul(twist.conj())
	twist = about(axis, within(twist.angleAbout(axis), -float64(l.Twist), float64(l.Twist)))
	if swing.angle() > float64(l.Swing) {
		if swing[0] < 0 {
			swing = swing.negate()
		}
		swing = about(swing.axis().direction(axis.normal()), float64(l.Swing))
	}
	return bind.mul(swing.mul(twist)).unit()
}

// within keeps an angle between lo and hi, going to the bound that is
// nearer the way round.
func within(a, lo, hi float64) float64 {
	if a >= lo && a <= hi {
		return a
	}
	up := math.Mod(lo-a+4*math.Pi, 2*math.Pi)   // from a up to lo
	down := math.Mod(a-hi+4*math.Pi, 2*math.Pi) // from a down to hi
	if up < down {
		return lo
	}
	return hi
}
