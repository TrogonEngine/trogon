package anim

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Solver corrects a pose after blending. Validate it once against the rig,
// before the first Apply. Solvers work in model space, only turn joints
// unless they say otherwise, and need positive uniform scale above the joints
// they move. A target that is not finite leaves the pose alone.
type Solver interface {
	Validate(r *Rig) error
	Apply(r *Rig, p Pose)
}

// Global places one joint in model space.
func (r *Rig) Global(p Pose, joint int) Local {
	if joint < 0 {
		return Identity()
	}
	l := p[joint]
	for i := r.Joints[joint].Parent; i >= 0; i = r.Joints[i].Parent {
		l = p[i].then(l)
	}
	return l
}

// below places a joint relative to one of its ancestors.
func (r *Rig) below(p Pose, ancestor, joint int) Local {
	l := Identity()
	for i := joint; i != ancestor; i = r.Joints[i].Parent {
		l = p[i].then(l)
	}
	return l
}

func (r *Rig) descends(joint, ancestor int) bool {
	for joint > ancestor {
		joint = r.Joints[joint].Parent
	}
	return joint == ancestor
}

func (r *Rig) has(joint int) bool { return joint >= 0 && joint < len(r.Joints) }

// Limb is a two-bone chain such as hip, knee and ankle. Joints between them
// follow rigidly.
type Limb struct {
	Upper, Mid, End int
	// Pole is the model-space direction in which the middle joint bends.
	Pole mgl32.Vec3
	// Soft is the last part of the reach, as a fraction in [0, 1), where the
	// limb eases towards straight and trails the target. Without it the
	// middle joint snaps when a target leaves the reach.
	Soft float32
}

func (l Limb) Validate(r *Rig) error {
	if !r.has(l.Upper) || !r.has(l.Mid) || !r.has(l.End) || l.Upper == l.Mid || l.Mid == l.End || !r.descends(l.Mid, l.Upper) || !r.descends(l.End, l.Mid) {
		return fmt.Errorf("joints %d, %d and %d are not a limb", l.Upper, l.Mid, l.End)
	}
	if !finiteVec(l.Pole) || length2(l.Pole) < 1e-12 {
		return fmt.Errorf("limb at joint %d has no pole direction", l.Upper)
	}
	if !(l.Soft >= 0 && l.Soft < 1) {
		return fmt.Errorf("limb at joint %d has softness %v outside [0, 1)", l.Upper, l.Soft)
	}
	return nil
}

// TwoBone reaches for a model-space target with the end joint, which keeps
// its model-space rotation.
type TwoBone struct {
	Limb
	Target mgl32.Vec3
	Weight float32
}

func (t TwoBone) Validate(r *Rig) error {
	if !finite(t.Weight) {
		return fmt.Errorf("limb at joint %d has weight %v", t.Upper, t.Weight)
	}
	return t.Limb.Validate(r)
}

func (t TwoBone) Apply(r *Rig, p Pose) {
	t.reach(r, p, t.Target, mgl32.QuatIdent(), t.Weight, 1)
}

