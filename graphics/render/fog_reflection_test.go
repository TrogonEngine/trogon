//go:build !nullbackend

package render

import (
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestReflectedFog(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	direct := fogStage(t)
	mirror, reflect := mirrorStage(t)
	white, err := mirror.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Emissive: mgl32.Vec3{1, 1, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	mirror.p.Instances[1].Material = white
	pool := newStage(t, 96, 64, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	ocean, err := pool.r.NewOcean(OceanConfig{Grid: 48, CellSize: .5, ReflectionSize: 128})
	if err != nil {
		t.Fatal(err)
	}
	defer ocean.Close()
	pool.look(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0, -3.5, -6})
	pool.p.Instances = []gfx.Instance{{Mesh: pool.mesh(shapes.CubeMesh()), Material: pool.unlit(mgl32.Vec4{1, 1, 1, 1}), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: placed(mgl32.Vec3{0, 3.5, -6}, mgl32.Vec3{3, 1, .05}), ReflectInWater: true}}
	if err := ocean.Append(pool.p, OceanFrame{}); err != nil {
		t.Fatal(err)
	}
	mat, _ := pool.r.material(ocean.mat)
	for _, s := range []*stage{direct, mirror, pool} {
		s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}}
		s.p.Environment.FogVolumes.Indoors = 1
		s.p.Views[0].Lens.Cut = true
	}
	ray := func() mgl32.Vec3 { reflect(); return mirror.hdr()[16*35+17] }
	lake := func() mgl32.Vec3 {
		pool.draw()
		return readGuide(t, pool.r, mat.mirror.color, 128, 64)[32*128+64].Vec3()
	}
	m0, p0 := ray(), lake()
	if min(m0[0], p0[0]) < .5 {
		t.Fatal("missing white reflections", m0, p0)
	}
	for _, shape := range []weather.FogShape{weather.FogBox, weather.FogCylinder, weather.FogSphere} {
		patch := func(s *stage, at mgl32.Vec3, size mgl32.Vec3) {
			s.p.FogVolumes = nil
			s.fog(shape, at, size, .55).Color = mgl32.Vec3{1, .1, 0}
		}
		patch(direct, mgl32.Vec3{0, 0, -5}, mgl32.Vec3{3, 3, 2})
		patch(mirror, mgl32.Vec3{0, 0, 3}, mgl32.Vec3{3, 3, 2})
		size := mgl32.Vec3{3, 3, 1.6}
		if shape == weather.FogSphere {
			size = mgl32.Vec3{2, 2, 2}
		}
		patch(pool, mgl32.Vec3{0, 2, -4}, size)
		direct.draw()
		d, m, p := direct.middle(), ray(), lake()
		for i := range 3 {
			m[i] /= m0[i]
			p[i] /= p0[i]
		}
		t.Logf("shape %d direct %v traced %v planar %v", shape, d, m, p)
		if d[0]-d[2] < .1 || m.Sub(d).Len() > .12 || p.Sub(d).Len() > .12 {
			t.Fatal("missing or incorrect reflected fog")
		}
	}
}
