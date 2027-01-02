package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestVulkanSheetSmoke(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	for _, aa := range []AntiAliasing{AAOff, AAMSAA4x} {
		s := newStage(t, 128, 128, Config{NoBackgroundPrewarm: true, AntiAliasing: aa, OrderIndependentTransparency: true})
		if err := s.r.AddParticleShader("plain", plainSurface); err != nil {
			t.Fatal(err)
		}
		p := s.p
		p.Looks = []gfx.ParticleLook{{Shader: gfx.ParticleShaderOf("plain")}}
		p.Billboards = []gfx.Billboard{{Position: mgl32.Vec3{0, 0, -2}, HalfSize: mgl32.Vec2{.32, .32}, Color: mgl32.Vec4{0, 0, 1, .5}, Look: 1}}
		q := s.mesh(shapes.QuadMesh())
		white := mgl32.Vec4{1, 1, 1, 1}
		slab := func(z float32, id gfx.MaterialID) gfx.Instance {
			return gfx.Instance{Mesh: q, Material: id, Color: white, Transform: mgl32.Translate3D(0, 0, z).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)).Mul4(mgl32.Scale3D(2, 1, 2))}
		}
		hair, err := s.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 1, 0, .5}}})
		if err != nil {
			t.Fatal(err)
		}
		film, err := s.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 0, 0, .5}}})
		if err != nil {
			t.Fatal(err)
		}
		p.Instances = []gfx.Instance{slab(-6, s.unlit(white)), slab(-3, film), slab(-4, hair)}
		check := func() {
			img := s.draw()
			if s.r.frame.OpticalBlend != 1 {
				t.Fatal("expected optical compositing")
			}
			// Three half-opacity layers transmit 1/8 of the white wall.
			wantPixel(t, "overlap", img, 64, 64, mgl32.Vec3{5.0 / 12, 5.0 / 12, 5.0 / 12})
		}
		check()
		p.Instances[1], p.Instances[2] = slab(-1, hair), slab(-1.5, film)
		check()
		p.Instances[1], p.Instances[2] = p.Instances[2], p.Instances[1]
		check()
		before := s.draw().NRGBAAt(64, 64)
		p.Fog = weather.Fog{Density: .4, Color: mgl32.Vec3{0, 1, 0}}
		mist := s.draw().NRGBAAt(64, 64)
		if mist.G <= before.G || mist.R >= before.R || mist.B >= before.B {
			t.Fatal("fog", before, mist)
		}
		p.Fog = weather.Fog{}
		p.Views[0].Lens = gfx.Lens{FStop: .8, FocusDistance: .3}
		blur := s.draw()
		p.Views[0].Lens = gfx.Lens{}
		sharp := s.draw()
		peak := 0
		for x := 76; x < 91; x++ {
			peak = max(peak, int(math.Abs(float64(blur.NRGBAAt(x, 64).B)-float64(sharp.NRGBAAt(x, 64).B))))
		}
		t.Log("AA, mixture, fog, edge change", aa, before, mist, peak)
		if peak < 5 {
			t.Fatal("defocus did not spread the smoke edge")
		}
		p.Instances = append(p.Instances, slab(-.8, s.unlit(mgl32.Vec4{0, 0, 0, 1})))
		wantPixel(t, "opaque foreground", s.draw(), 64, 64, mgl32.Vec3{})
		p.Instances = nil
		p.Billboards = nil
		s.draw()
		if s.r.frame.OpticalBlend != 0 {
			t.Fatal("accumulating empty view")
		}
	}
}

