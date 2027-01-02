package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestAerosolValley(t *testing.T) {
	s := airStage(t, 30)
	e := &s.p.Environment
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.08, 1.5, .1)
	sun := s.p.Sun
	s.p.Sun = gfx.DirectionalLight{}
	center := mgl32.Vec3{0, 400, 0}
	a := weather.Aerosol{Center: center, Radius: mgl32.Vec3{1200, 400, 1000}, Density: 200}
	wall := gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{1, 1, 1, 1}), Color: mgl32.Vec4{1, 1, 1, 1}}
	see := func(z float32) float32 {
		eye := center.Add(mgl32.Vec3{0, 0, z})
		s.look(eye, center)
		if len(s.p.Instances) > 0 {
			s.p.Instances[0].Transform = placed(center.Sub(mgl32.Vec3{0, 0, z}), mgl32.Vec3{2000, 2000, .1})
		}
		s.p.Frame++
		s.finish()
		return luminance(s.hdr()[32*96+48])
	}
	s.p.Instances = []gfx.Instance{wall}
	clear := see(3000)
	e.Aerosols[3] = a
	front, back := see(3000), see(-3000)
	want := float32(math.Exp(-.00444 * 200 * 16 / 15))
	if clear < .7 || mgl32.Abs(front/clear-want) > .035 || mgl32.Abs(front-back) > .01 {
		t.Errorf("transmission %.4f/%.4f expected %.4f, clear %.4f", front/clear, back/clear, want, clear)
	}
	last := front
	for i := 1; i <= 26; i++ {
		e.Aerosols[3].Center[0] = float32(i) * 50
		bright := see(3000)
		if bright+.002 < last || bright-last > .065 {
			t.Fatalf("discontinuity at %d: %.5f to %.5f", i, last, bright)
		}
		last = bright
	}
	if mgl32.Abs(last-clear) > .01 {
		t.Errorf("outside %.4f instead of %.4f", last, clear)
	}
	s.p.Instances = nil
	s.p.Sun = sun
	sky := see(3000)
	e.Aerosols[3] = a
	dust := see(3000)
	inside := see(10)
	e.Aerosols[3] = weather.Aerosol{}
	restored := see(3000)
	t.Logf("transmission front %.5f back %.5f analytic %.5f edge %.5f, sky clear %.4f dusty %.4f inside %.4f recovered %.4f", front/clear, back/clear, want, last/clear, sky, dust, inside, restored)
	if !(mgl32.Abs(dust-sky) > .005 && inside > 0 && mgl32.Abs(restored-sky) < .003) {
		t.Fatal("atmospheric field not tracked by sky")
	}
	e.Aerosols[0] = weather.Aerosol{Density: 1}
	if err := s.r.Render(s.p); err == nil {
		t.Error("accepted missing radii")
	}
}
