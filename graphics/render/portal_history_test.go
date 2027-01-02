package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A bright letter H reaches the camera via a small rotating mirror
// inside a wall mirror. Project the actual point through both planes
// independently of the renderer's virtual camera and cropped viewport.
func TestNestedMirrorHistory(t *testing.T) {
	const w, h = 160, 96
	for _, moving := range []bool{false, true} {
		s := newStage(t, w, h, Config{AntiAliasing: AATemporal, NoBackgroundPrewarm: true})
		p := s.p
		p.Views[0].View = mgl32.Translate3D(0, 0, -2)
		p.Portals = []gfx.Portal{
			{Transform: mgl32.Ident4(), Size: mgl32.Vec2{1.7, 1.4}, Depth: 2},
			{Transform: mgl32.Translate3D(0, 0, 3).Mul4(mgl32.HomogRotate3DY(3 * math.Pi / 4)), Size: mgl32.Vec2{3, 2.6}, Depth: 2},
		}
		glow := matte(0)
		glow.Emissive = mgl32.Vec3{3, 1, 1}
		for j, z := range []float32{0, -.5, .5} {
			width, height := float32(.14), float32(.8)
			if j == 0 {
				width, height = .5, .19
			}
			s.put(shapes.CubeMesh(), glow, mgl32.Vec3{4, 0, 3 + z}, mgl32.Vec3{.01, height, width})
			if moving {
				p.Instances[j].MotionID = uint64(j + 1)
			}
		}
		position := func() float32 {
			a := p.Instances[0].Transform.Mul4x1(mgl32.Vec4{-1, 0, 0, 1}).Vec3()
			for j := 1; j >= 0; j-- {
				m := p.Portals[j].Transform
				n := m.Col(2).Vec3()
				a = a.Sub(n.Mul(2 * n.Dot(a.Sub(m.Col(3).Vec3()))))
			}
			v := p.Views[0]
			c := v.Proj.Mul4(v.View).Mul4x1(a.Vec4(1))
			return c[0] / c[3]
		}
		vel := make([]byte, w*h*8)
		read := func() mgl32.Vec4 {
			t.Helper()
			s.settle(1)
			if err := s.r.dev.ReadTextureRegion(s.r.views[0].taa.velocity, w, h, vel); err != nil {
				t.Fatal(err)
			}
			x := int((.5 + .5*position()) * w)
			b := vel[8*(h/2*w+x):]
			return mgl32.Vec4{halfValue(b), halfValue(b[2:]), halfValue(b[4:]), halfValue(b[6:])}
		}
		s.settle(6)
		for j := 1; j <= 4; j++ {
			old := position()
			p.Portals[0].Transform = mgl32.HomogRotate3DY(-.003 * float32(j))
			p.Portals[1].Transform = mgl32.Translate3D(0, 0, 3).Mul4(mgl32.HomogRotate3DY(3*math.Pi/4 + .022*float32(j)))
			if moving {
				for k := range p.Instances {
					p.Instances[k].Transform[14] += .09
				}
			}
			want := old - position()
			mv := read()
			t.Logf("tracked %v frame %d expected %.3f px got %.3f px depth %.4f tag %.1f", moving, j, want*w/2, mv[0]*w/2, mv[2], mv[3])
			if !(mgl32.Abs(mv[0]-want)*w/2 < .28 && mgl32.Abs(mv[1])*h/2 < .2 && mv[3] > 0 && mgl32.Abs(mv[2]-.05) < .002) {
				t.Error("incorrect mirror chain")
			}
		}
		p.Portals[1].Round = true
		if v := read(); v[3] >= 0 {
			t.Error("new aperture kept stale history", v)
		}
		if v := read(); v[3] <= 0 || mgl32.Abs(v[0]) > .001 {
			t.Error("stationary aperture did not recover", v)
		}
	}
}
