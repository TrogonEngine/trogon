package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// A pane keeps its coverage shadow from a lamp when the sun has one
// cascade and the lamps' maps follow it.
func TestGlassLampShadowLow(t *testing.T) {
	s := newIndirectStage(t, 128, 128, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true, TransparentShadows: true, ResolutionScale: 1})
	s.looksDown(6)
	p := s.p
	p.Environment.Intensity = .00001
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{.0001, .0001, .0001}, Shadows: true}
	p.Lights = []gfx.Light{{Type: gfx.LightSpot, Position: mgl32.Vec3{-3, 3, 0}, Direction: mgl32.Vec3{1, -1, 0}, Outer: .5,
		Color: mgl32.Vec3{1, 1, 1}, Intensity: 50, Range: 20, Shadows: true}}
	s.put(plate(), matte(.8), mgl32.Vec3{}, mgl32.Vec3{8, 1, 8})
	s.put(plate(), gfx.MaterialParams{BaseColor: mgl32.Vec4{1, .1, .1, .9}, GlassIOR: 1, Thickness: .01}, mgl32.Vec3{-1.5, 1.5, 0}, mgl32.Vec3{1, 1, 1})
	both := p.Instances
	for _, preset := range []string{"High", "Low"} {
		if err := s.r.SetPreset(preset); err != nil {
			t.Fatal(err)
		}
		p.Instances = both[:1]
		s.finish()
		at := s.floorPixel(0, 0)
		clear := around(s.settle(3), at, 128, 2)[0]
		p.Instances = both
		s.finish()
		if behind := around(s.settle(3), at, 128, 2)[0]; clear < .1 || behind > .3*clear {
			t.Errorf("%s: floor %.4f, behind the pane %.4f", preset, clear, behind)
		}
	}
}