// reach turns the end joint by turn on top of its current model rotation.
// Hold says how far the pole and the softness apply. At 0 the limb keeps the
// plane it bends in, so a target at the end joint leaves the pose as it is.
// Between, the limb turns the short way from that solution to the full one.
func (l Limb) reach(r *Rig, p Pose, target mgl32.Vec3, turn mgl32.Quat, weight, hold float32) {
	if !(weight > 0) || !finiteVec(target) {
		return
	}
	root := r.Global(p, r.Joints[l.Upper].Parent)
	a := root.then(p[l.Upper])
	midParent := a.then(r.below(p, l.Upper, r.Joints[l.Mid].Parent))
	b := midParent.then(p[l.Mid])
	endParent := b.then(r.below(p, l.Mid, r.Joints[l.End].Parent))
	c := endParent.then(p[l.End])

	ab, bc := b.Position.Sub(a.Position), c.Position.Sub(b.Position)
	upper, lower := math.Sqrt(length2(ab)), math.Sqrt(length2(bc))
	if !(upper > 1e-6 && lower > 1e-6 && upper+lower < math.MaxFloat32) {
		return
	}
	ab, bc = direction(ab, ab), direction(bc, bc)
	dir := direction(target.Sub(a.Position), direction(c.Position.Sub(a.Position), ab))
	far := math.Sqrt(length2(target.Sub(a.Position)))
	pole := side(l.Pole, dir, side(ab, dir, perpendicular(dir)))
	// solve bends the limb towards bend, which is square to dir. Was is the
	// normal of the plane it bends in now.
	solve := func(soft float32, bend, was mgl32.Vec3) (hip, knee mgl32.Quat) {
		d := limit(far, upper, lower, float64(soft))
		along := (float64(upper*upper) - float64(lower*lower) + float64(d*d)) / (2 * d)
		out := math.Sqrt(max(0, float64(upper*upper)-float64(along*along)))
		now := bend.Cross(dir)
		newAB := direction(dir.Mul(float32(along)).Add(bend.Mul(float32(out))), dir)
		newBC := direction(dir.Mul(float32(d-along)).Sub(bend.Mul(float32(out))), dir)
		return carry(ab, was, newAB, now), carry(bc, was, newBC, now)
	}

	// Carry the old bend plane to the new one. A nearly straight limb has no
	// plane of its own and borrows the pole's, gradually so it cannot twist.
	own := ab.Cross(bc)
	was := own
	s := float32(math.Sqrt(length2(own)))
	if s < .1 {
		hinge := side(l.Pole.Cross(ab), ab, perpendicular(ab))
		was = was.Add(hinge.Mul(.1 - s))
	}
	hip, knee := solve(l.Soft, pole, was)
	if hold < 1 {
		hip0, knee0 := solve(0, pole, was)
		if s > 1e-4 {
			hip0, knee0 = solve(0, side(dir.Cross(own), dir, pole), own)
		}
		// Relative to the thigh, so that the knee only changes how it bends.
		bent := mgl32.QuatSlerp(unit(hip0.Conjugate().Mul(knee0)), unit(hip.Conjugate().Mul(knee)), hold)
		hip = mgl32.QuatSlerp(hip0, hip, hold)
		knee = unit(hip.Mul(bent))
	}

	set := func(joint int, parent, rotation mgl32.Quat) {
		local := unit(parent.Conjugate().Mul(rotation))
		if weight < 1 {
			local = mgl32.QuatSlerp(p[joint].Rotation, local, weight)
		}
		p[joint].Rotation = local
	}
	set(l.Upper, root.Rotation, hip.Mul(a.Rotation))
	set(l.Mid, unit(hip.Mul(midParent.Rotation)), knee.Mul(b.Rotation))
	// A partial weight leaves the limb part of the way, so the end joint is
	// set against where its parents really are.
	above := r.Global(p, r.Joints[l.End].Parent).Rotation
	p[l.End].Rotation = unit(above.Conjugate().Mul(power(turn, min(weight, 1))).Mul(c.Rotation))
}

// limit keeps a distance within what two bones can span. With softness it
// approaches full reach along an exponential with a continuous slope.
func limit(d, upper, lower, soft float64) float64 {
	full := upper + lower
	if ease := full * soft; ease > 0 && d > full-ease {
		d = full - float64(ease*math.Exp(-(d-full+ease)/ease))
	}
	return max(full*1e-4, math.Abs(upper-lower), min(d, full))
}

// direction normalises v, or returns or when v is too short.
func direction(v, or mgl32.Vec3) mgl32.Vec3 {
	n := math.Sqrt(length2(v))
	if !(n > 1e-6 && n <= math.MaxFloat64) {
		return or
	}
	return mgl32.Vec3{float32(float64(v[0]) / n), float32(float64(v[1]) / n), float32(float64(v[2]) / n)}
}

// side is the direction of v square to the unit vector axis.
func side(v, axis, or mgl32.Vec3) mgl32.Vec3 {
	v = direction(v, mgl32.Vec3{})
	v = v.Sub(axis.Mul(v.Dot(axis)))
	if length2(v) < 1e-8 {
		return or
	}
	v = direction(v, or)
	return direction(v.Sub(axis.Mul(v.Dot(axis))), or)
}

func perpendicular(v mgl32.Vec3) mgl32.Vec3 {
	if mgl32.Abs(v[0]) < .6 {
		return direction(v.Cross(mgl32.Vec3{1, 0, 0}), mgl32.Vec3{0, 1, 0})
	}
	return direction(v.Cross(mgl32.Vec3{0, 1, 0}), mgl32.Vec3{0, 0, 1})
}

// arc is the rotation between unit vectors. For opposite ones it turns half
// way about axis first, which must be square to from.
func arc(from, to, axis mgl32.Vec3) mgl32.Quat {
	if from.Dot(to) < 0 {
		return arc(from.Mul(-1), to, axis).Mul(mgl32.Quat{V: axis})
	}
	return unit(mgl32.Quat{W: 1 + from.Dot(to), V: from.Cross(to)})
}

// carry rotates direction x0 to x1 and the normal n0 to n1.
func carry(x0, n0, x1, n1 mgl32.Vec3) mgl32.Quat {
	n0 = side(n0, x0, perpendicular(x0))
	q := arc(x0, x1, n0)
	n0 = side(q.Rotate(n0), x1, perpendicular(x1))
	return unit(arc(n0, side(n1, x1, n0), x1).Mul(q))
}