func sheetStage(t *testing.T, aa AntiAliasing) (*stage, func(mgl32.Vec4, float32, float32, float32, float32) gfx.Instance) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 128, 128, Config{AntiAliasing: aa, OrderIndependentTransparency: true, NoBackgroundPrewarm: true, DisableRayTracing: true})
	s.p.Environment.Intensity = .00001
	q := s.mesh(shapes.QuadMesh())
	id, err := s.r.CreateMaterial(&gfx.MaterialDesc{Features: []string{"UNLIT"}, Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, .75}}})
	if err != nil {
		t.Fatal(err)
	}
	return s, func(tint mgl32.Vec4, x, z, yaw, half float32) gfx.Instance {
		return gfx.Instance{Mesh: q, Material: id, Color: tint, Transform: mgl32.Translate3D(x, 0, -z).Mul4(mgl32.HomogRotate3DY(yaw)).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)).Mul4(mgl32.Scale3D(half, 1, 2))}
	}
}

func TestVulkanCrossingSheets(t *testing.T) {
	for _, aa := range []AntiAliasing{AAOff, AAMSAA4x} {
		s, slab := sheetStage(t, aa)
		red := slab(mgl32.Vec4{1, 0, 0, 1}, 0, 3, .42, 2)
		blue := slab(mgl32.Vec4{0, 0, 1, 1}, 0, 3, -.42, 2)
		for i := 0; i < 2; i++ {
			s.p.Instances = []gfx.Instance{red, blue}
			img := s.settle(2)
			left, right := img[64*128+38], img[64*128+90]
			t.Logf("%s left %v right %v", aa, left, right)
			if mgl32.Abs(left[0]-.75) > .02 || mgl32.Abs(right[2]-.75) > .02 || mgl32.Abs(left[2]-.1875) > .02 || mgl32.Abs(right[0]-.1875) > .02 {
				t.Fatal("incorrect ordered over")
			}
			red, blue = blue, red
		}
	}
}

func TestVulkanPaneFocus(t *testing.T) {
	s, slab := sheetStage(t, AAOff)
	s.p.Instances = []gfx.Instance{slab(mgl32.Vec4{1, 0, 0, 1}, -.2, .4, 0, .2), slab(mgl32.Vec4{0, 0, 1, 1}, .75, 1.5, 0, .75)}
	read := func(focus float32) (float32, float32) {
		s.p.Views[0].Lens = gfx.Lens{FocusDistance: focus, FStop: .15}
		img := s.settle(2)
		left, right := img[64*128+63], img[64*128+64]
		return left[0] - right[0], right[2] - left[2]
	}
	r, b := read(.4)
	r2, b2 := read(1.5)
	t.Logf("window focus red edge %.3f blue %.3f, rear focus red %.3f blue %.3f", r, b, r2, b2)
	if r < .7 || r2 > r*.6 || b2 < .4 || b > b2*.8 {
		t.Fatal("layers did not focus independently")
	}
}

