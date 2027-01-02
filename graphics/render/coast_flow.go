package render

import (
	"errors"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// HullSection is a submerged half ellipse at a signed distance along
// Forward. Supply increasing stations from stern to bow, in metres.
type HullSection struct{ Station, BeamRadius, Draft float32 }

// WaterHull moves at Velocity in packet XZ over one tick.
type WaterHull struct {
	Center, Forward, Velocity mgl32.Vec2
	Sections                  []HullSection
}

// GridEdge selects the outer row of columns held at a prescribed stage.
type GridEdge uint8

const (
	WestEdge GridEdge = iota
	EastEdge
	NorthEdge // minimum Z
	SouthEdge
)

// SeaBoundary supplies still tide or instantaneous swell heights in metres.
// Exchange accumulates net cubic metres entering through this edge.
type SeaBoundary struct {
	Edge       GridEdge
	Start, End float32
	Exchange   float64
}

// CoastForcing supplies boundary conditions for Catchment.StepCoast.
type CoastForcing struct {
	Hulls []WaterHull
	Sea   *SeaBoundary
}

func (c CoastForcing) validate(h *Catchment) error {
	if b := c.Sea; b != nil {
		if b.Edge > SouthEdge || !finite(b.Start, b.End) {
			return errors.New("render: invalid sea boundary")
		}
		for j := range h.n {
			bed := h.cells[b.index(j, h.n)].Bed
			if max(b.Start, b.End)-bed > 1e4 {
				return errors.New("render: boundary exceeds maximum water depth")
			}
		}
	}
	for _, a := range c.Hulls {
		if len(a.Sections) < 2 || !finite(a.Center[:]...) || !(a.Velocity.LenSqr() < 1e6 && math.Abs(float64(a.Forward.LenSqr()-1)) < 1e-4) {
			return errors.New("render: invalid water hull")
		}
		for i, s := range a.Sections {
			if !(s.BeamRadius >= 0 && s.BeamRadius < 1e4 && s.Draft >= 0 && s.Draft <= 1e3 && mgl32.Abs(s.Station) < 1e4 && (i == 0 || s.Station > a.Sections[i-1].Station)) {
				return errors.New("render: invalid submerged section")
			}
		}
	}
	return nil
}

func (h *Catchment) hulls(boats []WaterHull, elapsed float32) {
	for i := range h.cells {
		h.cells[i].Displaced = 0
	}
	for _, boat := range boats {
		center := boat.Center.Add(boat.Velocity.Mul(elapsed))
		along := boat.Forward
		across := mgl32.Vec2{-along[1], along[0]}
		sections := boat.Sections
		var radius float32
		for _, s := range sections {
			radius = max(radius, mgl32.Abs(s.Station)+s.BeamRadius)
		}
		extent := func(axis int) (int, int) {
			p := center[axis] - h.Min[axis]
			return int(max(0, (p-radius)/h.spacing)), int(min(float32(h.n-1), (p+radius)/h.spacing+1))
		}
		x0, x1 := extent(0)
		z0, z1 := extent(1)
		for z := z0; z <= z1; z++ {
			for x := x0; x <= x1; x++ {
				c := &h.cells[z*h.n+x]
				if c.Depth <= 0 {
					continue
				}
				p := h.Min.Add(mgl32.Vec2{float32(x) * h.spacing, float32(z) * h.spacing}).Sub(center)
				var displaced float32
				// Subcell quadrature keeps a fine bow moving smoothly across a face.
				for j := range 4 {
					for i := range 4 {
						v := p.Add(mgl32.Vec2{float32(i) - 1.5, float32(j) - 1.5}.Mul(h.spacing * .25))
						u := v.Dot(along)
						if u < sections[0].Station || u > sections[len(sections)-1].Station {
							continue
						}
						k := 1
						for u > sections[k].Station {
							k++
						}
						a, b := sections[k-1], sections[k]
						t := (u - a.Station) / (b.Station - a.Station)
						width := a.BeamRadius + t*(b.BeamRadius-a.BeamRadius)
						if side := v.Dot(across); mgl32.Abs(side) < width {
							q := side / width
							displaced += (a.Draft + t*(b.Draft-a.Draft)) * float32(math.Sqrt(float64(1-q*q))) / 16
						}
					}
				}
				// Elevate the hydraulic floor, never create or remove liquid.
				c.Displaced = max(c.Displaced, min(c.Depth, displaced))
			}
		}
	}
}

func (b *SeaBoundary) index(j, n int) int {
	switch b.Edge {
	case WestEdge:
		return j * n
	case EastEdge:
		return j*n + n - 1
	case NorthEdge:
		return j
	default:
		return n*(n-1) + j
	}
}

func (b *SeaBoundary) impose(h *Catchment, t float32) {
	stage := b.Start + (b.End-b.Start)*t
	if t >= 1 {
		stage = b.End
	}
	for j := range h.n {
		c := &h.cells[b.index(j, h.n)]
		depth := max(0, stage-c.floor())
		b.Exchange += (float64(depth) - float64(c.Depth)) * float64(h.spacing) * float64(h.spacing)
		if depth < c.Depth {
			c.Sediment *= depth / c.Depth
		}
		c.Depth = depth
		c.Wetness = max(c.Wetness, min(1, c.Depth*3000))
		if depth <= .002 {
			c.Foam = 0
		}
	}
}

// AtTide matches the open sea and channel mouth to the new level after
// stepping. Leave upstream nodes and the caller's channel untouched.
func (f OceanFrame) AtTide(b SeaBoundary) OceanFrame {
	f.Center[1] = b.End
	if len(f.Channel) > 0 {
		f.Channel = slices.Clone(f.Channel)
		f.Channel[len(f.Channel)-1].Level = b.End
	}
	return f
}
