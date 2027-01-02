package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// paneStage shows a pane two metres ahead and a white emitter five metres
// ahead of the eye or behind it.
func paneStage(t *testing.T) (s *stage, look func(pane gfx.MaterialParams, behind bool)) {
	s = lensStage(t, 16, 16)
	s.p.Sun.Color = mgl32.Vec3{}
	white := mgl32.Vec4{1, 1, 1, 1}
	cube, quad := s.p.Instances[0].Mesh, s.mesh(shapes.QuadMesh())
	lamp := s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Emissive: white.Vec3()})
	return s, func(pane gfx.MaterialParams, behind bool) {
		z := float32(-5)
		if !behind {
			z = 5
		}
		s.p.Instances = []gfx.Instance{
			// Keep the quad's diagonal off the pixel centres.
			{Mesh: quad, Color: white, Material: s.surface(pane), Transform: mgl32.Translate3D(.1, .13, -2).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)).Mul4(mgl32.Scale3D(9, 1, 9))},
			{Mesh: cube, Color: white, Material: lamp, Transform: mgl32.Translate3D(0, 0, z).Mul4(mgl32.Scale3D(20, 20, .01))}}
	}
}

func beautyMean(f *ReferenceFrame) (c mgl32.Vec3) {
	for _, p := range f.Pixels {
		c = c.Add(p.Beauty().Mul(1 / float32(len(f.Pixels))))
	}
	return c
}

func clearPane(ior float32, film gfx.MaterialOptics) gfx.MaterialParams {
	return gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: .03, GlassIOR: ior, Optics: film}
}

// A film lies on the first face of a pane. The second still reflects.
func TestReferencePaneFilm(t *testing.T) {
	s, look := paneStage(t)
	c := ReferenceSettings{Samples: 512, Bounces: 2, Seed: 5, Centred: true}
	reflects := func(film gfx.MaterialOptics) mgl32.Vec3 {
		look(clearPane(1.5, film), false)
		got := beautyMean(captureCaustics(t, s, c))
		look(clearPane(1.5, film), true)
		if sum := got.Add(beautyMean(captureCaustics(t, s, c))); sum.Sub(mgl32.Vec3{1, 1, 1}).Len() > .002 {
			t.Error("the pane loses or makes light", film, sum)
		}
		return got
	}
	bare := reflects(gfx.MaterialOptics{})
	// Neither a film without thickness nor one like the glass changes much.
	thin := reflects(gfx.MaterialOptics{Film: 1, FilmIOR: 1.33, FilmThickness: 1})
	same := reflects(gfx.MaterialOptics{Film: 1, FilmIOR: 1.5, FilmThickness: 300})
	t.Log("bare", bare, "thin film", thin, "film like the glass", same)
	if thin.Sub(bare).Len() > .1*bare.Len() || same.Sub(bare).Len() > .15*bare.Len() {
		t.Error("the second face is gone")
	}
	// Traced light uses the same film, straight through the pane as well.
	look(clearPane(1.5, gfx.MaterialOptics{Film: 1, FilmIOR: 1.5, FilmThickness: 300}), false)
	s.p.Environment = gfx.Environment{RayTracing: true, Intensity: .00001, Exposure: 1,
		LightTracing: gfx.LightTracing{Mode: gfx.TracedFull, NoFilter: true, SplitGlass: true, History: 32}}
	var traced mgl32.Vec3
	for _, px := range s.traced(gfx.TracedFull, 40) {
		traced = traced.Add(px.Mul(1. / 256))
	}
	if t.Log("traced", traced); traced.Sub(same).Len() > .003 {
		t.Error("traced light and the reference disagree")
	}
}

func TestReferencePaneFilmShadow(t *testing.T) {
	s := lensStage(t, 8, 8)
	s.p.Sun.Shadows, s.p.Sun.Angle = true, -1
	card, quad := s.p.Instances[0], s.mesh(shapes.QuadMesh())
	light := func(film gfx.MaterialOptics) float32 {
		s.p.Instances = []gfx.Instance{card, {Mesh: quad, Color: mgl32.Vec4{1, 1, 1, 1}, Material: s.surface(clearPane(1.5, film)),
			Transform: mgl32.Translate3D(.1, .13, 2).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)).Mul4(mgl32.Scale3D(9, 1, 9))}}
		return captureCaustics(t, s, ReferenceSettings{Samples: 4, Bounces: 1, Centred: true}).Pixels[27].Direct[1]
	}
	bare, thin := light(gfx.MaterialOptics{}), light(gfx.MaterialOptics{Film: 1, FilmIOR: 1.5, FilmThickness: 1})
	if t.Log("bare", bare, "thin film", thin); bare < .1 || math.Abs(float64(thin/bare-1)) > .01 {
		t.Error("sunlight through the coated pane", thin, "bare", bare)
	}
}

