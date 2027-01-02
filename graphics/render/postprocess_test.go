package render

import (
	"bytes"
	"image"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestPostProcessVolumes(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	base := PostProcess{ExposureEV: -1}
	box := PostProcessVolume{HalfExtents: mgl32.Vec3{2, 3, 4}, BlendRadius: 2, Weight: 1, Look: PostProcess{Warmth: 1, Midtones: mgl32.Vec3{0, .2, .4}}}
	ball := PostProcessVolume{Radius: 1, Weight: .5, Priority: 4, Look: PostProcess{Warmth: -1}}
	list := []PostProcessVolume{ball, box}
	if err := r.SetPostProcess(base, list...); err != nil {
		t.Fatal(err)
	}
	if list[0] != ball {
		t.Fatal("sorted caller's volumes")
	}
	clear(list)
	for _, check := range []struct {
		at   mgl32.Vec3
		want PostProcess
	}{
		{mgl32.Vec3{0, 1, 0}, PostProcess{Midtones: mgl32.Vec3{0, .1, .2}}},
		{mgl32.Vec3{-2, 3, 4}, box.Look},
		{mgl32.Vec3{3, 0, 0}, PostProcess{ExposureEV: -.5, Warmth: .5, Midtones: mgl32.Vec3{0, .1, .2}}},
		{mgl32.Vec3{3.5, 4.5, 0}, base},
	} {
		if got := r.PostProcessAt(check.at); got != check.want {
			t.Errorf("at %v: %+v, want %+v", check.at, got, check.want)
		}
	}
	ball.Priority = 0
	if err := r.SetPostProcess(base, ball, box); err != nil || r.PostProcessAt(mgl32.Vec3{}) != box.Look {
		t.Fatal("tie ordering", err)
	}
	eye := mgl32.Vec3{-.25, .75, .25}
	if n := testing.AllocsPerRun(100, func() { r.PostProcessAt(eye) }); n != 0 {
		t.Fatal(n, "allocations per sample")
	}
}

func TestPostProcessSettings(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	base := PostProcess{ExposureEV: 1}
	if err := r.SetPostProcess(base); err != nil {
		t.Fatal(err)
	}
	bad := float32(math.NaN())
	for _, look := range []PostProcess{{ExposureEV: 9}, {Warmth: bad}, {Tint: -2}, {Contrast: 2}, {Saturation: -2}, {Sharpen: -1}, {Aberration: 13}, {Highlights: mgl32.Vec3{0, 0, bad}}} {
		if r.SetPostProcess(look) == nil {
			t.Error("accepted", look)
		}
	}
	for _, v := range []PostProcessVolume{{}, {Radius: 1, HalfExtents: mgl32.Vec3{1, 1, 1}}, {Radius: 1, Weight: 2}, {Radius: 1, BlendRadius: bad}, {Radius: 1, Look: PostProcess{Tint: bad}}, {Radius: 1, Center: mgl32.Vec3{bad}}} {
		if r.SetPostProcess(PostProcess{}, v) == nil {
			t.Error("accepted", v)
		}
	}
	r.inFrame = true
	err := r.SetPostProcess(PostProcess{})
	r.inFrame = false
	if err == nil || r.PostProcessAt(mgl32.Vec3{}) != base {
		t.Fatal("rejected edit changed settings")
	}
}

func TestPostProcessImage(t *testing.T) {
	const w, h = 97, 63
	s := newStage(t, w, h, Config{AntiAliasing: AAFXAA, ResolutionScale: .75})
	v := s.p.Views[0]
	v.Clear = gfx.Color{R: .3, G: .13, B: .06, A: 1}
	v.Lens = gfx.Lens{Vignette: .4}
	s.p.Views = []gfx.View{v, v}
	s.p.Views[1].View = mgl32.Translate3D(0, 0, -5)
	plain := s.draw()
	local := PostProcessVolume{Weight: 1, Radius: 2, BlendRadius: 2, Look: PostProcess{Saturation: -1, Sharpen: .6, Aberration: 5}}
	if err := s.r.SetPostProcess(PostProcess{}, local); err != nil {
		t.Fatal(err)
	}
	graded := s.draw()
	if bytes.Equal(plain.Pix, graded.Pix) {
		t.Fatal("no change to view 0")
	}
	for i := 0; i < len(graded.Pix); i += 4 {
		p := graded.Pix[i : i+4]
		if p[0] != p[1] || p[1] != p[2] || p[3] != 255 {
			t.Fatalf("pixel %d is not opaque monochrome: %v", i/4, p)
		}
	}
	second := image.NewNRGBA(plain.Bounds())
	if err := s.r.ReadView(1, second.Pix); err != nil || !bytes.Equal(second.Pix, plain.Pix) {
		t.Fatal("volume leaked to another camera", err)
	}
	if err := s.r.SetPostProcess(PostProcess{}); err != nil || !bytes.Equal(s.draw().Pix, plain.Pix) {
		t.Fatal("reset failed", err)
	}
	s.p.Views = s.p.Views[:1]
	s.p.Views[0].Lens = gfx.Lens{}
	s.p.Views[0].Clear = gfx.Color{R: .09, G: .09, B: .09, A: 1}
	if err := s.r.SetPostProcess(PostProcess{ExposureEV: 1}); err != nil {
		t.Fatal(err)
	}
	wantPixel(t, "exposure", s.draw(), 10, 12, mgl32.Vec3{.18, .18, .18})
	if err := s.r.SetPostProcess(PostProcess{Warmth: 1, Contrast: .3, Midtones: mgl32.Vec3{0, .1, 0}}); err != nil {
		t.Fatal(err)
	}
	c := s.draw().NRGBAAt(10, 12)
	if !(c.R > c.G && c.G > c.B) {
		t.Fatal("missing warm response", c)
	}
}

// Check the radial separation on an off-centre edge, and verify that the
// taps cannot read outside a scaled view into the unused texture bucket.
func TestPostProcessEdges(t *testing.T) {
	const w, h = 145, 91
	s := newStage(t, w, h, Config{AntiAliasing: AAOff, ResolutionScale: .5})
	s.p.Views[0].Clear = gfx.Color{R: .04, G: .04, B: .04, A: 1}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(solid()), Material: s.unlit(mgl32.Vec4{1, 1, 1, 1}), Color: mgl32.Vec4{.35, .35, .35, 1},
		Transform: mgl32.Translate3D(-25, -10, -11).Mul4(mgl32.Scale3D(20, 20, 1))}}
	plain := s.draw()
	for _, look := range []PostProcess{{Sharpen: 1}, {Aberration: 12}} {
		if err := s.r.SetPostProcess(look); err != nil {
			t.Fatal(err)
		}
		img := s.draw()
		var changed, fringe bool
		for y := range h {
			for x := range w {
				a, b := plain.NRGBAAt(x, y), img.NRGBAAt(x, y)
				if x == 0 || x == w-1 {
					if a != b {
						t.Fatalf("changed uniform boundary at %d,%d: %v vs %v", x, y, a, b)
					}
				}
				changed = changed || a != b
				fringe = fringe || b.R != b.B
			}
		}
		if !changed || fringe != (look.Aberration > 0) {
			t.Fatal(look, changed, fringe)
		}
	}
}

