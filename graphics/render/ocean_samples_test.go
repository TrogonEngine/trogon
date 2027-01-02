package render

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Publish the same CPU-side wave snapshot used by the GPU path without
// requiring a graphics adapter for these sampling tests.
func sampleSurface(t testing.TB, o *Ocean, f OceanFrame) {
	t.Helper()
	var p gfx.FramePacket
	o.refraction.prepare(f, len(o.axis))
	if err := o.Append(&p, f); err != nil {
		t.Fatal(err)
	}
	o.surface.set(o, f)
	if len(o.surface.bends) == 0 {
		t.Fatal("missing refraction")
	}
	o.resetPoints()
}

func TestSwellPoints(t *testing.T) {
	o, f := coastalOcean(t, 1)
	for frame := range 3 {
		f.Seconds = float64(frame) * .31
		f.Center[0] = float32(frame) * .13
		sampleSurface(t, o, f)
		ref := *o
		ref.points = nil
		check := func(x, z float32) {
			want, ok := ref.HeightAt(x, z)
			for range 2 {
				got, hit := o.HeightAt(x, z)
				if got != want || hit != ok {
					t.Fatalf("frame %d (%v,%v) got %v,%v want %v,%v", frame, x, z, got, hit, want, ok)
				}
			}
		}
		for j := -30; j <= 30; j++ {
			for i := -30; i <= 30; i++ {
				check(float32(i)*1.23, f.Center[2]+float32(j)*1.9)
			}
		}
		check(999, 999)
		// A second reader must still be able to sample independently.
		o.points.mu.Lock()
		check(0, -34)
		o.points.mu.Unlock()
		if o.points.keys == [len(o.points.keys)]int{} {
			t.Fatal("no cached vertices")
		}
	}
}

func BenchmarkSwellPoints(b *testing.B) {
	o, f := coastalOcean(b, 1)
	sampleSurface(b, o, f)
	for _, mode := range []string{"recompute", "reuse"} {
		b.Run(mode, func(b *testing.B) {
			if mode == "recompute" {
				o.points = nil
			} else {
				o.resetPoints()
			}
			b.ReportAllocs()
			for b.Loop() {
				if mode == "reuse" {
					o.resetPoints()
				}
				for hull := range 4 {
					for _, x := range [...]float32{-1, 1} {
						for _, z := range [...]float32{-2, 2} {
							if _, ok := o.HeightAt(float32(hull)*5+x, -34+z); !ok {
								b.Fatal("no water")
							}
						}
					}
				}
			}
		})
	}
}
