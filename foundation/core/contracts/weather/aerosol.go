package weather

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Aerosol adds a soft ellipsoid of dust or mist to the physical atmosphere.
// Move Center with the weather in packet coordinates. Density is the peak
// additional concentration relative to Air.Haze at sea level. The profile
// (1 - r²)² has zero slope at the edge. Overlapping fields add.
type Aerosol struct {
	Center, Radius mgl32.Vec3
	Density        float32
}

func (a Aerosol) Valid() bool {
	if a.Density == 0 {
		return true
	}
	if !(a.Density > 0 && a.Density < 1e6) {
		return false
	}
	for i, r := range a.Radius {
		if !(r > 0 && r < 1e9 && mgl32.Abs(a.Center[i]) < 1e12) {
			return false
		}
	}
	return true
}

// Column integrates concentration along a unit ray for up to distance
// packet metres. In scaled coordinates the cross section is a quartic.
func (a Aerosol) Column(origin, dir mgl32.Vec3, distance float32) float32 {
	if a.Density == 0 || distance <= 0 {
		return 0
	}
	var x, d [3]float64
	var dd, xd float64
	for i, r := range a.Radius {
		x[i] = (float64(origin[i]) - float64(a.Center[i])) / float64(r)
		d[i] = float64(dir[i]) / float64(r)
		dd += d[i] * d[i]
		xd += x[i] * d[i]
	}
	if dd == 0 {
		return 0
	}
	t := -xd / dd
	height := 1.
	for i := range 3 {
		v := x[i] + t*d[i]
		height -= v * v
	}
	if height <= 0 {
		return 0
	}
	scale := math.Sqrt(dd)
	edge := math.Sqrt(height)
	f := func(z float64) float64 {
		u := min(edge, max(-edge, (z-t)*scale))
		return u * (height*height + u*u*(u*u/5-2*height/3))
	}
	return float32(max(0., (f(float64(distance))-f(0))/scale) * float64(a.Density))
}
