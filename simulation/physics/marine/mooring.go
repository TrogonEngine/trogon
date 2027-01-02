//god3:sim

package marine

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// Waterplane locates the four wave probes of a kinematic floating object.
// HalfLength and HalfBeam are distances in metres from the centre to the
// probes on the keel (local X) and the beam (local Z).
type Waterplane struct {
	HalfLength, HalfBeam float32
}

// Pose fits a rigid frame to the sampled surface. The local origin is the
// centre of flotation. Yaw is in radians about Y. Heel adds a transverse
// slope, for example from the wind load on a sail. Missing or invalid
// samples use the supplied still-water centre and report false.
func (p Waterplane) Pose(center vec, yaw, heel float32, height func(x, z float32) (float32, bool)) (mgl32.Mat4, bool) {
	sn, cs := exact.Sincos(float64(yaw))
	keel, beam := vec{float32(cs), 0, -float32(sn)}, vec{float32(sn), 0, float32(cs)}
	var h [4]float32
	ok := height != nil && p.HalfLength > 0 && p.HalfBeam > 0
	if ok {
		x := scale(keel, p.HalfLength)
		z := scale(beam, p.HalfBeam)
		for i, offset := range [4]vec{scale(x, -1), x, scale(z, -1), z} {
			d, valid := height(center[0]+offset[0], center[2]+offset[2])
			if !valid || !(mgl32.Abs(d) <= math.MaxFloat32) {
				ok = false
				break
			}
			h[i] = d
		}
	}
	up := vec{0, 1, heel}
	if ok {
		center[1] = (h[0] + h[1] + h[2] + h[3]) * .25
		up[0] = (h[0] - h[1]) / (2 * p.HalfLength)
		up[2] += (h[2] - h[3]) / (2 * p.HalfBeam)
	}
	// The shortest turn from Y to up, which is never far, and then the yaw.
	up = normalize(up)
	m := mgl32.Translate3D(center[0], center[1], center[2])
	x, y, z := up[0], up[1], up[2]
	for i, c := range [3]vec{
		{1 - float32(x*x/(1+y)), -x, -x * z / (1 + y)},
		up,
		{-x * z / (1 + y), -z, 1 - float32(z*z/(1+y))},
	} {
		m.SetCol(i, madd(madd(vec{0, c[1], 0}, keel, c[0]), beam, c[2]).Vec4(0))
	}
	return m, ok
}

// Catenary samples a hanging line of uniform weight at equal arc length
// intervals. Both endpoints are pinned. When pulled taut the line joins
// the two eyes directly. A vertical slack line folds back on itself. It is
// for drawing: its last bits differ between processors.
func Catenary(points []vec, start, end vec, length float32) {
	if len(points) == 0 {
		return
	}
	points[0] = start
	n := len(points) - 1
	if n == 0 {
		return
	}
	points[n] = end
	delta := end.Sub(start)
	if length <= delta.Len() {
		for i := 1; i < n; i++ {
			points[i] = start.Add(delta.Mul(float32(i) / float32(n)))
		}
		return
	}
	dx, dz := float64(delta[0]), float64(delta[2])
	distance := math.Hypot(dx, dz)
	l, dy := float64(length), float64(delta[1])
	if distance < 1e-6 {
		for i := 1; i < n; i++ {
			arc := l * float64(i) / float64(n)
			points[i] = start.Add(vec{0, float32(max(-arc, dy-(l-arc))), 0})
		}
		return
	}
	// Solve sinh(q)/q = sqrt(L² - dy²)/distance with q = distance/(2a).
	// The vertical shift accounts for unequal attachment heights.
	ratio := math.Sqrt((l-dy)*(l+dy)) / distance
	lo, hi := 0., 1.
	for math.Sinh(hi)/hi < ratio {
		hi *= 2
	}
	for range 36 {
		mid := (lo + hi) * .5
		if math.Sinh(mid)/mid < ratio {
			lo = mid
		} else {
			hi = mid
		}
	}
	q := (lo + hi) * .5
	a := distance / (2 * q)
	t0 := math.Atanh(dy/l) - q
	s0 := math.Sinh(t0)
	y0 := math.Cosh(t0)
	for i := 1; i < n; i++ {
		u := s0 + l*float64(i)/(float64(n)*a)
		f := a * (math.Asinh(u) - t0) / distance
		height := a * (math.Hypot(1, u) - y0)
		points[i] = start.Add(vec{float32(f * dx), float32(height), float32(f * dz)})
	}
}
