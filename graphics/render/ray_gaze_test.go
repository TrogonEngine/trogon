package render

import (
	"os"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestVulkanGazeRays(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s := newIndirectStage(t, 160, 120, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, GazeRays: true})
	cube := s.mesh(shapes.CubeMesh())
	p := s.p
	white := mgl32.Vec4{1, 1, 1, 1}
	p.Instances = []gfx.Instance{
		{Mesh: cube, Color: white, Transform: mgl32.Translate3D(0, 0, -5).Mul4(mgl32.Scale3D(20, 20, .1))},
		{Mesh: cube, Color: white, Transform: mgl32.Translate3D(0, -1.6, 0).Mul4(mgl32.Scale3D(20, .1, 20))},
	}
	p.Environment.RayTracing = true
	p.Environment.Sky = weather.Sky{Zenith: white.Vec3(), Horizon: white.Vec3(), Ground: white.Vec3()}
	full := s.settle(4)
	for _, x := range []float32{.2, .8, .5} {
		p.Views[0].Foveation = gfx.Foveation{Center: mgl32.Vec2{x, .65}, Radius: .2, Transition: .25}
		reduced := s.settle(1)
		inner, outer := 0, 0
		for j, px := range reduced {
			dx, dy := float32(j%s.w)-160*x, float32(j/s.w)-78
			if px != full[j] {
				if dx*dx+dy*dy <= 16*16 {
					inner++
				} else {
					outer++
				}
			}
		}
		t.Log("gaze", x, "changed central", inner, "peripheral", outer)
		repeat := s.settle(1)
		if !slices.Equal(reduced, repeat) {
			t.Fatal("stationary gaze flicker")
		}
		if inner != 0 || outer < 100 {
			t.Fatal("gaze budget")
		}
	}
	p.Views[0].Foveation = gfx.Foveation{}
	if !slices.Equal(full, s.settle(1)) {
		t.Fatal("tracking loss did not restore uniform shading")
	}
}