// A soap bubble is a film around nothing. Its reflection keeps its scalar
// response in a polarized capture.
func TestPolarizedBubble(t *testing.T) {
	s, look := paneStage(t)
	look(clearPane(1, gfx.MaterialOptics{Film: 1, FilmIOR: 1.33, FilmThickness: 300}), false)
	c := ReferenceSettings{Samples: 512, Bounces: 2, Seed: 5, Centred: true}
	plain := beautyMean(captureCaustics(t, s, c))
	c.Polarized = true
	polarized := beautyMean(captureCaustics(t, s, c))
	angle := float32(.4)
	c.Polarizer = &angle
	filtered := beautyMean(captureCaustics(t, s, c))
	t.Log("scalar", plain, "polarized", polarized, "filtered", filtered)
	if plain[1] < .03 || polarized.Sub(plain).Len() > .0001 || filtered.Mul(2).Sub(plain).Len() > .0001 {
		t.Error("the bubble lost its reflection")
	}
}

// The ray that a glossy surface sends through a doorway finds the lamp's
// shape there. The lamp's own highlight must not come on top.
func TestVisibleLampThroughDoor(t *testing.T) {
	var want float32
	for _, door := range []bool{false, true} {
		s := causticStage(t, 64, 64, Config{})
		s.looksDown(1.5)
		s.put(shapes.QuadMesh(), gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Metallic: 1, Roughness: .2}, mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
		lamp := gfx.Light{Type: gfx.LightDisc, Width: .5, Direction: mgl32.Vec3{0, -1, 0}, Position: mgl32.Vec3{0, 3, 0}, Range: 100, Color: mgl32.Vec3{1, 1, 1}, Intensity: 1, Shadows: true}
		if door {
			lamp.Position[0] = 50
			q := ceilingDoor()
			q.Tint, q.Size = mgl32.Vec3{1, 1, 1}, mgl32.Vec2{2, 2}
			s.p.Portals = []gfx.Portal{q}
		}
		s.p.Lights = []gfx.Light{lamp}
		for _, visible := range []bool{false, true} {
			got := beautyMean(captureCaustics(t, s, ReferenceSettings{Samples: 1024, Bounces: 2, Scene: true, VisibleLights: visible, ResetHistory: true}))[0]
			s.p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, NoFilter: true, VisibleLights: visible, History: 512}
			s.p.Views[0].Lens.Cut = true
			s.traced(gfx.TracedFull, 1)
			s.p.Views[0].Lens.Cut = false
			var traced float32
			for _, px := range s.settle(400) {
				traced += px[0] / float32(s.w*s.h)
			}
			s.p.Environment.LightTracing = gfx.LightTracing{}
			t.Logf("door %v, visible lamp %v: highlight %.4f, traced %.4f", door, visible, got, traced)
			if want == 0 {
				want = got
			}
			if math.Abs(float64(got/want-1)) > .02 || math.Abs(float64(traced/want-1)) > .03 {
				t.Errorf("door %v, visible lamp %v: highlight %.4f, traced %.4f, want %.4f", door, visible, got, traced, want)
			}
		}
	}
}

// All wavelengths of a set reflect or pass together: clear glass is grey
// with either sampler, polished or rough.
func TestSpectralGlassNeutral(t *testing.T) {
	s, look := paneStage(t)
	for _, rough := range []float32{.03, .3} {
		pane := clearPane(3, gfx.MaterialOptics{})
		pane.Roughness = rough
		look(pane, false)
		for _, sobol := range []bool{false, true} {
			f := captureCaustics(t, s, ReferenceSettings{Samples: 64, Bounces: 3, Seed: 5, Centred: true, Spectral: true, Sobol: sobol})
			var colour float64
			for _, p := range f.Pixels {
				c := p.Beauty()
				grey := (c[0] + c[1] + c[2]) / 3
				colour += float64(c.Sub(mgl32.Vec3{grey, grey, grey}).LenSqr()) / float64(len(f.Pixels))
			}
			t.Logf("roughness %v, sobol %v: mean %v, colour %.2g", rough, sobol, beautyMean(f), math.Sqrt(colour))
			if math.Sqrt(colour) > .001 {
				t.Error("clear glass is coloured")
			}
		}
	}
}
