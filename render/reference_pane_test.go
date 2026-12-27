package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/testscene"
)

// paneStage shows a pane two metres ahead and a white emitter five metres
// ahead of the eye or behind it.
func paneStage(t *testing.T) (s *stage, look func(pane gfx.MaterialParams, behind bool)) {
	s = lensStage(t, 16, 16)
	s.p.Sun.Color = mgl32.Vec3{}
	white := mgl32.Vec4{1, 1, 1, 1}
	cube, quad := s.p.Instances[0].Mesh, s.mesh(testscene.QuadMesh())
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
	card, quad := s.p.Instances[0], s.mesh(testscene.QuadMesh())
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
