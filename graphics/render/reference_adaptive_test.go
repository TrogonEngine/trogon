package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A mirror above the camera reflects a sliver of neon on the floor.
// An empty initial pilot need not mean the reflected pixel is black.
func TestReferenceAdaptiveHighlight(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := causticStage(t, 32, 32, Config{HardwareRayQueries: true})
	s.looksDown(1)
	s.p.Sun = gfx.DirectionalLight{}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0, 3.5, 0}, mgl32.Vec3{0, 0, -1})
	white := mgl32.Vec4{1, 1, 1, 1}
	s.put(shapes.QuadMesh(), gfx.MaterialParams{BaseColor: white, Metallic: 1}, mgl32.Vec3{0, 3.5, 0}, mgl32.Vec3{4, 1, 4})
	s.put(shapes.QuadMesh(), gfx.MaterialParams{BaseColor: white, Emissive: mgl32.Vec3{40, 0, 0}}, mgl32.Vec3{.07, 0, 0}, mgl32.Vec3{.003, 1, 4})
	var caught, bright int
	var missed, fixedMissed [2]int
	var energy, fixedEnergy [2]float64
	dense := captureCaustics(t, s, ReferenceSettings{Samples: 1024, Bounces: 2, Seed: 71, Sobol: true, ResetHistory: true})
	var reference float64
	for seed := range 8 {
		trace := func(n int, tolerance float32) *ReferenceFrame {
			return captureCaustics(t, s, ReferenceSettings{Samples: n, Bounces: 2, Adaptive: tolerance, Seed: uint32(1103*seed + 19), ResetHistory: true})
		}
		initial, validated, full, adaptive := trace(16, 0), trace(24, 0), trace(64, 0), trace(64, .25)
		for i, n := range adaptive.SampleCounts {
			if initial.Pixels[i].Beauty()[0] < .01 && validated.Pixels[i].Beauty()[0] > .1 {
				caught++
				if n != 64 || adaptive.Pixels[i].Beauty() != full.Pixels[i].Beauty() {
					t.Fatal("validation missed a bright outlier", seed, i, n)
				}
			}
		}
		sobol := captureCaustics(t, s, ReferenceSettings{Samples: 64, Bounces: 2, Adaptive: .25, Sobol: true, Seed: uint32(1103*seed + 19), ResetHistory: true})
		for mode, frame := range []*ReferenceFrame{adaptive, sobol} {
			var total int
			for _, n := range frame.SampleCounts {
				total += int(n)
			}
			// Split the fixed render between adjacent integer budgets to
			// match the total number of traced paths exactly.
			pixels := len(full.Pixels)
			low := trace(total/pixels, 0)
			high := low
			if total%pixels != 0 {
				high = trace(total/pixels+1, 0)
			}
			for i, px := range dense.Pixels {
				fixed := low
				if (i*397+seed*53)%pixels < total%pixels {
					fixed = high
				}
				a, b, c := frame.Pixels[i].Beauty()[0], fixed.Pixels[i].Beauty()[0], px.Beauty()[0]
				if c > .1 {
					if mode == 0 {
						bright++
					}
					if a < .01 {
						missed[mode]++
					}
					if b < .01 {
						fixedMissed[mode]++
					}
				}
				energy[mode] += float64(a)
				fixedEnergy[mode] += float64(b)
				if mode == 0 {
					reference += float64(c)
				}
			}
		}
	}
	for mode := range 2 {
		t.Logf("Sobol=%v, validation caught %d initial hash misses, missed adaptive/fixed %d/%d of %d, energy ratios %.4f/%.4f", mode == 1, caught, missed[mode], fixedMissed[mode], bright, energy[mode]/reference, fixedEnergy[mode]/reference)
		if !(caught > 0 && math.Abs(energy[mode]/reference-1) < .12 && missed[mode] <= fixedMissed[mode]+bright/20) || mode == 1 && missed[mode] >= fixedMissed[mode] {
			t.Fatal("lost reflected filament")
		}
	}
}

func TestReferenceAdaptive(t *testing.T) {
	s := referenceCausticStage(t)
	s.put(shapes.SphereMesh(16, 32), matte(.2), mgl32.Vec3{0, .9, 0}, mgl32.Vec3{.9, .9, .9})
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
