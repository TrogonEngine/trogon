package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A partition hides a point lamp from the left half of the back wall.
// Compare independent bounces with replay on that wall. A single frame
// of colour history keeps the test independent of the temporal filter.
func TestPathIndirectReuse(t *testing.T) {
	const w, h = 112, 80
	s := causticStage(t, w, h, Config{})
	indirectRoom(s)
	s.p.Instances = s.p.Instances[:6]
	s.put(shapes.CubeMesh(), matte(.75), mgl32.Vec3{0, 0, -5.8}, mgl32.Vec3{.08, 2, 1.35})
	source := mgl32.Vec3{1.25, .6, -5.3}
	s.p.Lights[0].Position = source
	s.p.Lights[0].Intensity = 5
	s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{5, 5, -5}, mgl32.Vec3{.25, .25, .25})
	c := &s.p.Environment.LightTracing
	*c = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 2, NoReuse: true, NoFilter: true, History: 1}
	s.traced(gfx.TracedFull, 1)
	sample := func() []float64 {
		s.p.Frame++
		s.finish()
		px := s.hdr()
		out := make([]float64, 0, 16*36)
		for y := 22; y < 58; y++ {
			for x := 38; x < 54; x++ {
				p := px[y*w+x]
				out = append(out, float64(p[0]+p[1]+p[2])/3)
			}
		}
		return out
	}
	avg := func(v []float64) float64 {
		var sum float64
		for _, x := range v {
			sum += x
		}
		return sum / float64(len(v))
	}
	ref := make([]float64, 16*36)
	for range 384 {
		for j, x := range sample() {
			ref[j] += x / 384
		}
	}
	base := avg(ref)
	if !(base > 0.001) {
		t.Fatal("unlit control", base)
	}
	measure := func(reuse bool) (bias, variance float64) {
		c.IndirectReuse = reuse
		sample()
		var sum, err float64
		for range 96 {
			for i, x := range sample() {
				sum += x
				err += (x - ref[i]) * (x - ref[i])
			}
		}
		n := float64(96 * len(ref))
		return sum/(n*base) - 1, err / n
	}
	a, v := measure(false)
	b, u := measure(true)
	t.Logf("wall %.6f, independent and replay bias %.5f %.5f, MSE %.7g %.7g, ratio %.4f", base, a, b, v, u, u/v)
	if !(math.Abs(b) < .06 && u < .88*v) {
		t.Error("indirect replay changed energy or did not reduce noise")
	}
	s.p.Instances[7].Transform = mgl32.Translate3D(source[0], source[1], source[2]).Mul4(mgl32.Scale3D(.25, .25, .25))
	dark := avg(sample())
	t.Logf("first frame after enclosing the lamp %.7g", dark)
	if !(dark < .005*base) {
		t.Fatal("stale indirect light")
	}
}
