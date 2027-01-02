package render

import (
	"image"
	"math"
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/virtualtexture"
)

func TestVulkanTileFeedback(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s := newStage(t, 128, 128, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	if err := s.r.RegisterVirtualTextures(); err != nil {
		t.Fatal(err)
	}
	c, err := virtualtexture.New(virtualtexture.Config{Tile: 16, Pages: 8, Side: 4, Read: func(_ virtualtexture.Page, dst *image.NRGBA) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Bind(s.r)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	f, err := s.r.NewTileFeedback(b.Material(), 8)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s.p.Views[0].View = mgl32.Ident4()
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(math.Pi/2, 1, .1)
	white := mgl32.Vec4{1, 1, 1, 1}
	mesh := virtualPlane(1, 0)
	mesh.Morphs = []gfx.MorphTarget{{Vertices: []uint32{0, 1, 2, 3}, Position: [][3]float32{{3, 0, 0}, {3, 0, 0}, {3, 0, 0}, {3, 0, 0}}}}
	plane := gfx.Instance{Mesh: s.mesh(mesh), Material: b.Material(), Transform: mgl32.Ident4(), Color: white}
	mask := gfx.Instance{Mesh: s.mesh(virtualPlane(1, 0)), Material: s.unlit(white), Color: white, Transform: mgl32.Translate3D(-1, 0, 1).Mul4(mgl32.Scale3D(1.0/3, 1, 1))}
	sample := func(first, count, mip int) {
		t.Helper()
		s.p.Frame++
		s.finish()
		until := time.Now().Add(4 * time.Second)
		for time.Now().Before(until) {
			pages, fresh, err := f.Poll(nil)
			if err != nil {
				t.Fatal(err)
			}
			if !fresh {
				time.Sleep(time.Millisecond)
				continue
			}
			t.Log("visible", pages)
			if len(pages) != count {
				t.Fatal("wrong page count")
			}
			for i, p := range pages {
				if p.Mip != mip || p.X != first+i || p.Y != 0 {
					t.Fatal("wrong tile", p)
				}
			}
			return
		}
		t.Fatal("no feedback")
	}
	s.p.Instances = []gfx.Instance{plane}
	sample(0, 8, 0)
	s.p.Instances = append(s.p.Instances, mask)
	sample(4, 4, 0)
	s.p.Instances[0].Morphs = s.p.AddMorphs([]float32{1})
	sample(0, 4, 0)
	s.p.Instances[1].Transform = mgl32.Translate3D(0, 0, 1)
	sample(0, 0, 0)
	plane.Mesh = s.mesh(virtualPlane(2.1, 0))
	s.p.Instances = []gfx.Instance{plane}
	sample(0, 4, 1)
}
