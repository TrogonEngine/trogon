package render

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// LensSurface is one interface from sensor towards scene. Distance is
// from the previous vertex (the aperture stop for the first surface).
// Positive radius puts the sphere centre towards the scene. Zero is
// plane. All lengths are millimetres. Index and Abbe describe the
// material immediately after the interface. Use 1 for the final air.
type LensSurface struct {
	Distance, Radius, ClearRadius float32
	Index, Abbe                   float32
	// Conic is the conic constant K. Aspheric adds the coefficients
	// of r^4, r^6 and r^8 to the conic sag, with r and sag in mm.
	Conic    float32
	Aspheric [3]float32
	// Coating models a lossless dielectric film on this interface.
	Coating LensCoating
}

type LensCoating struct {
	Index, ThicknessNM float32
}

// LensGhost names the first and second reflecting surfaces, indexed
// from zero at the sensor end. First must be greater than Second.
type LensGhost struct{ First, Second int }

// Doublet is a roughly 50 mm air-spaced pair of biconvex elements.
func Doublet() []LensSurface {
	return []LensSurface{
		{Distance: 3, Radius: 100, ClearRadius: 18, Index: 1.52, Abbe: 60},
		{Distance: 6, Radius: -100, ClearRadius: 18, Index: 1},
		{Distance: 3, Radius: 100, ClearRadius: 18, Index: 1.5, Abbe: 52},
		{Distance: 6, Radius: -100, ClearRadius: 18, Index: 1},
	}
}

func (c ReferenceSettings) weightedMattes() bool {
	return c.SamplePupil || c.Diaphragm > 0 || len(c.Ghosts) > 0 || c.AdaptiveWavelengths
}

const lensWords = 12 // per header and per surface, see reference_lens.wgsl

// sag returns the height above the vertex and twice its derivative
// with respect to squared radial distance.
func (s LensSurface) sag(q float64) (float64, float64) {
	var c float64
	if s.Radius != 0 {
		c = 1 / float64(s.Radius)
	}
	d := math.Sqrt(1 - (1+float64(s.Conic))*q*c*c)
	a, b, e := float64(s.Aspheric[0]), float64(s.Aspheric[1]), float64(s.Aspheric[2])
	return q * (c/(1+d) + q*(a+q*(b+q*e))), c/d + q*(4*a+q*(6*b+q*8*e))
}

