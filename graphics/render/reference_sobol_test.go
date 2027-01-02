package render

import (
	"encoding/binary"
	"math"
	"math/bits"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestSobolStrata(t *testing.T) {
	table := referenceSobol()
	read := func(i, d int) uint16 {
		return bits.Reverse16(binary.LittleEndian.Uint16(table[4*i*sobolPairs+2*d:]))
	}
	for depth := 1; depth <= 10; depth++ {
		for dim := range 2 * sobolPairs {
			var used [1024]bool
			for i := range 1 << depth {
				bin := read(i, dim) >> (16 - depth)
				if used[bin] {
					t.Fatal("repeated Sobol stratum", depth, dim, bin)
				}
				used[bin] = true
			}
		}
		// Every dyadic rectangle of area 1/N in the pixel pair has one point.
		for split := 1; split < depth; split++ {
			var used [1024]bool
			for i := range 1 << depth {
				bin := ((read(i, 0) >> (16 - split)) << (depth - split)) | (read(i, 1) >> (16 - depth + split))
				if used[bin] {
					t.Fatal("repeated Sobol pixel cell", depth, split, bin)
				}
				used[bin] = true
			}
		}
	}
}

// View a moving ceiling panel in a glossy floor. Compare both the
// per-frame error and the change in error relative to a dense sequence.
func TestReferenceSobol(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := causticStage(t, 48, 48, Config{HardwareRayQueries: true})
	s.looksDown(6)
	s.p.Sun = gfx.DirectionalLight{}
	white := mgl32.Vec4{1, 1, 1, 1}
	s.put(shapes.QuadMesh(), gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .62}, mgl32.Vec3{}, mgl32.Vec3{6, 1, 6})
	s.put(shapes.CubeMesh(), gfx.MaterialParams{BaseColor: white, Emissive: mgl32.Vec3{10, 6, 1}}, mgl32.Vec3{0, 7, 0}, mgl32.Vec3{1.5, .01, .75})
	trace := func(frame int, seed uint32, n int, sobol bool) *ReferenceFrame {
		s.p.Instances[1].Transform[12] = float32(frame) * .25
		return captureCaustics(t, s, ReferenceSettings{Sobol: sobol, Samples: n, Bounces: 2, Seed: seed, ResetHistory: true})
	}
	ref := [2]*ReferenceFrame{trace(0, 315, 1024, true), trace(1, 719, 1024, true)}
	var spatial, temporal, energy [2]float64
	var want float64
	for mode := range 2 {
		for seed := range 8 {
			var last []mgl32.Vec3
			for frame, r := range ref {
				f := trace(frame, uint32(101*seed+17*frame), 32, mode == 1)
				current := make([]mgl32.Vec3, len(f.Pixels))
				for i, pixel := range f.Pixels {
					current[i] = pixel.Beauty().Sub(r.Pixels[i].Beauty())
					spatial[mode] += float64(current[i].LenSqr())
					energy[mode] += float64(pixel.Beauty()[0])
					if mode == 0 {
						want += float64(r.Pixels[i].Beauty()[0])
					}
					if last != nil {
						temporal[mode] += float64(current[i].Sub(last[i]).LenSqr())
					}
				}
				last = current
			}
		}
	}
	t.Logf("Sobol/hash RMS spatial %.4f temporal %.4f, energy vs dense %.4f/%.4f", math.Sqrt(spatial[1]/spatial[0]), math.Sqrt(temporal[1]/temporal[0]), energy[1]/want, energy[0]/want)
	if !(want > 0 && spatial[1] < spatial[0] && temporal[1] < temporal[0] && math.Abs(energy[1]/want-1) < .05) {
		t.Fatal("Sobol missed the ceiling panel or failed to reduce error")
	}
	c := ReferenceSettings{Sobol: true, Samples: 256, Spectral: true, Adaptive: .03, Bounces: 2, Seed: 49, ResetHistory: true}
	full := captureCaustics(t, s, c)
	c.FirstRow, c.RowCount = 17, 3
	strip := captureCaustics(t, s, c)
	for i, pixel := range strip.Pixels {
		j := 17*48 + i
		if pixel.Beauty() != full.Pixels[j].Beauty() || strip.SampleCounts[i] != full.SampleCounts[j] || strip.SampleCounts[i]%16 != 0 {
			t.Fatal("spectral strip diverged", i)
		}
	}
}
