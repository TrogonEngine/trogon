package render

import (
	"math"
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

// Photons are smoothed over the same patch of floor in every projection.
func TestReferencePhotonProjection(t *testing.T) {
	s := causticStage(t, 96, 96, Config{})
	s.p.Sun = gfx.DirectionalLight{}
	s.put(testscene.QuadMesh(), matte(.8), mgl32.Vec3{}, mgl32.Vec3{5, 1, 5})
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.5, Optics: gfx.MaterialOptics{SolidGlass: true}}
	s.put(testscene.CubeMesh(), glass, mgl32.Vec3{2.4, 1, 0}, mgl32.Vec3{1, .05, 1})
	s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{4, 3, 0}, Intensity: 100, Range: 20, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}}
	c := ReferenceSettings{Samples: 8, DenoisePasses: 1, Bounces: 1, Seed: 7, Centred: true, ResetHistory: true, Caustics: ReferenceCaustics{Photons: 1 << 14, Radius: .06}}
	// The difference between neighbours over the mean.
	grain := func() float64 {
		f := captureCaustics(t, s, c)
		var squares, sum, n float64
		for i, p := range f.Pixels {
			if p.Object != 1 || p.Position.Sub(mgl32.Vec3{.5, 0, 0}).Len() > .5 || i%f.Width == f.Width-1 {
				continue
			}
			d := float64(f.Denoised[i][0] - f.Denoised[i+1][0])
			squares += d * d
			sum += float64(f.Denoised[i][0])
			n++
		}
		return math.Sqrt(squares*n) / sum
	}
	v := &s.p.Views[0]
	v.Proj = mgl32.Mat4{.5, 0, 0, 0, 0, .5, 0, 0, 0, 0, 1. / 200, 0, 0, 0, 1, 1}
	var first float64
	for _, height := range []float32{2, 20, 100} {
		v.View = mgl32.LookAtV(mgl32.Vec3{0, height, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
		g := grain()
		t.Log("parallel view from", height, "grain", g)
		if first == 0 {
			first = g
		}
		if math.Abs(g-first) > .1*first {
			t.Errorf("parallel view from %v: grain %.4f, near the floor %.4f", height, g, first)
		}
	}
	c.Panorama, first = true, 0
	v.Width, v.Height = 256, 128
	v.View = mgl32.LookAtV(mgl32.Vec3{0, 2, 0}, mgl32.Vec3{1, 1, 0}, mgl32.Vec3{0, 1, 0})
	for _, fov := range []float32{.3, 1, 2.5} {
		v.Proj = gfx.PerspectiveReverseZ(fov, 2, .05)
		g := grain()
		t.Log("panorama with field of view", fov, "grain", g)
		if first == 0 {
			first = g
		}
		if math.Abs(g-first) > .02*first {
			t.Errorf("panorama: grain %.4f with a field of view of %v, %.4f with .3", g, fov, first)
		}
	}
}

// Passes of one path cover the pixel like one pass of many.
func TestReferenceOneSample(t *testing.T) {
	s := causticStage(t, 32, 32, Config{})
	s.p.Sun = gfx.DirectionalLight{}
	s.looksDown(2)
	glow := matte(0)
	glow.Emissive = mgl32.Vec3{1, 1, 1}
	s.put(testscene.QuadMesh(), glow, mgl32.Vec3{}, mgl32.Vec3{.313, 1, .313})
	for _, centred := range []bool{false, true} {
		f := captureCaustics(t, s, ReferenceSettings{Samples: 1, DenoisePasses: 16, Centred: centred, Bounces: 1, Seed: 3, ResetHistory: true})
		part := 0
		for _, p := range f.Pixels {
			if p.Emission[0] > .01 && p.Emission[0] < .99 {
				part++
			}
		}
		if (part > 0) == centred {
			t.Errorf("centred %v: %d partly covered pixels", centred, part)
		}
	}
}

func TestReferenceLightSlots(t *testing.T) {
	s := causticStage(t, 32, 32, Config{})
	s.p.Sun = gfx.DirectionalLight{}
	s.looksDown(2)
	s.put(testscene.QuadMesh(), matte(.8), mgl32.Vec3{}, mgl32.Vec3{5, 1, 5})
	w := mgl32.Vec3{1, 1, 1}
	s.p.Lights = []gfx.Light{
		{Position: mgl32.Vec3{60, 1.5, 0}, Intensity: .3, Range: 2, Color: w},
		{Position: mgl32.Vec3{0, 1.5, 0}, Intensity: 30, Range: 8, Color: w, Shadows: true},
	}
	for _, scene := range []bool{false, true} {
		f := captureCaustics(t, s, ReferenceSettings{Samples: 1, Bounces: 1, Scene: scene, ResetHistory: true})
		p := f.Pixels[16*32+16]
		var lit []int
		for k, id := range f.LightSlots {
			if p.LightMask&(1<<k) != 0 {
				lit = append(lit, id)
			}
		}
		if len(lit) != 1 || lit[0] != 1 {
			t.Errorf("scene %v: lights %v shine on the floor, want only 1", scene, lit)
		}
	}
}
