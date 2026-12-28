package render

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// LensSurface is one interface from sensor towards scene. Distance is
// from the previous vertex (the aperture stop for the first surface).
// Positive radius puts the sphere centre towards the scene. Zero is
// plane. All lengths are millimetres. Index and Abbe describe the
// material immediately after the interface. Use 1 for the final air.
type LensSurface struct {
	Distance, Radius, ClearRadius float32
	Index, Abbe                   float32
}

// Doublet is a roughly 50 mm air-spaced pair of biconvex elements.
func Doublet() []LensSurface {
	return []LensSurface{
		{3, 100, 18, 1.52, 60}, {6, -100, 18, 1, 0},
		{3, 100, 18, 1.5, 52}, {6, -100, 18, 1, 0},
	}
}

// Solve the sensor-to-stop distance using the first-order ray transfer
// matrix. The view origin lies at the last vertex. Scale the film gate
// to keep the requested perspective at the paraxial focus distance.
func (c ReferenceSettings) lensTable(v gfx.View) ([]byte, error) {
	if len(c.Lens) == 0 {
		return nil, nil
	}
	stop, focus := v.Lens.FStop, v.Lens.FocusDistance*1000
	if c.ThinLens || len(c.Lens) < 2 || len(c.Lens) > 24 || !finite(stop, focus) || stop <= 0 || focus <= 0 || c.Lens[len(c.Lens)-1].Index != 1 {
		return nil, fmt.Errorf("render: physical lens needs 2–24 surfaces ending in air, positive f-stop and focus, and ThinLens off")
	}
	table := make([]byte, 20*(1+len(c.Lens)))
	put := func(i int, v float32) { putU32(table[4*i:], math.Float32bits(v)) }
	a, b, u, w := 1., 0., 0., 1.
	index := 1.
	var z float32
	sag := func(radius, height float32) float64 {
		r, h := float64(radius), float64(height)
		if r == 0 {
			return 0
		}
		// Rationalize the difference to retain the edge offset even
		// when the surface is nearly flat.
		return h * h / (r + math.Copysign(math.Sqrt(r*r-h*h), r))
	}
	var last LensSurface
	for i, s := range c.Lens {
		if !finite(s.Distance, s.Radius, s.ClearRadius, s.Index, s.Abbe) || s.Distance <= 0 || s.Distance > 2000 || s.ClearRadius <= 0 || s.ClearRadius > 500 || s.Radius != 0 && math.Abs(float64(s.Radius)) <= float64(s.ClearRadius) || s.Index < 1 || s.Index > 3 || s.Abbe != 0 && (s.Abbe < 1 || s.Abbe > 200 || s.Index == 1) {
			return nil, fmt.Errorf("render: invalid lens surface %d", i)
		}
		height := s.ClearRadius
		if i > 0 {
			height = min(height, last.ClearRadius)
		}
		if float64(s.Distance)+sag(s.Radius, height) <= sag(last.Radius, height) {
			return nil, fmt.Errorf("render: lens surfaces cross at %d", i)
		}
		last = s
		a += u * float64(s.Distance)
		b += w * float64(s.Distance)
		next := float64(s.Index)
		power := 0.
		if s.Radius != 0 {
			power = (next - index) / float64(s.Radius)
		}
		u, w = (index*u-a*power)/next, (index*w-b*power)/next
		index = next
		z += s.Distance
		k := 5 * (i + 1)
		put(k, z)
		put(k+1, s.Radius)
		put(k+2, s.ClearRadius)
		put(k+3, s.Index)
		if s.Abbe != 0 {
			put(k+4, (s.Index-1)/s.Abbe)
		}
	}
	distance := float64(focus)
	gap := float32(-(b + w*distance) / (a + u*distance))
	gate := float32(distance / (a + u*distance))
	radius := float32(-1 / (2 * u * float64(stop)))
	if !finite(gap, gate, radius) || gap <= 0 || gate >= 0 || radius <= 0 {
		return nil, fmt.Errorf("render: lens cannot focus at %g metres", v.Lens.FocusDistance)
	}
	putU32(table, uint32(len(c.Lens)))
	put(1, gap)
	put(2, gate)
	put(3, radius)
	put(4, z)
	return table, nil
}
