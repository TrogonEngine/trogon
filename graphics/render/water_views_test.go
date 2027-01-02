package render

import (
	"bytes"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestWaterViews(t *testing.T) {
	f := OceanFrame{Channel: []WaterNode{{mgl32.Vec2{-2, 0}, 1, 2}, {mgl32.Vec2{2, 0}, 1, 0}}, Bed: func(x, z float32) float32 {
		if z > 4 {
			return 5
		}
		return -3
	}}
	p := gfx.FramePacket{Views: []gfx.View{{View: mgl32.Translate3D(2, -1, 0)}, {View: mgl32.Translate3D(-2, 1, 0)}, {View: mgl32.Translate3D(0, 1, -6)}}}
	f.Immerse(&p, mgl32.Vec3{-2, 1, 0})
	if p.Views[0].Water.Level != 2 || p.Views[1].Water.Level != 0 || p.Views[0].Water.Submerged != 1 || p.Views[1].Water.Submerged != 1 || p.Views[2].Water.Submerged != 0 {
		t.Fatal("water profiles", p.Views)
	}
}

func TestVulkanWaterViews(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const w, h = 64, 40
	s := newStage(t, w, h, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	p := s.p
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Ambient: .2}
	panel := matte(.7)
	panel.Emissive = mgl32.Vec3{.5, .25, .1}
	s.put(shapes.CubeMesh(), panel, mgl32.Vec3{0, 0, -9}, mgl32.Vec3{12, 10, .2})
	o, err := s.r.NewOcean(OceanConfig{Grid: 32, CellSize: .5})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	f := OceanFrame{Seconds: 2}
	if err = o.Append(p, f); err != nil {
		t.Fatal(err)
	}
	v := p.Views[0]
	eyes := [2]mgl32.Vec3{{0, 1, 0}, {0, -1, 0}}
	render := func(views ...int) [][]byte {
		p.Frame++
		p.Views = nil
		for _, j := range views {
			q := v
			q.View = mgl32.Translate3D(0, -eyes[j][1], 0)
			p.Views = append(p.Views, q)
		}
		o.Immerse(p, f, eyes[views[0]])
		for i, j := range views {
			if p.Views[i].Water.Apply(p.Environment.Climate).Submerged != float32(j) {
				t.Fatal("wrong waterline", j, p.Views[i].Water)
			}
		}
		s.finish()
		result := make([][]byte, len(views))
		for i := range views {
			result[i] = make([]byte, w*h*4)
			if err := s.r.ReadView(i, result[i]); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	expected := [2][]byte{render(0)[0], render(1)[0]}
	if bytes.Equal(expected[0], expected[1]) {
		t.Fatal("underwater view unchanged")
	}
	for _, order := range [][2]int{{0, 1}, {1, 0}} {
		result := render(order[:]...)
		for i, j := range order {
			if !bytes.Equal(result[i], expected[j]) {
				t.Fatalf("view %d changed in order %v", j, order)
			}
		}
	}
	index := (w*h/2 + w/2) * 4
	t.Logf("centre pixels above %v below %v", expected[0][index:index+3], expected[1][index:index+3])
}

func TestPartialImmersion(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const w, h = 96, 64
	s := newStage(t, w, h, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	p := s.p
	p.Views[0].Clear = gfx.Color{R: .65, G: .39, B: .16, A: 1}
	panel := matte(0)
	panel.Emissive = mgl32.Vec3{.8, .3, .1}
	s.put(shapes.CubeMesh(), panel, mgl32.Vec3{-3, 0, -6}, mgl32.Vec3{3, 6, .1})
	// Sample a known inclined crest, leaving the right half as sky.
	surface := func(x, z float32) float32 { return .19*x - 1.2*z*z }
	OceanFrame{}.immerse(p, mgl32.Vec3{}, surface)
	partial := s.draw()
	p.Environment.Climate.Submerged = 0
	air := s.draw()
	p.Environment.Climate.Submerged = 1
	water := s.draw()
	var dry, wet, changed [2]int
	for y := range h {
		for x := range w {
			side := x / (w / 2)
			d := mgl32.Vec3{(2*(float32(x)+.5)/w - 1) / p.Views[0].Proj[0], (1 - 2*(float32(y)+.5)/h) / p.Views[0].Proj[5], -1}.Normalize().Mul(.1)
			diff := surface(d[0], d[2]) - d[1]
			if diff < -.0012 {
				dry[side]++
				if partial.NRGBAAt(x, y) != air.NRGBAAt(x, y) {
					t.Fatal("tinted air", x, y, diff)
				}
			} else if diff > .0012 {
				wet[side]++
				if partial.NRGBAAt(x, y) != water.NRGBAAt(x, y) {
					t.Fatal("wrong underwater colour", x, y, diff)
				}
				if water.NRGBAAt(x, y) != air.NRGBAAt(x, y) {
					changed[side]++
				}
			}
		}
	}
	t.Logf("wall/sky dry %v wet %v underwater differences %v", dry, wet, changed)
	for j := range 2 {
		if min(dry[j], wet[j], changed[j]) < 500 {
			t.Fatal("missing waterline")
		}
	}
}
