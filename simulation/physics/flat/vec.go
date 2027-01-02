//god3:sim

package flat

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/exact"
)

// vec is a working vector. Inputs and results are float32; the solver
// works in float64, so a tile seam is not a step. Every product is rounded
// before it is summed, so no build fuses it into a different result.
type vec [2]float64

func wide(v mgl32.Vec2) vec { return vec{float64(v[0]), float64(v[1])} }

func (v vec) narrow() mgl32.Vec2 { return mgl32.Vec2{float32(v[0]), float32(v[1])} }

func add(a, b vec) vec { return vec{a[0] + b[0], a[1] + b[1]} }

func sub(a, b vec) vec { return vec{a[0] - b[0], a[1] - b[1]} }

func scale(a vec, s float64) vec { return vec{a[0] * s, a[1] * s} }

func neg(a vec) vec { return vec{-a[0], -a[1]} }

// madd returns a + b*s.
func madd(a, b vec, s float64) vec {
	return vec{a[0] + float64(b[0]*s), a[1] + float64(b[1]*s)}
}

func dot(a, b vec) float64 { return float64(a[0]*b[0]) + float64(a[1]*b[1]) }

func cross(a, b vec) float64 { return float64(a[0]*b[1]) - float64(a[1]*b[0]) }

func length(a vec) float64 { return math.Sqrt(dot(a, a)) }

// normalize returns a unit vector and the length, or the zero vector and 0.
func normalize(a vec) (vec, float64) {
	l := length(a)
	if l < 1e-12 {
		return vec{}, 0
	}
	return vec{a[0] / l, a[1] / l}, l
}

func vmin(a, b vec) vec { return vec{min(a[0], b[0]), min(a[1], b[1])} }

func vmax(a, b vec) vec { return vec{max(a[0], b[0]), max(a[1], b[1])} }

func clamp(x, lo, hi float64) float64 { return max(lo, min(hi, x)) }

// rotation is a cosine and a sine.
type rotation struct{ c, s float64 }

// rotate returns the rotation by angle. A float32 quarter turn misses the
// axis by 4e-8; it is snapped, so tiles turned by quarters stay square.
func rotate(angle float64) rotation {
	s, c := exact.Sincos(angle)
	switch {
	case math.Abs(s) < 1e-6:
		s, c = 0, math.Copysign(1, c)
	case math.Abs(c) < 1e-6:
		s, c = math.Copysign(1, s), 0
	}
	return rotation{c, s}
}

func (r rotation) apply(v vec) vec {
	return vec{float64(r.c*v[0]) - float64(r.s*v[1]), float64(r.s*v[0]) + float64(r.c*v[1])}
}

// turn returns the short way from angle a to angle b, in (-pi, pi].
func turn(a, b float64) float64 {
	d := math.Remainder(b-a, 2*math.Pi)
	if d <= -math.Pi {
		d += 2 * math.Pi
	}
	return d
}
