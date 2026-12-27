package render

import (
	"math"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/testscene"
)

// A small reflector behind the camera lights a distant wall through
// an opening. The baffle hides the lamp but leaves part of the reflector
// visible. Only the two-bounce estimate contributes in the measured area.
func TestReferenceBidirectional(t *testing.T) {
	s := causticStage(t, 48, 32, Config{HardwareRayQueries: true})
	panel := func(color, x, y, z, w, h float32) {
		s.put(testscene.CubeMesh(), matte(color), mgl32.Vec3{x, y, z}, mgl32.Vec3{w, h, .005})
	}
	panel(.8, 0, 0, -4, 5, 4)
	panel(.85, 0, 0, .42, .42, .42)
	for _, sign := range []float32{-1, 1} {
		panel(0, 3.34*sign, 0, .1, 3, 5)
		panel(0, 0, 3.34*sign, .1, .34, 3)
	}
	panel(0, 0, 0, .065, .14, .14)
	s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{0, 0, .23}, Color: mgl32.Vec3{1, 1, 1}, Intensity: 3, Range: 8, Shadows: true}}
	type result struct {
		mean, noise float64
		elapsed     time.Duration
	}
	var sources ReferenceSources
	measure := func(connect bool, samples int) result {
		var frames [2]*ReferenceFrame
		start := time.Now()
		for i := range frames {
			cfg := ReferenceSettings{Bidirectional: connect, Samples: samples, Bounces: 2, Seed: uint32(35001*i + 11), Centred: true, LightGroups: []ReferenceLightGroup{{Name: "lamp", Lights: []int{0}}}}
			cfg.Sources = sources
			f, err := s.r.TraceReference(t.Context(), s.p, cfg)
			if err != nil {
				t.Fatal(err)
			}
			frames[i] = f
		}
		var energy, noise, group float64
		for i, p := range frames[0].Pixels {
			x, y := float64(p.Indirect[0]), float64(frames[1].Pixels[i].Indirect[0])
			energy += .5 * (x + y)
			noise += .5 * (x - y) * (x - y)
			group += math.Abs(float64(frames[0].LightLayers[0].Pixels[i][0] - p.Direct[0] - p.Indirect[0]))
		}
		n := float64(len(frames[0].Pixels))
		r := result{energy / n, math.Sqrt(noise / n), time.Since(start)}
		t.Logf("connected %v, %d paths: %.7g mean %.7g RMS in %v, layer error %.7g", connect, samples, r.mean, r.noise, r.elapsed, group/n)
		if group/n > 1e-5 {
			t.Error("disagreement with light group")
		}
		return r
	}
	measure(true, 4)
	measure(false, 4)
	a := measure(false, 512)
	b := measure(true, 512)
	if !(a.mean > .001 && math.Abs(b.mean/a.mean-1) < .08 && b.noise < .5*a.noise) {
		t.Error("incorrect energy or missing variance reduction")
	}
	// Compare at the measured cost of the camera-only run.
	if b.elapsed > 0 {
		matched := max(16, min(1024, int(512*a.elapsed/b.elapsed)))
		m := measure(true, matched)
		if !(m.noise < a.noise && math.Abs(m.mean/a.mean-1) < .12) {
			t.Error("poor convergence at matched cost")
		}
	}
	// The sky proposal also competes with the lamp for the same paths.
	s.p.Environment.IBL = bakedSky(16, .1)
	s.p.Environment.Intensity = 1e-6
	sources.Sky = true
	if m := measure(true, 256); !(math.Abs(m.mean/b.mean-1) < .04) {
		t.Error("sky mixture changed lamp energy")
	}
	s.p.Instances[6].Transform = mgl32.Translate3D(0, 0, .065).Mul4(mgl32.Scale3D(.5, .5, .005))
	if m := measure(true, 16); !(m.mean < .00001) {
		t.Error("light crossed the closed aperture")
	}
}
