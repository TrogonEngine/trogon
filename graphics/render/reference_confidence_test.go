package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"math"
	"math/rand/v2"
	"testing"
)

func TestConfidenceCoverage(t *testing.T) {
	// The shared random term models one map used by all 32 paths.
	const repeats, passes, cycles = 4000, 16, 32
	r := rand.New(rand.NewPCG(97, 1901))
	var predicted, actual, effective float64
	var hits int
	for range repeats {
		var m confidenceMoments
		for j := range passes {
			shared := r.NormFloat64()
			var sum, squares float64
			for range cycles {
				v := r.NormFloat64()
				sum += v
				squares += v * v
			}
			m.add(mgl32.Vec3{float32(shared + sum/cycles)}, mgl32.Vec3{float32((squares - sum*sum/cycles) / (cycles - 1))}, cycles, j+1)
		}
		c := m.estimate(passes)
		v := float64(c.Variance[0])
		predicted += v
		actual += float64(m.mean[0] * m.mean[0])
		effective += float64(c.Effective)
		// Two-sided Student interval with 15 degrees of freedom.
		if math.Abs(float64(m.mean[0])) <= 2.13145*math.Sqrt(v) {
			hits++
		}
	}
	coverage := float64(hits) / repeats
	t.Logf("variance predicted %.6f actual %.6f, effective %.3f of %d, 95%% coverage %.4f", predicted/repeats, actual/repeats, effective/repeats, passes*cycles, coverage)
	if !(math.Abs(predicted/actual-1) < .07 && coverage > .93 && coverage < .97 && effective/repeats > 25 && effective/repeats < 40) {
		t.Fatal("miscalibrated groups")
	}
}

func TestConfidenceMaps(t *testing.T) {
	s := referenceCausticStage(t)
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.5, Optics: gfx.MaterialOptics{SolidGlass: true, AbbeNumber: 12}}
	s.put(shapes.SphereMesh(24, 48), glass, mgl32.Vec3{1.4, .95, 0}, mgl32.Vec3{.8, .8, .8})
	const passes = 6
	c := ReferenceSettings{Samples: 8, Bounces: 1, Seed: 7, Centred: true, ResetHistory: true, DenoisePasses: passes, Confidence: true, Caustics: ReferenceCaustics{Photons: 1 << 14, Radius: .12}}
	frame := captureCaustics(t, s, c)
	c.DenoisePasses = 0
	c.Confidence = false
	manual := make([]float64, len(frame.Pixels))
	for range passes {
		f := captureCaustics(t, s, c)
		for i, p := range f.Pixels {
			d := float64(p.Beauty()[0] - frame.Pixels[i].Beauty()[0])
			manual[i] += d * d / (passes * (passes - 1))
		}
		c.Seed += 0x9e3779b9
	}
	var measured, estimated float64
	var active int
	for i, p := range frame.Confidence {
		if manual[i] < 1e-7 {
			continue
		}
		if !(p.Effective >= passes-.001 && p.Effective < passes+.01) {
			t.Fatal("shared photon samples treated as independent", i, p)
		}
		active++
		measured += manual[i]
		estimated += float64(p.Variance[0])
	}
	t.Logf("%d noisy pixels, 48 paths sharing 6 maps, estimated %.7f vs measured %.7f", active, estimated, measured)
	if !(active > 100 && math.Abs(estimated/measured-1) < 1e-4) {
		t.Fatal("bad shared variance")
	}
}