func TestPostProcessPrewarm(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{AntiAliasing: AAFXAA})
	defer closeAll(t, r, dev)
	if err := r.SetPostProcess(PostProcess{}, PostProcessVolume{Radius: 2, Weight: 1, Look: PostProcess{Contrast: .2}}); err != nil {
		t.Fatal(err)
	}
	if err := r.PrewarmBuiltins(gfx.FormatBGRA8UnormSRGB); err != nil {
		t.Fatal(err)
	}
	for _, format := range []gfx.TextureFormat{gfx.FormatRGBA8Unorm, gfx.FormatBGRA8UnormSRGB} {
		k := r.tonemapKey(format)
		k.Features |= tonemapLens
		if _, ready := r.cache.peek(k); !ready {
			t.Fatal("missing post-process pipeline", k)
		}
	}
}

// A tiny shift of red and blue moves nothing near the middle, whatever the
// lens, the water or the skin did to the pixel before.
func TestAberrationKeepsLens(t *testing.T) {
	sideBySide(t)
	const w, h = 201, 101
	for _, name := range []string{"defocus", "motion", "glare", "water", "skin"} {
		s := newStage(t, w, h, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
		// A bright half beside a dark one.
		wall, material := s.mesh(solid()), s.unlit(mgl32.Vec4{1, 1, 1, 1})
		if name == "skin" {
			material = s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: .5, Thickness: .2, Subsurface: mgl32.Vec3{.004, .002, .001}, Optics: gfx.MaterialOptics{UseDielectricF0: true}})
			s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.04, float32(w)/h, .01)
			s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, 0, -1}, Color: mgl32.Vec3{.6, .6, .6}}
		}
		for i, v := range []float32{.6, .05} {
			s.p.Instances = append(s.p.Instances, gfx.Instance{Mesh: wall, Material: material, Color: mgl32.Vec4{v, v, v, 1},
				Transform: mgl32.Translate3D(float32(i-1)*2, -1, -1.1).Mul4(mgl32.Scale3D(2, 2, .1))})
		}
		v := &s.p.Views[0]
		switch name {
		case "defocus":
			v.Lens = gfx.Lens{FocusDistance: .1, DefocusPixels: 10, SamplePairs: 8}
		case "motion":
			v.Lens = gfx.Lens{MotionBlur: 1, MaxMotionPixels: 40, SamplePairs: 8}
		case "glare":
			v.Optics.Glare = 1
			s.p.Instances[0].Color = mgl32.Vec4{3, 3, 3, 1}
		case "water":
			s.p.Environment.Climate = weather.Climate{Submerged: 1, WaterLevel: 5, Absorption: mgl32.Vec3{.35, .08, .03}, Inscatter: mgl32.Vec3{.01, .08, .1}}
		case "skin":
			v.Lens.SkinDiffusion = true
		}
		draw := func(p PostProcess) *image.NRGBA {
			if err := s.r.SetPostProcess(p); err != nil {
				t.Fatal(err)
			}
			s.draw()
			if name == "motion" {
				v.Lens.Origin[0] += .1
				if err := s.r.Render(s.p); err != nil {
					t.Fatal(err)
				}
			}
			return s.read()
		}
		// The warmth only switches the grading pass on in both.
		plain, shifted := draw(PostProcess{Warmth: 1e-6}), draw(PostProcess{Warmth: 1e-6, Aberration: .01})
		worst, at := 0, 0
		for x := w/2 - 20; x <= w/2+20; x++ {
			a, b := plain.NRGBAAt(x, h/2), shifted.NRGBAAt(x, h/2)
			for _, d := range []int{int(a.R) - int(b.R), int(a.G) - int(b.G), int(a.B) - int(b.B)} {
				if max(d, -d) > worst {
					worst, at = max(d, -d), x
				}
			}
		}
		t.Logf("%s: at most %d, at %d: %v and %v", name, worst, at, plain.NRGBAAt(at, h/2), shifted.NRGBAAt(at, h/2))
		if a, b := plain.NRGBAAt(w/2-1, h/2), plain.NRGBAAt(w/2-20, h/2); name != "water" && a == b {
			t.Errorf("%s: the lens does nothing", name)
		}
		if worst > 3 {
			t.Errorf("%s: aberration changes the middle by %d", name, worst)
		}
	}
}

