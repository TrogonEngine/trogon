package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func relitSplat(t *testing.T, p *gfx.FramePacket) {
	t.Helper()
	mat := &gfx.GaussianMaterial{Normal: mgl32.Vec3{0, .8, .6}, Diffuse: mgl32.Vec3{.5, .5, .5}, Roughness: 1}
	if err := AppendGaussians(p, []Gaussian{{Position: mgl32.Vec3{0, 0, -3}, Scale: mgl32.Vec3{.3, .3, .3}, Color: mgl32.Vec4{1, 1, 1, 1}, Material: mat}}); err != nil {
		t.Fatal(err)
	}
}

func splatLamp() gfx.Light {
	return gfx.Light{Type: gfx.LightSpot, Position: mgl32.Vec3{0, 6, -3}, Direction: mgl32.Vec3{0, -1, 0}, Outer: .3,
		Color: mgl32.Vec3{1, 1, 1}, Intensity: 100, Range: 20, Shadows: true}
}

// A relightable splat is dark under a board outside the view, and bright
// again once the board, the only mesh of the scene, is gone.
func TestSplatShadow(t *testing.T) {
	for _, tc := range []struct {
		name string
		sun  bool
		cfg  Config
	}{{"lamp", false, Config{}}, {"paged lamp", false, Config{VirtualShadows: true}},
		{"sun", true, Config{}}, {"paged sun", true, Config{VirtualShadows: true, VirtualSunShadows: true}}} {
		t.Run(tc.name, func(t *testing.T) {
			tc.cfg.AntiAliasing, tc.cfg.DisableRayTracing, tc.cfg.NoBackgroundPrewarm = AAOff, true, true
			s := newIndirectStage(t, 128, 128, tc.cfg)
			p := s.p
			p.Environment.Intensity = .00001
			relitSplat(t, p)
			if tc.sun {
				p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}
			} else {
				p.Lights = []gfx.Light{splatLamp()}
			}
			look := func() float32 { return around(s.settle(3), 64*128+64, 128, 1)[0] }
			lit := look()
			s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, 4, -3}, mgl32.Vec3{1, .1, 1})
			dark := look()
			p.Instances = nil
			if again := look(); lit < .1 || dark > .05*lit || abs32(again-lit) > .01*lit {
				t.Errorf("lit %.3f, under the board %.3f, without it %.3f", lit, dark, again)
			}
		})
	}
}

func TestShadowMapsWithoutMeshes(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{Cascades: 2})
	defer closeAll(t, r, d)
	p := shadowScene(t, r, 1)
	relitSplat(t, p)
	draw := func(want int) {
		t.Helper()
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		passes := 0
		for _, pass := range d.LastSubmit().Passes {
			if pass.Depth.Target == r.shared.shadowMap {
				passes++
			}
		}
		if passes != want {
			t.Fatalf("%d shadow passes, want %d", passes, want)
		}
	}
	draw(3)
	p.Instances = nil
	draw(3) // clears what the mesh left there
	draw(0)
}
