//god3:sim

package cloth

import "math"

// Vector math with every product rounded, as in package physics: mgl32's
// own may be fused into sums on one processor and not on another.

func add(a, b V) V { return V{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

func sub(a, b V) V { return V{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func scale(a V, s float32) V {
	return V{float32(a[0] * s), float32(a[1] * s), float32(a[2] * s)}
}

// madd returns a + b*s.
func madd(a, b V, s float32) V { return add(a, scale(b, s)) }

func dot(a, b V) float32 {
	return float32(a[0]*b[0]) + float32(a[1]*b[1]) + float32(a[2]*b[2])
}

func cross(a, b V) V {
	return V{
		float32(a[1]*b[2]) - float32(a[2]*b[1]),
		float32(a[2]*b[0]) - float32(a[0]*b[2]),
		float32(a[0]*b[1]) - float32(a[1]*b[0]),
	}
}

func length(a V) float32 { return float32(math.Sqrt(float64(dot(a, a)))) }

// normalize returns the unit vector along a, which is not zero.
func normalize(a V) V { return scale(a, 1/length(a)) }
