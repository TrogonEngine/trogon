package render

import (
	"bytes"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestVulkanTransientTargets(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	var reference []byte
	for _, reuse := range []bool{false, true} {
		s := newStage(t, 256, 128, Config{ReuseTransientTargets: reuse, AntiAliasing: AAOff, NoBackgroundPrewarm: true, DisableRayTracing: true})
		s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{4, 1, .5, 1}), Transform: mgl32.Translate3D(0, 0, -5), Color: mgl32.Vec4{1, 1, 1, 1}}}
		var pixels []byte
		for j, dim := range [][2]int{{256, 128}, {256, 128}, {512, 288}, {257, 129}, {128, 96}, {256, 128}} {
			s.w, s.h = dim[0], dim[1]
			v := &s.p.Views[0]
			v.Width, v.Height = uint32(s.w), uint32(s.h)
			v.Lens = gfx.Lens{FStop: 1, FocusDistance: 1, Cut: j == 2}
			s.p.Environment.NoBloom = j == 1
			p := s.draw()
			if p.NRGBAAt(s.w/2, s.h/2).R < 150 {
				t.Fatal("empty scene")
			}
			pixels = append(pixels, p.Pix...)
			view := &s.r.views[0]
			if view.lens.blur == 0 || (view.lens.blur == view.bloom[0]) != reuse {
				t.Fatal("ownership", j, view.lens.blur, view.bloom[0])
			}
			if reuse && j == 0 {
				t.Log("saved bytes", s.r.dev.Bytes(view.bloom[0].Resource()))
			}
		}
		if !reuse {
			reference = pixels
		} else if !bytes.Equal(reference, pixels) {
			t.Fatal("reusing post targets changed the image")
		}
	}
}
