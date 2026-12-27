package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/render/testscene"
)

func TestReferenceAdaptive(t *testing.T) {
	s := referenceCausticStage(t)
	s.put(testscene.SphereMesh(16, 32), matte(.2), mgl32.Vec3{0, .9, 0}, mgl32.Vec3{.9, .9, .9})
	for _, spectral := range []bool{false, true} {
		batch := 1
		if spectral {
			batch = 16
		}
		c := ReferenceSettings{Samples: 16 * batch, Bounces: 1, Spectral: spectral, Seed: 77, ResetHistory: true}
		fixed := captureCaustics(t, s, c)
		if fixed.SampleCounts != nil {
			t.Fatal("counts allocated when disabled")
		}
		c.Adaptive = .001
		raw := captureCaustics(t, s, c)
		c.DenoisePasses = 1
		filtered := captureCaustics(t, s, c)
		var full, cheap int
		var energy, reference float64
		for i, n := range raw.SampleCounts {
			if n%uint32(batch) != 0 || n < uint32(12*batch) || n > uint32(c.Samples) || filtered.SampleCounts[i] != n {
				t.Fatal("invalid paths", i, n)
			}
			a, b := raw.Pixels[i].Beauty(), fixed.Pixels[i].Beauty()
			if a != filtered.Pixels[i].Beauty() || math.IsNaN(float64(filtered.Denoised[i].Len())) {
				t.Fatal("invalid filtered result", i)
			}
			if n == uint32(c.Samples) {
				full++
				if a != b {
					t.Fatal("full budget changed", i, a, b)
				}
			} else {
				cheap++
			}
			energy += float64(a.Len())
			reference += float64(b.Len())
		}
		if cheap == 0 || full == 0 || reference == 0 || !(math.Abs(energy/reference-1) < .003) {
			t.Fatalf("spectral=%v, %d cheap, %d full, energy %f vs %f", spectral, cheap, full, energy, reference)
		}
		t.Logf("spectral=%v reduced %d, full %d, energy ratio %.6f", spectral, cheap, full, energy/reference)
		c.Samples = 2 * batch
		c.DenoisePasses = 2
		c.Scene = true
		short := captureCaustics(t, s, c)
		for i, n := range short.SampleCounts {
			if n != uint32(c.Samples*2) {
				t.Fatal("short or multipass", i, n)
			}
		}
	}
}
