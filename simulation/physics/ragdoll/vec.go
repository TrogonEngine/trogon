//god3:sim

package ragdoll

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// Vector math with every product rounded, as in package physics: mgl32's
// own may be fused into sums on one processor and not on another.

type (
	vec3 = mgl32.Vec3
	quat = mgl32.Quat
)

func add(a, b vec3) vec3 { return vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

func sub(a, b vec3) vec3 { return vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func neg(a vec3) vec3 { return vec3{-a[0], -a[1], -a[2]} }

func scale(a vec3, s float32) vec3 {
	return vec3{float32(a[0] * s), float32(a[1] * s), float32(a[2] * s)}
}

// madd returns a + b*s.
func madd(a, b vec3, s float32) vec3 { return add(a, scale(b, s)) }

func dot(a, b vec3) float32 {
	return float32(float32(a[0]*b[0]) + float32(a[1]*b[1]) + float32(a[2]*b[2]))
}

func cross(a, b vec3) vec3 {
	return vec3{
		float32(a[1]*b[2]) - float32(a[2]*b[1]),
		float32(a[2]*b[0]) - float32(a[0]*b[2]),
		float32(a[0]*b[1]) - float32(a[1]*b[0]),
	}
}

func sqrt(x float32) float32 { return float32(math.Sqrt(float64(x))) }

func length(a vec3) float32 { return sqrt(dot(a, a)) }

// normalize returns a unit vector and the length, or zeros.
func normalize(a vec3) (vec3, float32) {
	l := length(a)
	if !(l > 1e-9) {
		return vec3{}, 0
	}
	return vec3{a[0] / l, a[1] / l, a[2] / l}, l
}

func flat(a vec3) vec3 { return vec3{a[0], 0, a[2]} }

func clamp(x, lo, hi float32) float32 { return max(lo, min(hi, x)) }

func finite(xs ...float32) bool {
	for _, x := range xs {
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return false
		}
	}
	return true
}

func finite3(a vec3) bool { return finite(a[0], a[1], a[2]) }

func identity() quat { return quat{W: 1} }

func rotate(q quat, v vec3) vec3 {
	t := scale(cross(q.V, v), 2)
	return add(madd(v, t, q.W), cross(q.V, t))
}

func unrotate(q quat, v vec3) vec3 { return rotate(conj(q), v) }

func conj(q quat) quat { return quat{W: q.W, V: neg(q.V)} }

// mul returns the rotation b, then a.
func mul(a, b quat) quat {
	return quat{
		W: float32(a.W*b.W) - dot(a.V, b.V),
		V: add(madd(scale(b.V, a.W), a.V, b.W), cross(a.V, b.V)),
	}
}

func dotQuat(a, b quat) float32 { return float32(a.W*b.W) + dot(a.V, b.V) }

// unit returns q normalized, or the identity for one that cannot be.
func unit(q quat) quat {
	n := sqrt(dotQuat(q, q))
	if !(n > 1e-9) || !finite(n) {
		return identity()
	}
	return quat{W: q.W / n, V: vec3{q.V[0] / n, q.V[1] / n, q.V[2] / n}}
}

// isUnit reports whether q is a rotation.
func isUnit(q quat) bool {
	n := dotQuat(q, q)
	return n > 0.998 && n < 1.002
}

// between returns the shortest rotation from one unit vector to another.
func between(a, b vec3) quat {
	if d := dot(a, b); d > -0.9999 {
		return unit(quat{W: 1 + d, V: cross(a, b)})
	}
	n, _ := normalize(cross(a, vec3{1, 0, 0}))
	if n == (vec3{}) {
		n = vec3{0, 1, 0}
	}
	return quat{V: n}
}

// basis returns the rotation that takes X, Y and Z to three unit vectors at
// right angles.
func basis(x, y, z vec3) quat {
	// The largest of the four is far from 0.
	w, a, b, c := 1+x[0]+y[1]+z[2], 1+x[0]-y[1]-z[2], 1-x[0]+y[1]-z[2], 1-x[0]-y[1]+z[2]
	switch max(w, a, b, c) {
	case w:
		return unit(quat{W: w, V: vec3{y[2] - z[1], z[0] - x[2], x[1] - y[0]}})
	case a:
		return unit(quat{W: y[2] - z[1], V: vec3{a, x[1] + y[0], z[0] + x[2]}})
	case b:
		return unit(quat{W: z[0] - x[2], V: vec3{x[1] + y[0], b, y[2] + z[1]}})
	}
	return unit(quat{W: x[1] - y[0], V: vec3{z[0] + x[2], y[2] + z[1], c}})
}

// spinOf returns the turn from a to b as an angular velocity over dt.
func spinOf(a, b quat, dt float32) vec3 {
	q := mul(b, conj(a))
	if q.W < 0 {
		q = quat{W: -q.W, V: neg(q.V)}
	}
	axis, l := normalize(q.V)
	if l < 1e-7 {
		return vec3{}
	}
	return scale(axis, float32(2*exact.Atan2(float64(l), float64(q.W)))/dt)
}

// mix returns the pose a share s of the way from a to b: a itself at 0 and b
// itself at 1.
func mix(a, b pose, s float32) pose {
	switch {
	case s <= 0:
		return a
	case s >= 1:
		return b
	}
	to := b.rot
	if dotQuat(a.rot, to) < 0 {
		to = quat{W: -to.W, V: neg(to.V)}
	}
	return pose{
		at:  madd(a.at, sub(b.at, a.at), s),
		rot: unit(quat{W: a.rot.W + float32((to.W-a.rot.W)*s), V: madd(a.rot.V, sub(to.V, a.rot.V), s)}),
	}
}

// pose is a place and a rotation.
type pose struct {
	at  vec3
	rot quat
}

func poseOf(t *world.Transform) pose { return pose{t.Position, t.Rotation} }

// under returns the local pose that puts something at p below a parent.
func under(parent *world.GlobalTransform, p pose) pose {
	inv := conj(unit(parent.Rotation))
	d := rotate(inv, sub(p.at, parent.Position))
	return pose{vec3{d[0] / parent.Scale[0], d[1] / parent.Scale[1], d[2] / parent.Scale[2]}, unit(mul(inv, p.rot))}
}

// segments returns the least distance between two segments.
func segments(p1, q1, p2, q2 vec3) float32 {
	d1, d2, r := sub(q1, p1), sub(q2, p2), sub(p1, p2)
	a, e, f := dot(d1, d1), dot(d2, d2), dot(d2, r)
	var s, t float32
	switch {
	case a < 1e-12 && e < 1e-12:
	case a < 1e-12:
		t = clamp(f/e, 0, 1)
	default:
		c := dot(d1, r)
		if e < 1e-12 {
			s = clamp(-c/a, 0, 1)
			break
		}
		b := dot(d1, d2)
		if n := float32(a*e) - float32(b*b); n > 1e-12 {
			s = clamp((float32(b*f)-float32(c*e))/n, 0, 1)
		}
		t = (float32(b*s) + f) / e
		if t < 0 {
			t, s = 0, clamp(-c/a, 0, 1)
		} else if t > 1 {
			t, s = 1, clamp((b-c)/a, 0, 1)
		}
	}
	return length(sub(madd(p1, d1, s), madd(p2, d2, t)))
}
