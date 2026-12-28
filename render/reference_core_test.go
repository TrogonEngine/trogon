package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/testscene"
)

// The same paths bring the same light, however many passes share them.
func TestReferenceSpectralPasses(t *testing.T) {
	const side = 32
	s := causticStage(t, side, side, Config{})
	s.looksDown(4)
	s.p.Sun = gfx.DirectionalLight{}
	s.put(testscene.QuadMesh(), matte(.8), mgl32.Vec3{}, mgl32.Vec3{5, 1, 5})
	glow := matte(0)
	glow.Emissive = mgl32.Vec3{20, 20, 20}
	s.put(testscene.CubeMesh(), glow, mgl32.Vec3{0, 1, 0}, mgl32.Vec3{.2, .2, .2})
	light := func(samples, passes int, signed bool) (raw, smooth mgl32.Vec3) {
		f := captureCaustics(t, s, ReferenceSettings{Samples: samples, DenoisePasses: passes, Bounces: 2, Seed: 9, Spectral: true, Signed: signed, ResetHistory: true})
		negative := false
		for k, p := range f.Pixels {
			raw = raw.Add(p.Indirect.Mul(1. / (side * side)))
			smooth = smooth.Add(f.Denoised[k].Sub(p.Direct).Sub(p.Emission).Mul(1. / (side * side)))
			for _, v := range p.Indirect {
				negative = negative || v < 0
			}
		}
		if negative && !signed || !negative && signed {
			t.Errorf("%d paths, signed %v: negative light %v", samples*passes, signed, negative)
		}
		return raw, smooth
	}
	want, _ := light(1024, 1, false)
	for _, samples := range []int{16, 64} {
		raw, smooth := light(samples, 1024/samples, false)
		t.Log(samples, "paths a pass", raw, smooth, "want", want)
		if raw.Sub(want).Len() > .06*want.Len() || smooth.Sub(want).Len() > .06*want.Len() {
			t.Errorf("passes of %d paths: indirect %v and denoised %v, one pass has %v", samples, raw, smooth, want)
		}
	}
	light(16, 2, true)
}

// A film takes from the photons what it takes from other light.
func TestReferenceFilmGather(t *testing.T) {
	light := func(film float32, scene bool, photons uint32) (sum mgl32.Vec3) {
		s := causticStage(t, 64, 64, Config{})
		s.p.Sun = gfx.DirectionalLight{}
		s.looksDown(6)
		m := matte(.8)
		m.Optics.Film, m.Optics.FilmIOR, m.Optics.FilmThickness = film, 2.4, 120
		s.put(testscene.QuadMesh(), m, mgl32.Vec3{}, mgl32.Vec3{5, 1, 5})
		// Glass of index one bends nothing: straight light is the measure.
		glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1, Optics: gfx.MaterialOptics{SolidGlass: true}}
		s.put(testscene.CubeMesh(), glass, mgl32.Vec3{2, 1, 0}, mgl32.Vec3{.8, .05, .8})
		s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{2, 4, 0}, Intensity: 100, Range: 20, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}}
		c := ReferenceSettings{Samples: 4, Bounces: 1, Seed: 5, Scene: scene, ResetHistory: true}
		if photons > 0 {
			c.Caustics = ReferenceCaustics{Photons: photons, Radius: .08}
		}
		for _, p := range captureCaustics(t, s, c).Pixels {
			if p.Object == 1 && p.Position[0] > 1.3 && p.Position[0] < 2.7 && mgl32.Abs(p.Position[2]) < .7 {
				sum = sum.Add(p.Direct).Add(p.Indirect)
			}
		}
		return sum
	}
	want, got := light(1, false, 0), light(1, false, 1<<17)
	t.Log("straight", want, "photons", got)
	if want.Len() == 0 || got.Sub(want).Len() > .03*want.Len() {
		t.Errorf("photons bring %v, straight light %v", got, want)
	}
	// In raster units straight light also has a highlight. Compare what the
	// film leaves of the photons there: .96 stays without it.
	bare, scene, plain := light(0, false, 0), light(1, true, 1<<17), light(0, true, 1<<17)
	for k := range want {
		if share, left := want[k]/bare[k], .96*scene[k]/plain[k]; mgl32.Abs(share-left) > .02 {
			t.Errorf("channel %d: the film leaves %.3f of straight light and %.3f of the photons", k, share, left)
		}
	}
}
