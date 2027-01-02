package anim

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/exact"
)

// The chain solvers give the same bits on every processor. They work in
// float64 and write every product that feeds a sum as float64(x*y), which
// keeps the compiler from fusing the two; so is a product a method returns,
// as it may be inlined into a sum. Package exacttest checks them.

type vec3 [3]float64

// quat is w, x, y, z.
type quat [4]float64

// frame is a joint-local or model-space transform.
type frame struct {
	pos, scale vec3
	rot        quat
}

func toVec(v mgl32.Vec3) vec3 { return vec3{float64(v[0]), float64(v[1]), float64(v[2])} }
func toQuat(q mgl32.Quat) quat {
	return quat{float64(q.W), float64(q.V[0]), float64(q.V[1]), float64(q.V[2])}
}
func toFrame(l Local) frame { return frame{toVec(l.Position), toVec(l.Scale), toQuat(l.Rotation)} }

func (q quat) mgl() mgl32.Quat {
	return mgl32.Quat{W: float32(q[0]), V: mgl32.Vec3{float32(q[1]), float32(q[2]), float32(q[3])}}
}

func (a vec3) plus(b vec3) vec3  { return vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a vec3) minus(b vec3) vec3 { return vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a vec3) times(s float64) vec3 {
	return vec3{float64(a[0] * s), float64(a[1] * s), float64(a[2] * s)}
}
func (a vec3) each(b vec3) vec3 {
	return vec3{float64(a[0] * b[0]), float64(a[1] * b[1]), float64(a[2] * b[2])}
}
func (a vec3) dot(b vec3) float64 {
	return float64(a[0]*b[0]) + float64(a[1]*b[1]) + float64(a[2]*b[2])
}
func (a vec3) cross(b vec3) vec3 {
	return vec3{float64(a[1]*b[2]) - float64(a[2]*b[1]), float64(a[2]*b[0]) - float64(a[0]*b[2]), float64(a[0]*b[1]) - float64(a[1]*b[0])}
}
func (a vec3) length() float64 { return math.Sqrt(a.dot(a)) }
func (a vec3) ok() bool {
	return !math.IsNaN(a[0]+a[1]+a[2]) && !math.IsInf(a[0], 0) && !math.IsInf(a[1], 0) && !math.IsInf(a[2], 0)
}

// direction normalises a, or returns or when a is too short.
func (a vec3) direction(or vec3) vec3 {
	n := a.length()
	if !(n > 1e-12 && n <= math.MaxFloat64) {
		return or
	}
	return vec3{a[0] / n, a[1] / n, a[2] / n}
}

// across is the part of a square to the unit vector axis.
func (a vec3) across(axis vec3) vec3 { return a.minus(axis.times(a.dot(axis))) }

// normal is a unit vector square to the unit vector a.
func (a vec3) normal() vec3 {
	if math.Abs(a[0]) < .6 {
		return a.cross(vec3{1, 0, 0}).direction(vec3{0, 1, 0})
	}
	return a.cross(vec3{0, 1, 0}).direction(vec3{0, 0, 1})
}

func (q quat) dot(r quat) float64 {
	return float64(q[0]*r[0]) + float64(q[1]*r[1]) + float64(q[2]*r[2]) + float64(q[3]*r[3])
}
func (q quat) conj() quat   { return quat{q[0], -q[1], -q[2], -q[3]} }
func (q quat) axis() vec3   { return vec3{q[1], q[2], q[3]} }
func (q quat) negate() quat { return quat{-q[0], -q[1], -q[2], -q[3]} }
func (q quat) ok() bool {
	return vec3{q[1], q[2], q[3]}.ok() && !math.IsNaN(q[0]) && !math.IsInf(q[0], 0)
}

func (q quat) mul(r quat) quat {
	return quat{
		float64(q[0]*r[0]) - float64(q[1]*r[1]) - float64(q[2]*r[2]) - float64(q[3]*r[3]),
		float64(q[0]*r[1]) + float64(q[1]*r[0]) + float64(q[2]*r[3]) - float64(q[3]*r[2]),
		float64(q[0]*r[2]) - float64(q[1]*r[3]) + float64(q[2]*r[0]) + float64(q[3]*r[1]),
		float64(q[0]*r[3]) + float64(q[1]*r[2]) - float64(q[2]*r[1]) + float64(q[3]*r[0]),
	}
}

// unit always divides, or is the identity for a quaternion near zero.
func (q quat) unit() quat {
	n := math.Sqrt(q.dot(q))
	if !(n > 1e-20 && n <= math.MaxFloat64) {
		return quat{1, 0, 0, 0}
	}
	return quat{q[0] / n, q[1] / n, q[2] / n, q[3] / n}
}

// rotate turns v by the unit quaternion q.
func (q quat) rotate(v vec3) vec3 {
	u := q.axis()
	t := u.cross(v).times(2)
	return v.plus(t.times(q[0])).plus(u.cross(t))
}

// about is the turn by an angle about a unit axis.
func about(axis vec3, angle float64) quat {
	s, c := exact.Sincos(angle / 2)
	return quat{c, float64(axis[0] * s), float64(axis[1] * s), float64(axis[2] * s)}
}

// angleAbout is the angle of q about a unit axis that its own axis lies
// along, from -π to π.
func (q quat) angleAbout(axis vec3) float64 {
	if q[0] < 0 {
		q = q.negate()
	}
	return 2 * exact.Atan2(q.axis().dot(axis), q[0])
}

// angle is how far q turns, from 0 to π.
func (q quat) angle() float64 { return 2 * exact.Atan2(q.axis().length(), math.Abs(q[0])) }

// turnBetween is the shortest turn from one unit vector to another. Opposite
// ones turn half way about a vector square to from.
func turnBetween(from, to vec3) quat {
	d := from.dot(to)
	if d < -1+1e-12 {
		n := from.normal()
		return quat{0, n[0], n[1], n[2]}
	}
	c := from.cross(to)
	return quat{1 + d, c[0], c[1], c[2]}.unit()
}

// slerp is mgl32.QuatSlerp for unit quaternions, with the same bits on
// every processor.
func (q quat) slerp(r quat, t float64) quat {
	d := q.dot(r)
	if d < 0 {
		r, d = r.negate(), -d
	}
	if d > .9995 {
		return quat{q[0] + float64((r[0]-q[0])*t), q[1] + float64((r[1]-q[1])*t), q[2] + float64((r[2]-q[2])*t), q[3] + float64((r[3]-q[3])*t)}.unit()
	}
	theta := exact.Atan2(math.Sqrt(1-float64(d*d)), d)
	s, c := exact.Sincos(float64(theta * t))
	rel := quat{r[0] - float64(q[0]*d), r[1] - float64(q[1]*d), r[2] - float64(q[2]*d), r[3] - float64(q[3]*d)}.unit()
	return quat{float64(q[0]*c) + float64(rel[0]*s), float64(q[1]*c) + float64(rel[1]*s), float64(q[2]*c) + float64(rel[2]*s), float64(q[3]*c) + float64(rel[3]*s)}
}

// then places a child under f. It is exact without shear, so turned joints
// need uniform scale above them.
func (f frame) then(c frame) frame {
	return frame{
		pos:   f.pos.plus(f.rot.rotate(f.scale.each(c.pos))),
		scale: f.scale.each(c.scale),
		rot:   f.rot.mul(c.rot).unit(),
	}
}

func identityFrame() frame { return frame{scale: vec3{1, 1, 1}, rot: quat{1, 0, 0, 0}} }
