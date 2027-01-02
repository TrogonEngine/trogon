package render

import (
	"bytes"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A non-aligned viewport and an odd mirror size exercise the edge workgroups
// and the guard band. Clear all tiles between two views of the water.
func TestVulkanOceanTileParity(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 321, 183, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	o, err := s.r.NewOcean(OceanConfig{ReflectionSize: 1025, Radius: 80, Grid: 96, Amplitude: .05})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	p := s.p
	cube := gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{4, 0, 0, 1}),
		Color: mgl32.Vec4{1, 1, 1, 1}, ReflectInWater: true}
	for _, x := range []float32{-3, 0, 3} {
		cube.Transform = mgl32.Translate3D(x, 1, -6).Mul4(mgl32.Scale3D(.67, 1, .67))
		p.Instances = append(p.Instances, cube)
	}
	if err := o.Append(p, OceanFrame{}); err != nil {
		t.Fatal(err)
	}
	for i, target := range []mgl32.Vec3{{0, 0, -6}, {0, 30, -1}, {2, .15, -5}} {
		p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1.35, 0}, target, mgl32.Vec3{0, 1, 0})
		tiled := s.draw()
		mask := &s.r.views[0].mirrorVisibility
		if mask.group == 0 || mask.failed {
			t.Fatal("missing reflection tile mask")
		}
		mask.failed = true // exercise the direct fallback with the same raster state
		full := s.draw()
		mask.failed = false
		if !bytes.Equal(tiled.Pix, full.Pix) {
			t.Fatalf("tiled and full reflection differ for view %d", i)
		}
		if i == 0 {
			p.Instances[1].ReflectInWater = false
			packed := s.draw()
			if len(s.r.casters.data) < 2*instanceStride {
				t.Fatal("missing separated reflection runs")
			}
			s.r.casters.unavailable = true
			direct := s.draw()
			s.r.casters.unavailable = false
			if !bytes.Equal(packed.Pix, direct.Pix) {
				t.Fatal("packed reflection differs from separate draws")
			}
			if bytes.Equal(tiled.Pix, packed.Pix) {
				t.Fatal("no reflection on visible water")
			}
			p.Instances[1].ReflectInWater = true
		}
	}
}
