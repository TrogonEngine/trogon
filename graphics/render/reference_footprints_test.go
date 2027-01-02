package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestPhotonFootprints(t *testing.T) {
	u, v := mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, 0, 1}
	var line, round photonMoments
	for i := range 48 {
		s, c := math.Sincos(2 * math.Pi * float64(i) / 48)
		line.add(float32(.6*s), float32(.6*s), 1)
		round.add(float32(c), float32(s), 1)
	}
	if axis, ratio := line.ellipse(u, v); ratio < 3 || mgl32.Abs(axis.Dot(u.Add(v))) > .0001 || mgl32.Abs(axis.LenSqr()+1-ratio*ratio) > .0001 {
		t.Fatal("line", axis, ratio)
	}
	if _, ratio := round.ellipse(u, v); ratio != 1 {
		t.Fatal("circle", ratio)
	}
	line.count = 3
	if _, ratio := line.ellipse(u, v); ratio != 1 {
		t.Fatal("isolated deposits", ratio)
	}
}

// Unit closed cylinder with its axis along Z. Smooth side normals and
// separate flat cap vertices prevent a bevel from distorting the line.
func cylinderLens() *gfx.MeshData {
	m := &gfx.MeshData{Label: "cylindrical lens"}
	vertex := func(p, n mgl32.Vec3) uint32 {
		i := uint32(len(m.Vertices) / gfx.MeshVertexFloats)
		m.Vertices = append(m.Vertices, p[0], p[1], p[2], n[0], n[1], n[2])
		return i
	}
	z := mgl32.Vec3{0, 0, 1}
	a, b := vertex(z.Mul(-1), z.Mul(-1)), vertex(z, z)
	const steps = 128
	for i := range steps + 1 {
		s, c := math.Sincos(float64(i%steps) * 2 * math.Pi / steps)
		n := mgl32.Vec3{float32(c), float32(s), 0}
		k := vertex(n.Sub(z), n)
		vertex(n.Add(z), n)
		vertex(n.Sub(z), z.Mul(-1))
		vertex(n.Add(z), z)
		if i > 0 {
			m.Indices = append(m.Indices, k-4, k, k+1, k-4, k+1, k-3, a, k+2, k-2, b, k-1, k+3)
		}
	}
	return m
}

func TestReferenceCausticFilament(t *testing.T) {
	s := causticStage(t, 192, 192, Config{HardwareRayQueries: true})
	s.looksDown(5)
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{6, .1, 6})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-.8, -.6, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1}
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.35, Optics: gfx.MaterialOptics{SolidGlass: true}}
	s.put(cylinderLens(), glass, mgl32.Vec3{.7, .52, 0}, mgl32.Vec3{.46, .46, .86})
	type profile struct{ energy, width, peak float64 }
	capture := func(photons uint32, radius float32, ellipse bool) profile {
		c := ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, ResetHistory: true, Seed: 53, Caustics: ReferenceCaustics{Photons: photons, Radius: radius, Elliptical: ellipse}}
		img := captureCaustics(t, s, c)
		columns := make([]float64, s.w)
		var f profile
		for i, p := range img.Pixels {
			flux := float64(p.Indirect[1])
			f.energy += flux
			if y := i/s.w - s.h/2; y >= -28 && y < 28 {
				columns[i%s.w] += flux
			}
		}
		for _, x := range columns {
			f.peak = max(f.peak, x)
		}
		// Linear interpolation of each half-maximum crossing.
		for i, x := range columns[:len(columns)-1] {
			low, high := min(x, columns[i+1]), max(x, columns[i+1])
			if low >= .5*f.peak {
				f.width++
			} else if high > .5*f.peak {
				f.width += (high - .5*f.peak) / (high - low)
			}
		}
		t.Logf("%d photons, radius %.3f, elliptical %t: half-maximum width %.3f px, peak %.3f, flux %.3f", photons, radius, ellipse, f.width, f.peak, f.energy)
		return f
	}
	dense := capture(1<<18, .035, false)
	round := capture(32768, .11, false)
	aligned := capture(32768, .11, true)
	if !(dense.energy > 0 && math.Abs(aligned.width-dense.width) < .8*math.Abs(round.width-dense.width) && math.Abs(aligned.energy/dense.energy-1) < .07 && math.Abs(aligned.energy/round.energy-1) < .04) {
		t.Error("filament width or flux")
	}
}
