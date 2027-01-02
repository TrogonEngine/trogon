package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func pathDisc() *gfx.MeshData {
	const segments = 128
	m := &gfx.MeshData{Vertices: []float32{0, 0, 0, 0, 0, 1}}
	for i := range uint32(segments) {
		phi := float64(i) * 2 * math.Pi / segments
		m.Vertices = append(m.Vertices, float32(math.Cos(phi)), float32(math.Sin(phi)), 0, 0, 0, 1)
		m.Indices = append(m.Indices, 0, i+1, (i+1)%segments+1)
	}
	return m
}

// A disc in front of a mirror and a matte wall. The reflection is
// smaller and nearer the image centre than the direct view.
func TestPathVisibleLights(t *testing.T) {
	const w = 96
	const radius = .39
	const radiance = 6
	s := causticStage(t, w, w, Config{})
	p := s.p
	p.Views[0].Proj = gfx.PerspectiveReverseZ(1.25, 1, .05)
	mirror := matte(1)
	mirror.Roughness, mirror.Metallic = .045, 1
	s.put(shapes.CubeMesh(), mirror, mgl32.Vec3{0, 0, -4.1}, mgl32.Vec3{4, 4, .1})
	lamp := gfx.Light{Type: gfx.LightDisc, Width: 2 * radius, Direction: mgl32.Vec3{0, 0, 1}, Position: mgl32.Vec3{.95, 0, -2}, TwoSided: true, Range: 100, Color: mgl32.Vec3{1, .5, .25}, Intensity: radiance * radius * radius, Shadows: true}
	p.Lights = []gfx.Light{lamp}
	p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, VisibleLights: true, NoFilter: true, Bounces: 1, History: 512}
	trace := func(frames int) []mgl32.Vec3 {
		p.Views[0].Lens.Cut = true
		s.traced(gfx.TracedFull, 1)
		p.Views[0].Lens.Cut = false
		return s.settle(frames)
	}
	measure := func(img []mgl32.Vec3) (values [3]float64) {
		for i, c := range img {
			x, y := i%w, i/w
			switch {
			case x >= 66:
				values[0] += float64(c[0])
			case x >= 51 && x < 66 && y >= 39 && y < 57:
				values[1] += float64(c[0])
			case x >= 27 && x <= 45 && y >= 36 && y < 60:
				values[2] += float64(c[0])
			}
		}
		return
	}
	visible := measure(trace(96))
	ref := measure(beauty(t, s, ReferenceSettings{Samples: 128, Bounces: 2, VisibleLights: true}))
	wall := s.surface(matte(.9))
	metal := p.Instances[0].Material
	p.Instances[0].Material = wall
	visible[2] = measure(trace(96))[2]
	ref[2] = measure(beauty(t, s, ReferenceSettings{Samples: 128, Bounces: 2, VisibleLights: true}))[2]
	p.Environment.LightTracing.VisibleLights = false
	regular := measure(trace(96))[2]
	p.Lights = nil
	glow := matte(0)
	glow.Emissive = lamp.Color.Mul(radiance)
	s.put(pathDisc(), glow, lamp.Position, mgl32.Vec3{radius, radius, 1})
	reference := measure(beauty(t, s, ReferenceSettings{Samples: 512, Bounces: 2}))
	p.Instances[0].Material = metal
	reflected := measure(beauty(t, s, ReferenceSettings{Samples: 256, Bounces: 2}))
	reference[0], reference[1] = reflected[0], reflected[1]
	t.Logf("camera / mirror / diffuse sums: traced %v, reference analytic %v, emissive mesh %v, hidden lamp diffuse %.4f", visible, ref, reference, regular)
	for j, limit := range []float64{.025, .09, .15} {
		if !(reference[j] > 1 && math.Abs(visible[j]/reference[j]-1) < limit) {
			t.Error("incorrect energy", j)
		}
		if !(math.Abs(ref[j]/reference[j]-1) < limit) {
			t.Error("reference lamp", j)
		}
	}
	if !(math.Abs(visible[2]/regular-1) < .06) {
		t.Error("area illumination changed with visibility")
	}
	// The back of a one-sided lamp is invisible. A closer opaque blocker
	// covers the lamp, including when there is no glass in the view.
	p.Instances = p.Instances[:1]
	p.Instances[0].Material = wall
	lamp.TwoSided = false
	lamp.Direction[2] = -1
	p.Lights = []gfx.Light{lamp}
	p.Environment.LightTracing.VisibleLights = true
	if v := trace(2)[w*48+80]; v[0] > 1 {
		t.Error("back face visible", v)
	}
	p.Lights[0].Direction[2] = 1
	for _, kind := range []gfx.LightType{gfx.LightRect, gfx.LightTube} {
		p.Lights[0].Type = kind
		p.Lights[0].Height = .24
		if v := trace(2)[w*48+80]; !(v[0] > 1) {
			t.Error("missing area shape", kind, v)
		}
	}
	s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{.475, 0, -1}, mgl32.Vec3{.2, .2, .01})
	if v := trace(2)[w*48+80]; v[0] > .1 {
		t.Error("lamp appeared through a wall", v)
	}
}