// A clear refracting window covers the lower half of the picture. What lies
// behind it must look the same there as in the open half.
func TestGlassWindow(t *testing.T) {
	sideBySide(t)
	const n = 128
	white := mgl32.Vec4{1, 1, 1, 1}
	for _, mixed := range []bool{false, true} {
		s := newStage(t, n, n, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, DisableRayTracing: true, OrderIndependentTransparency: mixed})
		q := s.mesh(shapes.QuadMesh())
		sheet := func(x, y, z, w, h float32, id gfx.MaterialID) gfx.Instance {
			return gfx.Instance{Mesh: q, Material: id, Color: white, Transform: mgl32.Translate3D(x, y, z).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)).Mul4(mgl32.Scale3D(w, 1, h))}
		}
		red, err := s.r.CreateMaterial(&gfx.MaterialDesc{Features: []string{"UNLIT"}, Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 0, 0, .75}}})
		if err != nil {
			t.Fatal(err)
		}
		bars := s.unlit(white)
		window := sheet(0, -3, -1.5, 3, 3, s.surface(gfx.MaterialParams{BaseColor: white, GlassIOR: 1.02, Thickness: .004}))
		// contrast is the steepest step along the bars, tint how red they are.
		read := func(stop float32, behind ...gfx.Instance) (contrast, tint [2]float32) {
			s.p.Instances = append(s.p.Instances[:0], behind...)
			for i := range 5 {
				s.p.Instances = append(s.p.Instances, sheet(float32(i-2)*6, 0, -20, 1.5, 30, bars))
			}
			s.p.Instances = append(s.p.Instances, window)
			s.p.Views[0].Lens = gfx.Lens{FStop: stop, FocusDistance: 1.5}
			px := s.settle(3)
			for half, y := range [2]int{n / 4, n * 3 / 4} {
				for x := n / 8; x < n*7/8; x++ {
					a, b := px[y*n+x], px[y*n+x+1]
					contrast[half] = max(contrast[half], mgl32.Abs(a[1]-b[1]))
					tint[half] += (a[0] - a[1]) / (n * 3 / 4)
				}
			}
			return contrast, tint
		}
		for _, stop := range []float32{0, .3} {
			contrast, _ := read(stop)
			_, tint := read(stop, sheet(0, 0, -3, 6, 6, red))
			t.Logf("mixed %v f/%.1f: contrast %.3f tint %.3f", mixed, stop, contrast, tint)
			if mgl32.Abs(contrast[0]-contrast[1]) > .1 {
				t.Errorf("mixed %v f/%.1f: contrast in the open %.3f, through the window %.3f", mixed, stop, contrast[0], contrast[1])
			}
			if tint[0] < .2 || mgl32.Abs(tint[0]-tint[1]) > .05 {
				t.Errorf("mixed %v f/%.1f: tint in the open %.3f, through the window %.3f", mixed, stop, tint[0], tint[1])
			}
		}
	}
}

// Keep a prewarmed pipeline pending for exactly one frame without racing
// the builder. A settled frame before this call supplies the control image.
func withPendingPipeline(t *testing.T, s *stage, key gfx.PipelineKey) {
	t.Helper()
	r := s.r
	c := r.cache
	c.mu.Lock()
	id := c.pipes[key]
	if id == 0 {
		c.mu.Unlock()
		t.Fatal("missing control pipeline", key)
	}
	delete(c.pipes, key)
	c.pending[key] = nil
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, key)
		c.pipes[key] = id
		c.mu.Unlock()
	}()
	s.p.Frame++
	if err := r.Render(s.p); err != nil {
		t.Fatal(err)
	}
	if !r.lastIncomp {
		t.Error("pending pipeline reported complete")
	}
}

func TestPendingOpticalComposite(t *testing.T) {
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, OrderIndependentTransparency: true, NoBackgroundPrewarm: true, DisableRayTracing: true})
	if err := s.r.AddParticleShader("plain", plainSurface); err != nil {
		t.Fatal(err)
	}
	p := s.p
	shader := gfx.ParticleShaderOf("plain")
	p.Looks = []gfx.ParticleLook{{Shader: shader}, {Shader: shader, Blend: gfx.ParticleAdditive}}
	p.Billboards = []gfx.Billboard{
		{Position: mgl32.Vec3{0, 0, -2}, HalfSize: mgl32.Vec2{.5, .5}, Color: mgl32.Vec4{0, 0, 1, .5}, Look: 1},
		{Position: mgl32.Vec3{0, 0, -2}, HalfSize: mgl32.Vec2{.5, .5}, Color: mgl32.Vec4{1, 0, 0, .25}, Look: 2},
	}
	s.draw()
	if s.r.frame.OpticalBlend != 1 {
		t.Fatal("missing optical accumulation")
	}
	before := s.r.stats.SkippedDraws
	withPendingPipeline(t, s, s.r.sceneKey(opticalKey(), false))
	lost := s.r.stats.SkippedDraws - before
	t.Logf("skipped draws %d, pixel %v", lost, s.read().NRGBAAt(32, 32))
	if lost != 1 {
		t.Error("expected one skipped composite")
	}
	wantPixel(t, "additive alone", s.read(), 32, 32, mgl32.Vec3{.25, 0, 0})
	p.Frame++
	wantPixel(t, "composite recovered", s.draw(), 32, 32, mgl32.Vec3{.25, 0, .5})
}
