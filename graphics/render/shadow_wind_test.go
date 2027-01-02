package render

import (
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// The GPU tests the boxes of a distant mover in the frame in which a page
// waits for its turn to follow the wind. The page must still get its turn.
func TestVulkanWindShadowAfterMove(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("set GOD3_GFX_BACKEND=vulkan")
	}
	const period = 4
	deferred := 0
	for phase := range period {
		s := newStage(t, 128, 128, Config{VirtualShadows: true, WindShadowFrames: period, GPUShadowCulling: true, GPUShadowInvalidation: true,
			AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
		p := s.p
		p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 5, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
		mesh := s.mesh(shapes.CubeMesh())
		desc := defaultMaterialDesc()
		desc.Wind = gfx.WindBend{Sway: .3, Bend: .6}
		mat, err := s.r.CreateMaterial(&desc)
		if err != nil {
			t.Fatal(err)
		}
		white := mgl32.Vec4{1, 1, 1, 1}
		p.Instances = []gfx.Instance{
			{Mesh: mesh, Color: white, Transform: mgl32.Translate3D(0, -.1, 0).Mul4(mgl32.Scale3D(25, .1, 25))},
			{Mesh: mesh, Material: mat, Color: white, Transform: mgl32.Translate3D(-.3, 6, 0).Mul4(mgl32.Scale3D(.3, .3, .3))},
			{Mesh: mesh, Color: white, Transform: mgl32.Translate3D(20, 1, 0)},
		}
		p.Lights = []gfx.Light{{Type: gfx.LightSpot, Position: mgl32.Vec3{0, 9, 0}, Direction: mgl32.Vec3{0, -1, 0}, Outer: .3,
			Color: white.Vec3(), Intensity: 30, Range: 20, Shadows: true, Radius: -1}}
		p.Environment.Wind.Velocity = mgl32.Vec2{10, 0}
		draw := func() []byte {
			p.Frame++
			return s.draw().Pix
		}
		for range 5 + phase {
			draw()
		}
		p.Environment.Wind.Velocity, p.Environment.Wind.Seconds = mgl32.Vec2{-10, 0}, 2
		p.Instances[2].Transform[12]++
		draw()
		if s.r.GPUShadowStats().ConditionalPages != 0 {
			deferred++
		}
		var last []byte
		for range 2 * period {
			last = draw()
		}
		s.r.cfg.NoShadowCache = true
		differ := 0
		for i, x := range draw() {
			if d := int(x) - int(last[i]); d > 8 || d < -8 {
				differ++
			}
		}
		if differ != 0 {
			t.Errorf("phase %d: %d bytes differ from a full redraw", phase, differ)
		}
	}
	if deferred == 0 {
		t.Fatal("no page went through the GPU test")
	}
}
