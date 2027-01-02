package render

import (
	"image"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestDrySurfacePixels(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 64, 64, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, DisableRayTracing: true})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Ambient: .1}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 3, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	id := s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{.35, .2, .04, 1}, Roughness: .87})
	s.p.Instances = []gfx.Instance{{
		Mesh: s.mesh(shapes.CubeMesh()), Material: id,
		Transform: mgl32.Scale3D(2, .1, 2), Color: mgl32.Vec4{1, 1, 1, 1},
	}}

	// Keep the batch unchanged so only the weather can trigger a switch.
	draw := func(snow float32) *image.NRGBA {
		s.p.Frame++
		s.p.Environment.Climate = weather.Climate{Snow: snow, Seconds: 2}
		return s.draw()
	}
	s.r.drySurfaces = true
	dry := draw(0)
	key := s.r.sceneKey(s.r.mustMaterial(id).lit, true)
	key.Lighting = dryLighting
	if _, st := s.r.cache.state(key); st != pipeReady {
		t.Fatalf("dry pipeline state = %v, want ready", st)
	}
	snow := draw(1)
	if snow.NRGBAAt(32, 32).B <= dry.NRGBAAt(32, 32).B {
		t.Fatal("snow did not brighten the surface")
	}
	clear := draw(0)

	s.r.drySurfaces = false
	for i, got := range []*image.NRGBA{dry, snow, clear} {
		want := draw([]float32{0, 1, 0}[i])
		for j, x := range got.Pix {
			if delta := int(x) - int(want.Pix[j]); delta < -1 || delta > 1 {
				t.Fatalf("frame %d channel %d: %d vs %d", i, j, x, want.Pix[j])
			}
		}
	}
}
