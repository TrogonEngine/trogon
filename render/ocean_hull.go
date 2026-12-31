package render

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// WaterlineHull describes a symmetric hull in the XZ plane. Along is the
// unit direction to the bow. Stern and Bow hold the linear through
// quartic coefficients of half-width in metres. Both start at HalfBeam.
// Evaluate the polynomial on the signed longitudinal
// coordinate divided by HalfLength (-1 at the stern, +1 at the bow).
// DistanceScale controls the width of the foam band (1 for metres).
type WaterlineHull struct {
	Center, Along             mgl32.Vec2
	HalfLength, DistanceScale float32
	HalfBeam                  float32
	// Clip limits contact to this XZ half-extent around Center.
	// Zero leaves the contact field unbounded.
	Clip       float32
	Stern, Bow [4]float32
}

func (b *WaterlineHull) valid() bool {
	return finite(b.Center[:]...) && finite(b.Stern[:]...) && finite(b.Bow[:]...) &&
		finite(b.HalfLength, b.DistanceScale, b.Clip, b.HalfBeam) && b.Clip >= 0 && b.HalfBeam >= 0 && b.HalfLength > 0 && b.DistanceScale > 0 &&
		mgl32.Abs(b.Along.LenSqr()-1) < 1e-4
}

// Match swell_contact, including the two end planes and the corner
// distance. A sloping plank needs a narrower transverse distance.
func (b *WaterlineHull) Distance(x, z float32) float32 {
	dx, dz := x-b.Center[0], z-b.Center[1]
	if b.Clip > 0 && max(mgl32.Abs(dx), mgl32.Abs(dz)) > b.Clip {
		return 3
	}
	long := dx*b.Along[0] + dz*b.Along[1]
	cross := mgl32.Abs(dz*b.Along[0] - dx*b.Along[1])
	u := min(1, max(-1, long/b.HalfLength))
	c := &b.Bow
	if u < 0 {
		c = &b.Stern
	}
	width := b.HalfBeam + u*(c[0]+u*(c[1]+u*(c[2]+u*c[3])))
	side, beyond := cross-width, mgl32.Abs(long)-b.HalfLength
	if beyond > 0 && side > 0 {
		return b.DistanceScale * float32(math.Sqrt(float64(beyond*beyond+side*side)))
	}
	slope := (c[0] + u*(2*c[1]+u*(3*c[2]+u*4*c[3]))) / b.HalfLength
	return b.DistanceScale * max(beyond, side/float32(math.Sqrt(float64(1+slope*slope))))
}

type waterlineHulls []WaterlineHull

func (hs waterlineHulls) edge(x, z float32) float32 {
	d := float32(3)
	for i := range hs {
		d = min(d, hs[i].Distance(x, z))
	}
	return d
}
