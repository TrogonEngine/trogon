package rigid

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Vector math with every product rounded, as in package physics: mgl32's
// own may be fused into sums on one processor and not on another.

type vec = mgl32.Vec3

func add(a, b vec) vec { return vec{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

func sub(a, b vec) vec { return vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func scale(a vec, s float32) vec {
	return vec{float32(a[0] * s), float32(a[1] * s), float32(a[2] * s)}
}

// madd returns a + b*s.
func madd(a, b vec, s float32) vec { return add(a, scale(b, s)) }

func dot(a, b vec) float32 {
	return float32(a[0]*b[0]) + float32(a[1]*b[1]) + float32(a[2]*b[2])
}

func cross(a, b vec) vec {
	return vec{
		float32(a[1]*b[2]) - float32(a[2]*b[1]),
		float32(a[2]*b[0]) - float32(a[0]*b[2]),
		float32(a[0]*b[1]) - float32(a[1]*b[0]),
	}
}

func length(a vec) float32 { return float32(math.Sqrt(float64(dot(a, a)))) }

// normalize returns the unit vector along a, which is not zero.
func normalize(a vec) vec { return scale(a, 1/length(a)) }

// rotate returns v rotated by the unit quaternion q.
func rotate(q mgl32.Quat, v vec) vec {
	t := scale(cross(q.V, v), 2)
	return add(madd(v, t, q.W), cross(q.V, t))
}

// unit reports whether q is a rotation.
func unit(q mgl32.Quat) bool {
	return mgl32.Abs(float32(math.Sqrt(float64(float32(q.W*q.W)+dot(q.V, q.V))))-1) < .001
}