// Solve the sensor-to-stop distance using the first-order ray transfer
// matrix. The view origin lies at the last vertex. Scale the film gate
// to keep the requested perspective at the paraxial focus distance.
func (c ReferenceSettings) lensTable(v gfx.View) ([]byte, error) {
	if len(c.Lens) == 0 {
		if c.SamplePupil || c.Diffraction || c.Diaphragm != 0 || len(c.Ghosts) != 0 || c.GhostOnly {
			return nil, fmt.Errorf("render: optical controls need a physical lens")
		}
		return nil, nil
	}
	stop, focus := v.Lens.FStop, v.Lens.FocusDistance*1000
	if c.ThinLens || len(c.Lens) < 2 || len(c.Lens) > 24 || !finite(stop, focus) || stop <= 0 || focus <= 0 || c.Lens[len(c.Lens)-1].Index != 1 {
		return nil, fmt.Errorf("render: physical lens needs 2–24 surfaces ending in air, positive f-stop and focus, and ThinLens off")
	}
	table := make([]byte, 4*lensWords*(1+len(c.Lens)))
	put := func(i int, v float32) { putU32(table[4*i:], math.Float32bits(v)) }
	a, b, u, w := 1., 0., 0., 1.
	index := 1.
	var z float32
	var last LensSurface
	var stopA, stopB float64
	if !finite(c.Diaphragm) || c.Diaphragm < 0 || !validIris(v.Optics.Iris) {
		return nil, fmt.Errorf("render: invalid lens stop")
	}
	if c.GhostOnly && len(c.Ghosts) == 0 || len(c.Ghosts) > len(c.Lens)*(len(c.Lens)-1)/2 {
		return nil, fmt.Errorf("render: invalid lens ghost count")
	}
	seen := make(map[LensGhost]bool)
	for i, pair := range c.Ghosts {
		if pair.First >= len(c.Lens) || pair.Second < 0 || pair.Second >= pair.First || seen[pair] {
			return nil, fmt.Errorf("render: invalid lens ghost %d", i)
		}
		seen[pair] = true
		table = binary.LittleEndian.AppendUint32(table, uint32(pair.First<<8|pair.Second))
	}
	for i, s := range c.Lens {
		if !finite(s.Distance, s.Radius, s.ClearRadius, s.Index, s.Abbe) || s.Distance <= 0 || s.Distance > 2000 || s.ClearRadius <= 0 || s.ClearRadius > 500 || !finite(s.Conic, s.Aspheric[0], s.Aspheric[1], s.Aspheric[2]) || s.Index < 1 || s.Index > 3 || s.Abbe != 0 && (s.Abbe < 1 || s.Abbe > 200 || s.Index == 1) {
			return nil, fmt.Errorf("render: invalid lens surface %d", i)
		}
		coat := s.Coating
		if coat != (LensCoating{}) && (!finite(coat.Index, coat.ThicknessNM) || coat.Index < 1 || coat.Index > 4 || coat.ThicknessNM <= 0 || coat.ThicknessNM > 10000) {
			return nil, fmt.Errorf("render: invalid coating at surface %d", i)
		}
		height := s.ClearRadius
		if i > 0 {
			height = min(height, last.ClearRadius)
		}
		// An asphere can turn inside the clear aperture. Check the full
		// profile as well as its rim and the last surface's rim.
		for j := 0; j <= 128; j++ {
			h := float64(s.ClearRadius) * float64(j) / 128
			sag, d := s.sag(h * h)
			if !finite(float32(sag), float32(d)) || math.Abs(sag) > 2000 || math.Abs(d)*h > 1000 {
				return nil, fmt.Errorf("render: invalid sag at surface %d", i)
			}
			offset := float64(c.Diaphragm) - float64(z+s.Distance)
			if c.Diaphragm > 0 && offset*(offset-sag) <= 0 {
				return nil, fmt.Errorf("render: lens diaphragm intersects surface %d", i)
			}
			h = min(h, float64(height))
			here, _ := s.sag(h * h)
			prev, _ := last.sag(h * h)
			if float64(s.Distance)+here <= prev {
				return nil, fmt.Errorf("render: lens surfaces cross at %d", i)
			}
		}
		if c.Diaphragm > z && c.Diaphragm < z+s.Distance && i > 0 && index == 1 {
			delta := float64(c.Diaphragm - z)
			stopA, stopB = a+u*delta, b+w*delta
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
		k := lensWords * (i + 1)
		put(k+5, s.Conic)
		put(k+9, coat.Index)
		put(k+10, coat.ThicknessNM)
		for n, a := range s.Aspheric {
			put(k+6+n, a)
		}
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
	physical := float64(radius)
	if c.Diaphragm > 0 {
		physical *= math.Abs(stopA + stopB/float64(gap))
		if !finite(float32(physical)) || physical < 1e-6 {
			return nil, fmt.Errorf("render: diaphragm must lie in an air gap between elements")
		}
		put(6, c.Diaphragm)
		put(7, float32(physical))
	}
	putU32(table[32:], uint32(len(c.Ghosts)))
	if c.GhostOnly {
		putU32(table[36:], 1)
	}
	if c.SamplePupil {
		putU32(table[20:], uint32(len(table)/4))
		dist, err := c.pupilTable(v, float64(gap), float64(gate), float64(radius), physical)
		if err != nil {
			return nil, err
		}
		table = append(table, dist...)
	}
	if c.Diffraction {
		putU32(table[44:], uint32(len(table)/4))
		table = append(table, irisDistribution(v.Optics.Iris)...)
	}
	return table, nil
}
