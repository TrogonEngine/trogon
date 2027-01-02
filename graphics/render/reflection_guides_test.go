//go:build !nullbackend

package render

import (
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// The subject is entirely behind the camera. The reflecting plane at
// z=-2.9 forms a virtual image of its near face (z=2.8) at z=-8.6.
func movingReflection(t *testing.T, s *stage) {
	p := s.p
	p.Environment.RayTracing = true
	p.Environment.Intensity = .00001
	p.Elapsed = 1. / 60
	white := mgl32.Vec4{1, 1, 1, 1}
	cube := s.mesh(shapes.CubeMesh())
	makeBox := func(id uint64, metal float32, glow mgl32.Vec3, place mgl32.Mat4) gfx.Instance {
		mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Metallic: metal, Roughness: .04, Emissive: glow}})
		if err != nil {
			t.Fatal(err)
		}
		return gfx.Instance{MotionID: id, Mesh: cube, Material: mat, Color: white, Transform: place}
	}
	p.Instances = []gfx.Instance{
		makeBox(1, 1, mgl32.Vec3{}, mgl32.Translate3D(0, 0, -3).Mul4(mgl32.Scale3D(4, 4, .1))),
		makeBox(2, 0, mgl32.Vec3{6, .05, .02}, mgl32.Translate3D(0, 0, 3).Mul4(mgl32.Scale3D(.72, .72, .2))),
	}
}

func TestSpecularGuides(t *testing.T) {
	const w, h = 128, 80
	s := guideStage(t, w, h)
	movingReflection(t, s)
	p := s.p
	at := func(x float32) (mgl32.Vec4, mgl32.Vec4, mgl32.Vec4) {
		p.Frame++
		p.Instances[1].Transform[12] = x
		s.draw()
		view := s.r.views[0].taa
		v := s.r.fidelity.views[0]
		if view.reflection.guide == 0 {
			t.Fatal("no reflection guide")
		}
		i := w*h/2 + w/2
		spec := readGuide(t, s.r, view.reflection.guide, w, h)[i]
		aux := readGuide(t, s.r, v.images[7], w, h)[i]
		var surface mgl32.Vec4
		if view.velocity != 0 {
			surface = readGuide(t, s.r, view.velocity, w, h)[i]
		}
		return spec, aux, surface
	}
	for range 5 {
		at(-.3)
	}
	for _, x := range []float32{.3, -.3, .3, -.3} {
		spec, aux, surface := at(x)
		expected := -2 * x * p.Views[0].Proj[0] / 8.6
		t.Logf("reflection %v want %.5f, native %v surface %v", spec, expected, aux, surface)
		if !(mgl32.Abs(spec[0]-expected) < .001 && mgl32.Abs(spec[1]) < .001 && mgl32.Abs(spec[2]-5.7) < .025 && spec[3] == 1 && mgl32.Abs(aux[0]-.5*spec[0]) < .0001 && aux[2] == spec[2] && surface.Vec2().Len() < .001 && surface[3] > 0) {
			t.Fatal("wrong secondary motion or hit distance")
		}
	}
	p.Instances[1].MotionID = 3
	unknown, _, _ := at(.25)
	miss, aux, _ := at(2)
	if unknown[3] != 0 || unknown[2] < 5 || miss != (mgl32.Vec4{}) || aux[2] != 0 {
		t.Fatal("stale correspondence", unknown, miss, aux)
	}
}

func TestSpecularDLSSD(t *testing.T) {
	path := os.Getenv("TROGON_DLSSD")
	if testing.Short() || path == "" {
		t.Skip("set TROGON_DLSSD to a trusted bridge")
	}
	const w, h = 640, 384
	var trail, covered [2]float32
	for k := range 2 {
		t.Run([]string{"baseline", "guided"}[k], func(t *testing.T) {
			s := newStage(t, w, h, Config{AntiAliasing: AATemporal, ResolutionScale: .5, NoBackgroundPrewarm: true, HardwareRayQueries: true})
			if err := s.r.SetDLSSRayReconstruction(path); err != nil {
				t.Fatal(err)
			}
			s.r.adapter.SpecularGuides = k == 1
			movingReflection(t, s)
			patch := func(x float32) float32 {
				s.p.Frame++
				s.p.Instances[1].Transform[12] = x
				img := s.draw()
				var sum int
				for y := h/2 - 9; y < h/2+9; y++ {
					for u := w/2 - 9; u < w/2+9; u++ {
						sum += int(img.NRGBAAt(u, y).R)
					}
				}
				return float32(sum) / 324
			}
			for range 8 {
				patch(1.8)
			}
			base := patch(1.8)
			for range 8 {
				patch(0)
			}
			lit := patch(0)
			if k == 1 {
				patch(-.3)
				v := s.r.fidelity.views[0]
				aux := readGuide(t, s.r, v.images[7], v.f.Width, v.f.Height)[w*h/8+w/4]
				if aux[2] < 5.6 || aux[0] < .01 {
					t.Fatal("no native reflection data", aux)
				}
			}
			for i := range 6 {
				dir := float32(2*(i%2) - 1)
				patch(.34 * dir)
				trail[k] = max(trail[k], mgl32.Abs(patch(1.8*dir)-base))
				patch(1.1 * dir)
				covered[k] = max(covered[k], mgl32.Abs(patch(0)-lit))
			}
			t.Logf("hardware rays %t, red %.2f -> %.2f peak first-frame residual uncovered %.2f covered %.2f", s.r.HardwareRayQueriesActive(), base, lit, trail[k], covered[k])
			if lit-base < 120 || trail[k] > 80 || covered[k] > 80 {
				t.Fatal("missing reflection or persistent trail")
			}
		})
	}
	if trail[1] > trail[0]+5 || covered[1] > covered[0]+5 {
		t.Fatal("regression", trail, covered)
	}
}
