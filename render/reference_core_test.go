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