// The streaks of a lamp must outlive the filter of edges.
func TestGlareFXAA(t *testing.T) {
	var streak [2][3]uint8
	for i, aa := range []AntiAliasing{AAOff, AAFXAA} {
		s := newStage(t, 201, 101, Config{AntiAliasing: aa, NoBackgroundPrewarm: true})
		s.lamps(lamp{100, 50, 6, 11, mgl32.Vec3{40, 40, 40}})
		s.p.Views[0].Optics.Glare = 1
		img := s.draw()
		for k, x := range []int{112, 120, 128} {
			streak[i][k] = img.NRGBAAt(x, 50).G
		}
	}
	t.Log("without and with FXAA", streak)
	for k := range streak[0] {
		if d := int(streak[0][k]) - int(streak[1][k]); streak[0][k] < 100 || max(d, -d) > 12 {
			t.Fatalf("the glare is %v without FXAA and %v with it", streak[0], streak[1])
		}
	}
}

// A picture of one bright colour has no edge to filter, sharpen or shift.
func TestHueFlat(t *testing.T) {
	var want mgl32.Vec4
	for _, aa := range []AntiAliasing{AAOff, AAFXAA} {
		s := newStage(t, 97, 63, Config{AntiAliasing: aa, ColorFormat: gfx.FormatRGB10A2Unorm, WorkingSpace: Rec2020, Display: Display{200, 800, 120}, GamutCompression: .18, DisableRayTracing: true, NoBackgroundPrewarm: true})
		s.p.Views[0].Clear = gfx.Color{R: 1.2, G: .4, B: .05, A: 1}
		for _, p := range []PostProcess{{}, {Sharpen: 1}, {Aberration: .01}} {
			if err := s.r.SetPostProcess(p); err != nil {
				t.Fatal(err)
			}
			s.finish()
			px, err := s.r.ReadLinearView(0)
			if err != nil {
				t.Fatal(err)
			}
			got := px[31*97+48]
			if want == (mgl32.Vec4{}) {
				want = got
			}
			t.Log(aa, "sharpen", p.Sharpen, "aberration", p.Aberration, got)
			if mgl32.Vec4(got).Sub(want).Len() > .02 {
				t.Errorf("%s, sharpen %g, aberration %g: %v, want %v", aa, p.Sharpen, p.Aberration, got, want)
			}
		}
	}
}
