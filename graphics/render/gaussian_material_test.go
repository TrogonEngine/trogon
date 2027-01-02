package render

import (
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestGaussianMaterial(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const side = 160
	s := newStage(t, side, side, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	p := s.p
	p.Environment.Intensity = .000001
	var cloud []Gaussian
	var pixels []int
	for j := -1; j <= 1; j++ {
		at := mgl32.Vec3{float32(j) * .68, 0, -3}
		lamp := mgl32.Vec3{float32(j) * 2.7, 0, -1}
		normal := lamp.Sub(at).Normalize().Sub(at.Normalize()).Normalize()
		mat := &gfx.GaussianMaterial{Normal: normal, Diffuse: mgl32.Vec3{.05, .05, .05}, Roughness: .27}
		cloud = append(cloud, Gaussian{Position: at, Scale: mgl32.Vec3{.16, .2, .06}, Color: mgl32.Vec4{4, 0, 0, 1}, Material: mat})
		pixels = append(pixels, side*side/2+int((1+at[0]*p.Views[0].Proj[0]/3)*side/2))
	}
	if _, err := EncodeCompressedPLY(cloud); err == nil {
		t.Fatal("dropped material")
	}
	if err := AppendGaussians(p, cloud); err != nil {
		t.Fatal(err)
	}
	invalid := cloud[0]
	invalid.Material = &gfx.GaussianMaterial{}
	if err := AppendGaussians(p, []Gaussian{cloud[0], invalid}); err == nil || len(p.Billboards) != 3 || len(p.GaussianMaterials) != 3 {
		t.Fatal("material rollback", err)
	}
	cloud[0].Material.Roughness = .9
	if p.GaussianMaterials[0].Roughness != .27 {
		t.Fatal("material alias")
	}
	sample := func() mgl32.Vec3 {
		image := s.settle(2)
		var got mgl32.Vec3
		for j, at := range pixels {
			c := around(image, at, side, 1)
			if mgl32.Abs(c[0]-c[1]) > .003 || !finite(c[:]...) {
				t.Fatal("captured red leaked into relit colour", c)
			}
			got[j] = c[1]
		}
		return got
	}
	off := sample()
	if off.Len() > .002 {
		t.Fatal("baked lighting", off)
	}
	var peak float32
	for j := range 3 {
		p.Lights = []gfx.Light{{Type: gfx.LightPoint, Position: mgl32.Vec3{float32(j-1) * 2.7, 0, -1}, Color: mgl32.Vec3{1, 1, 1}, Intensity: 3, Range: 12}}
		got := sample()
		t.Logf("lamp %d, left centre right %.4f", j, got)
		if !(got[j] > .15 && got[j] > 2*max(got[(j+1)%3], got[(j+2)%3])) {
			t.Fatal("highlight direction", j)
		}
		if j == 1 {
			peak = got[j]
		}
	}
	p.Lights[0].Position[0] = 0
	p.GaussianMaterials[1].Roughness = .9
	s.r.cfg.SplatTileSize = 8
	rough := sample()
	t.Logf("smooth %.4f rough %.4f dark %.6f", peak, rough[1], off)
	if !(rough[1] > .01 && rough[1] < peak*.5) {
		t.Fatal("roughness", rough[1])
	}
}
