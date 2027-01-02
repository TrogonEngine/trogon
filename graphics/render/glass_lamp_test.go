package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A pane keeps its shadow from a lamp when the sun has one cascade and the
// lamps' maps follow it: a tinted one from a spot, which keeps the red
// light, and that of its coverage from a panel, which has no tiles.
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
	spot := p.Lights[0]
	panel := spot
	panel.Type, panel.Width, panel.Height = gfx.LightRect, .1, .1
	for _, preset := range []string{"High", "Low"} {
		if err := s.r.SetPreset(preset); err != nil {
			t.Fatal(err)
		}
		for _, l := range []gfx.Light{spot, panel} {
			p.Lights[0] = l
			p.Instances = both[:1]
			s.finish()
			at := s.floorPixel(0, 0)
			clear := around(s.settle(3), at, 128, 2)
			p.Instances = both
			s.finish()
			behind := around(s.settle(3), at, 128, 2)
			red := behind[0] / clear[0]
			if clear[1] < .1 || behind[1] > .3*clear[1] || (l.Type == gfx.LightSpot) != (red > .9) || l.Type != gfx.LightSpot && red > .3 {
				t.Errorf("%s, light %v: floor %.4v, behind the pane %.4v", preset, l.Type, clear, behind)
			}
		}
	}
}
