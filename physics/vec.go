//god3:sim

package physics

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Simulation vector math. mgl32's methods sum unrounded products, which
// the compiler may fuse into multiply-adds in one binary and not another;
// these round every product first (blueprint §3, "Determinism scope"), and
// simlint checks them.

type vec3 = mgl32.Vec3

func add(a, b vec3) vec3 { return vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

func sub(a, b vec3) vec3 { return vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func scale(a vec3, s float32) vec3 { return vec3{a[0] * s, a[1] * s, a[2] * s} }

func neg(a vec3) vec3 { return vec3{-a[0], -a[1], -a[2]} }

// madd returns a + b*s.
func madd(a, b vec3, s float32) vec3 {
	return vec3{a[0] + float32(b[0]*s), a[1] + float32(b[1]*s), a[2] + float32(b[2]*s)}
}

func mul(a, b vec3) vec3 { return vec3{a[0] * b[0], a[1] * b[1], a[2] * b[2]} }

func dot(a, b vec3) float32 {
	return float32(a[0]*b[0]) + float32(a[1]*b[1]) + float32(a[2]*b[2])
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

// normalize returns a unit vector and the length, or the zero vector and 0.
func normalize(a vec3) (vec3, float32) {
	l := length(a)
	if l < 1e-12 {
		return vec3{}, 0
	}
	return scale(a, 1/l), l
}

func vmin(a, b vec3) vec3 { return vec3{min(a[0], b[0]), min(a[1], b[1]), min(a[2], b[2])} }

func vmax(a, b vec3) vec3 { return vec3{max(a[0], b[0]), max(a[1], b[1]), max(a[2], b[2])} }

func clamp(x, lo, hi float32) float32 { return max(lo, min(hi, x)) }

// After clearing the sign, every finite float32 is below the infinity
// encoding. Infinities and all NaNs have an all-ones exponent.
func finite(x float32) bool { return math.Float32bits(x)&0x7fffffff < 0x7f800000 }

func finite3(a vec3) bool { return finite(a[0]) && finite(a[1]) && finite(a[2]) }

// quat is a rotation, mgl32's layout: W and V (x, y, z).
type quat = mgl32.Quat

// rotate returns v rotated by the unit quaternion q.
func rotate(q quat, v vec3) vec3 {
	return rotateComponents(q.V[0], q.V[1], q.V[2], q.W, v[0], v[1], v[2])
}

// unrotate returns v rotated by q's inverse.
func unrotate(q quat, v vec3) vec3 {
	return rotateComponents(-q.V[0], -q.V[1], -q.V[2], q.W, v[0], v[1], v[2])
}

// Scalar arguments keep the two cross products in registers, including
// for an inverse rotation. Keep v + t*w grouped before the second cross.
func rotateComponents(x, y, z, w, vx, vy, vz float32) vec3 {
	tx := 2 * (float32(y*vz) - float32(z*vy))
	ty := 2 * (float32(z*vx) - float32(x*vz))
	tz := 2 * (float32(x*vy) - float32(y*vx))
	return vec3{
		(vx + float32(tx*w)) + (float32(y*tz) - float32(z*ty)),
		(vy + float32(ty*w)) + (float32(z*tx) - float32(x*tz)),
		(vz + float32(tz*w)) + (float32(x*ty) - float32(y*tx)),
	}
}

// normQuat returns q normalized, or the identity for a zero or non-finite q.
func normQuat(q quat) quat {
	n := sqrt(float32(q.W*q.W) + dot(q.V, q.V))
	if !(n > 1e-12) || !finite(n) {
		return quat{W: 1}
	}
	return quat{W: q.W / n, V: scale(q.V, 1/n)}
}
