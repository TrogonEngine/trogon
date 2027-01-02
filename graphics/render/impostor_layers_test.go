package render_test

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render"
)

func (f *impostorFixture) bake(c render.ImpostorConfig) gfx.Instance {
	f.t.Helper()
	d, err := render.BakeImpostor(f.parts, c)
	if err != nil {
		f.t.Fatal(err)
	}
	made, err := f.r.CreateImpostor(d)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() {
		if err := f.r.DestroyImpostor(made); err != nil {
			f.t.Error(err)
		}
	})
	out := f.quad
	out.Mesh, out.Material = made.Mesh, made.Material
	return out
}

func TestImpostorBranches(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	parts := lopsided(t)[:2]
	parts[0].Transform = mgl32.Translate3D(0, .35, 0).Mul4(mgl32.Scale3D(.55, .12, .12))
	parts[1].Transform = mgl32.Translate3D(0, 1.25, 0).Mul4(mgl32.Scale3D(.55, .12, .12))
	parts[1].Material.Wind = gfx.WindBend{Sway: .5}
	f := impostorFixtureFor(t, render.Config{DisableRayTracing: true}, parts)
	rich := f.bake(render.ImpostorConfig{Views: 5, Size: 64, BranchWind: true})
	f.k.Sun.Shadows = false
	f.look(mgl32.Vec3{0, 0, 1}, true)
	empty := f.empty()
	center := func(list ...gfx.Instance) (out [2]float64) {
		on, _, _ := cover(empty, f.draw(list...))
		var counts [2]int
		for i, ok := range on {
			if ok {
				j := i / (impostorPixels * impostorPixels / 2)
				counts[j]++
				out[j] += float64(i % impostorPixels)
			}
		}
		for i, n := range counts {
			if n < 100 {
				t.Fatal("branch disappeared")
			}
			out[i] /= float64(n)
		}
		return
	}
	orig, base := center(f.mesh...), center(rich)
	for _, sec := range []float32{.5, 2, 4} {
		f.k.Environment.Wind = weather.Wind{Velocity: mgl32.Vec2{10, 0}, Seconds: sec, Gust: 1}
		mesh, baked := center(f.mesh...), center(rich)
		t.Logf("gust %.1f mesh tip %.2f relief tip %.2f static branch %.2f", sec, mesh[0]-orig[0], baked[0]-base[0], baked[1]-base[1])
		if math.Abs((mesh[0]-orig[0])-(baked[0]-base[0])) > 2 || math.Abs(baked[1]-base[1]) > 1 || sec == 2 && math.Abs(baked[0]-base[0]) < 5 {
			t.Fatal("lost branch wind")
		}
	}
}

func TestImpostorLayers(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	f := newImpostorFixture(t, render.Config{DisableRayTracing: true})
	c := render.ImpostorConfig{Views: 7, Size: 64}
	one := f.bake(c)
	c.Layers, c.Underside = 3, true
	many := f.bake(c)
	c.Directional = true
	direct := f.bake(c)
	for _, below := range []bool{false, true} {
		var plain, rich float64
		var holes, filled, seen int
		for i := range 12 {
			az := float64(i)*math.Pi/6 + .13
			h := float32(.28)
			if below {
				h = -1.85
			}
			f.look(mgl32.Vec3{float32(math.Cos(az)), h, float32(math.Sin(az))}, true)
			empty := f.empty()
			ref, n, _ := cover(empty, f.draw(f.mesh...))
			first, _, _ := cover(empty, f.draw(one))
			all, _, _ := cover(empty, f.draw(many))
			seen += n
			plain += overlap(ref, first) / 12
			rich += overlap(ref, all) / 12
			for k, pixel := range ref {
				if pixel && !first[k] {
					holes++
					if all[k] {
						filled++
					}
				}
			}
		}
		t.Logf("below %v overlap %.4f vs %.4f restored %d of %d missing pixels across %d foreground", below, rich, plain, filled, holes, seen)
		if rich < .45 || filled < holes/10 || below && rich < plain+.1 {
			t.Error("poor canopy coverage")
		}
	}
	f.look(mgl32.Vec3{.6, .4, 1}, true)
	var effect float64
	for _, d := range []mgl32.Vec3{{1, -.15, 0}, {0, -1, 0}, {-1, -.15, 0}} {
		f.k.Sun.Direction = d.Normalize()
		empty := f.empty()
		value := func(list ...gfx.Instance) float64 {
			_, _, rgb := cover(empty, f.draw(list...))
			return .2126*rgb[0] + .7152*rgb[1] + .0722*rgb[2]
		}
		mesh, flat, shaded := value(f.mesh...), value(many), value(direct)
		t.Logf("sun %v mesh %.2f, averaged %.2f directional %.2f, transition %.2f", d, mesh, flat, shaded, math.Abs(shaded-mesh))
		effect += math.Abs(flat - shaded)
		if math.Abs(mesh-shaded) > 50 {
			t.Error("lighting discontinuity")
		}
	}
	if effect < .1 {
		t.Error("no directional response")
	}
}
