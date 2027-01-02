package render

import (
	"math"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// The camera faces a wall lit through a 56 cm opening behind it.
// Compare independent and guided estimates with identical path budgets.
// Average raw frames in float64 to exclude both denoisers.
func TestPathGuiding(t *testing.T) {
	const w, h = 128, 80
	s := causticStage(t, w, h, Config{})
	box := func(material gfx.MaterialParams, x, y, z, sx, sy float32) {
		s.put(shapes.CubeMesh(), material, mgl32.Vec3{x, y, z}, mgl32.Vec3{sx, sy, .01})
	}
	box(matte(.75), 0, 0, -4, 6, 5)
	outside := matte(0)
	outside.Emissive = mgl32.Vec3{12, 12, 12}
	box(outside, 0, 0, .24, 6, 6)
	for _, sign := range []float32{-1, 1} {
		box(matte(0), sign*3.28, 0, .1, 3, 6)
		box(matte(0), 0, sign*3.28, .1, .28, 3)
	}
	box(matte(0), 5, 0, .04, .4, .4)
	mode := &s.p.Environment.LightTracing
	*mode = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 1, NoFilter: true, History: 1}
	s.traced(gfx.TracedFull, 1)
	const blocks = w * h / 64
	add := func(dst []float64) {
		for i, p := range s.hdr() {
			j := i%w/8 + (i/w/8)*(w/8)
			dst[j] += float64(p[0]) / 64
		}
	}
	total := func(a []float64) float64 {
		sum := 0.
		for _, x := range a {
			sum += x
		}
		return sum
	}
	// Long independent trace, using block means for the small aperture.
	ref := make([]float64, blocks)
	for range 512 {
		s.p.Frame++
		s.finish()
		add(ref)
	}
	for i := range ref {
		ref[i] /= 512
	}
	if total(ref) < 1 {
		t.Fatal("room is dark", total(ref))
	}
	type reading struct {
		frames    int
		gpu       time.Duration
		bias, err float64
	}
	run := func(guide, replay bool) reading {
		mode.Guiding, mode.IndirectReuse = guide, replay
		s.p.Views[0].Lens.Cut = true
		var got reading
		sum := make([]float64, blocks)
		var elapsed time.Duration
		for n := 1; n <= 128; n++ {
			s.p.Frame++
			samples, err := s.r.ProfileFrame(s.p)
			if err != nil {
				t.Fatal(err)
			}
			s.p.Views[0].Lens.Cut = false
			for _, pass := range samples {
				if pass.Name == "path" {
					elapsed += pass.GPU
				}
			}
			add(sum)
			sq, norm := 0., 0.
			for i, x := range sum {
				d := x/float64(n) - ref[i]
				sq += d * d
				norm += ref[i] * ref[i]
			}
			got.err = math.Sqrt(sq / norm)
			if got.frames == 0 && got.err < .22 {
				got.frames = n
				got.gpu = elapsed
			}
		}
		got.bias = total(sum)/(128*total(ref)) - 1
		t.Logf("guiding %v replay %v, 22%% RMS in %d frames (%v path GPU), final RMS %.5f bias %.5f", guide, replay, got.frames, got.gpu, got.err, got.bias)
		return got
	}
	a, b := run(false, false), run(true, false)
	if !(a.frames > 0 && b.frames > 0 && b.frames < a.frames && math.Abs(b.bias) < .06 && b.err < a.err) {
		t.Error("window guidance failed")
	}
	both := run(true, true)
	if !(math.Abs(both.bias) < .08 && both.err < a.err) {
		t.Error("guided replay")
	}
	s.p.Instances[6].Transform = mgl32.Translate3D(0, 0, .04).Mul4(mgl32.Scale3D(.4, .4, .01))
	for range 3 {
		s.p.Frame++
		s.finish()
		dark := make([]float64, blocks)
		add(dark)
		ratio := total(dark) / total(ref)
		t.Logf("closed window residual %.7g", ratio)
		if !(ratio < .001) {
			t.Error("guide leaked stale light")
		}
	}
}
