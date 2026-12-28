package render

import (
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// DeepSample stores a point (Z == ZBack) or an absorbing interval in
// camera-space metres. Color is premultiplied and scene-linear, conditional
// on reaching this depth. Composite front to back with the over operator.
type DeepSample struct {
	Z, ZBack, Alpha float32
	Color           mgl32.Vec3
}

// Input energy and removed coverage are absolute fractions of the pixel.
// Retain the opacity along the original ray to split overlapping intervals.
type deepPart struct {
	DeepSample
	optical float64
}
type deepScratch struct {
	parts []deepPart
	edges []float32
	sums  [][4]float64
}

func (s *deepScratch) add(p DeepSample, weight, through float32) {
	if p.Alpha == 0 && p.Color == (mgl32.Vec3{}) {
		return
	}
	var optical float64
	if p.ZBack > p.Z && through > 0 && p.Alpha > 0 {
		optical = math.Log1p(-min(float64(p.Alpha)/float64(through), 1-1e-12))
	}
	p.Color = p.Color.Mul(weight)
	p.Alpha *= weight
	s.parts = append(s.parts, deepPart{p, optical})
	s.edges = append(s.edges, p.Z, p.ZBack)
}

// Insert every surface and interval boundary before merging. Applying
// the Beer law within each interval keeps the original path's energy
// when another ray crosses a card partway through the smoke.
func (s *deepScratch) resolve() []DeepSample {
	slices.Sort(s.edges)
	edges := slices.Compact(s.edges)
	n := 2 * len(edges)
	if cap(s.sums) < n {
		s.sums = make([][4]float64, n)
	} else {
		s.sums = s.sums[:n]
		clear(s.sums)
	}
	for _, p := range s.parts {
		i, _ := slices.BinarySearch(edges, p.Z)
		end, _ := slices.BinarySearch(edges, p.ZBack)
		previous := 0.0
		for {
			j := 2 * i
			f := 1.0
			if end > i {
				j++
				if i+1 < end {
					f = float64(edges[i+1]-p.Z) / float64(p.ZBack-p.Z)
					if p.optical != 0 {
						f = math.Expm1(f*p.optical) / math.Expm1(p.optical)
					}
				}
			}
			for k, v := range p.Color {
				s.sums[j][k] += float64(v) * (f - previous)
			}
			s.sums[j][3] += float64(p.Alpha) * (f - previous)
			i++
			if i >= end {
				break
			}
			previous = f
		}
	}
	out := make([]DeepSample, 0, len(edges))
	left := 1.0
	for j, c := range s.sums {
		if c == [4]float64{} {
			continue
		}
		if left <= 0 {
			break
		}
		a := min(c[3], left)
		v := DeepSample{Z: edges[j/2], ZBack: edges[(j+1)/2], Alpha: float32(a / left)}
		for k := range v.Color {
			v.Color[k] = float32(c[k] / left)
		}
		out = append(out, v)
		left -= a
	}
	s.parts = s.parts[:0]
	s.edges = s.edges[:0]
	return out
}

// BlendDeep combines shutter samples, weighting light and coverage
// before compositing. The two exposures can have unrelated depth edges.
func BlendDeep(a, b []DeepSample, weight float32) []DeepSample {
	var s deepScratch
	for i, stack := range [][]DeepSample{a, b} {
		scale := 1 - weight
		if i == 1 {
			scale = weight
		}
		if scale == 0 {
			continue
		}
		left := float32(1)
		for _, p := range stack {
			s.add(p, scale*left, 1)
			left *= 1 - p.Alpha
		}
	}
	return s.resolve()
}

func (s *deepScratch) read(c ReferenceSettings, pixel, base int, word func(int) uint32, scalar func(int) float32, triple func(int) mgl32.Vec3) ([]DeepSample, error) {
	n := word(base)
	if n > uint32(c.DeepSamples) {
		return nil, fmt.Errorf("render: pixel %d needs %d deep records, limit %d", pixel, n, c.DeepSamples)
	}
	if n < uint32(c.Samples) {
		return nil, fmt.Errorf("render: incomplete deep pixel %d", pixel)
	}
	left := float32(1)
	for j := range int(n) {
		k := base + 1 + 6*j
		p := DeepSample{Z: scalar(k), ZBack: scalar(k + 1), Alpha: scalar(k + 2), Color: triple(k + 3)}
		if !(p.Z >= 0 && p.ZBack >= p.Z && p.Alpha >= 0 && p.Alpha <= 1) || !finite(p.Color[:]...) {
			return nil, fmt.Errorf("render: invalid deep sample at pixel %d", pixel)
		}
		s.add(p, 1/float32(c.Samples), left)
		left -= p.Alpha
		// A point ends its path, unless it is the glow of glass that the
		// path goes on through. Smoke can leave nothing for the last point.
		if p.Z == p.ZBack && (p.Alpha > 0 || left < 1e-5) {
			left = 1
		}
	}
	return s.resolve(), nil
}
