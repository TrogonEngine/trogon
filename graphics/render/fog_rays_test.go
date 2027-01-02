package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"os"
	"testing"
)

func TestFogSkylight(t *testing.T) {
	s := fogStage(t)
	p := s.p
	p.Instances[0].Material = s.unlit(mgl32.Vec4{0, 0, 0, 1})
	white := mgl32.Vec3{1, 1, 1}
	p.Environment.Sky = weather.Sky{Zenith: white, Horizon: white, Ground: white}
	p.Environment.Intensity = 1
	p.Environment.FogVolumes.SkyOcclusion = true
	p.Sun = gfx.DirectionalLight{}
	s.fog(weather.FogBox, mgl32.Vec3{0, 0, -6}, mgl32.Vec3{18, 4, 1}, .85).Color = white
	slab := func(x, y, z, w, h, d float32) {
		q := p.Instances[0]
		q.Transform = placed(mgl32.Vec3{x, y, z}, mgl32.Vec3{w, h, d})
		p.Instances = append(p.Instances, q)
	}
	// A tunnel along X. Leave the ends open and a removable central roof tile.
	slab(0, 1, -4.5, 3, .1, .86)
	slab(0, 1, -7.5, 3, .1, .86)
	slab(-1.9, 1, -6, 1.1, .1, .65)
	slab(1.9, 1, -6, 1.1, .1, .65)
	slab(0, 1, -6, .8, .1, .65)
	sample := func(x float32) float32 {
		p.Views[0].View = mgl32.Translate3D(-x, 0, 0)
		p.Frame++
		s.draw()
		return s.middle()[0]
	}
	center, mouth, open := sample(0), sample(2.8), sample(6)
	p.Instances = p.Instances[:len(p.Instances)-1]
	skylight := sample(0)
	t.Logf("tunnel %.5f, mouth %.5f, outside %.5f, skylight %.5f", center, mouth, open, skylight)
	if open < .1 || mouth <= center+.035 || open <= mouth+.035 || skylight < center+.1 {
		t.Fatal("sky visibility unresponsive")
	}
}

func TestTracedFogSun(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	s := newStage(t, 96, 64, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	p := s.p
	p.Views[0].Lens.Cut = true
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, ShadowDistance: 20}
	p.Environment.FogVolumes.Indoors = 1
	black := s.unlit(mgl32.Vec4{0, 0, 0, 1})
	cube := s.mesh(shapes.CubeMesh())
	for _, pose := range []mgl32.Mat4{placed(mgl32.Vec3{0, 0, -10.5}, mgl32.Vec3{20, 20, 1}), placed(mgl32.Vec3{.35, 3, -5}, mgl32.Vec3{.32, 1.6, 2})} {
		p.Instances = append(p.Instances, gfx.Instance{Mesh: cube, Material: black, Transform: pose, Color: mgl32.Vec4{1, 1, 1, 1}})
	}
	s.fog(weather.FogBox, mgl32.Vec3{0, 0, -5}, mgl32.Vec3{20, 20, 1}, .7).Color = mgl32.Vec3{1, 1, 1}
	sample := func(trace bool) (float32, float32) {
		p.Environment.RayTracing = trace
		p.Frame++
		s.draw()
		data := s.hdr()
		var sum, moment, contrast float32
		for x := 26; x < 72; x++ {
			drop := max(0, data[32*96+26][0]-data[32*96+x][0])
			sum += drop
			moment += drop * float32(x)
			contrast = max(contrast, drop)
		}
		if trace && (!s.r.views[0].rtOn || s.r.views[0].fogVolumes.rays.flags&2 == 0) {
			t.Fatal("trace inactive")
		}
		return moment / max(sum, 1e-7), contrast
	}
	a, u := sample(false)
	b, v := sample(true)
	t.Logf("mapped centre %.2f contrast %.4f, traced centre %.2f contrast %.4f", a, u, b, v)
	if min(u, v) < .035 || mgl32.Abs(a-b) > 2 || mgl32.Abs(u-v) > .055 {
		t.Fatal("shaft mismatch")
	}
}
