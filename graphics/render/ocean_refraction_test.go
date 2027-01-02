package render

import (
	"bytes"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

// Use the grid density, refraction field and wind of Harbor's high preset.
// The terrain is analytic so the engine benchmark needs no game assets.
func coastalOcean(t testing.TB, workers int) (*Ocean, OceanFrame) {
	t.Helper()
	return coastalTestScene(t, OceanConfig{Grid: 176, Radius: 180, Amplitude: .151, WindAngle: 1.2740903, Workers: workers})
}

func coastalTestScene(t testing.TB, cfg OceanConfig) (*Ocean, OceanFrame) {
	t.Helper()
	r, d := newRenderer(t, null.Config{}, Config{})
	t.Cleanup(func() { closeAll(t, r, d) })
	o, err := r.NewOcean(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := o.Close(); err != nil {
			t.Error(err)
		}
	})
	const n = 161
	cells := make([]WaterCell, n*n)
	for i := range cells {
		x, z := float32(i%n-80), float32(i/n-94)
		depth := min(8, .4+.003*(x*x+z*z))
		cells[i] = WaterCell{Bed: -depth, Depth: depth}
	}
	h, err := NewCatchment(mgl32.Vec2{-80, -128}, 1, n, cells)
	if err != nil {
		t.Fatal(err)
	}
	field, err := o.Refract(h)
	if err != nil {
		t.Fatal(err)
	}
	return o, OceanFrame{Center: mgl32.Vec3{0, 0, -34}, Refraction: field, Wakes: wakeSequence()[:1]}
}

// Compare the exact uploaded floats, including normals, foam and hull
// contact, to a single-worker ocean that always resamples the field.
func TestRefractionGridInvalidation(t *testing.T) {
	o, f := coastalOcean(t, 6)
	reference, _ := coastalOcean(t, 1)
	f.Bed = func(x, z float32) float32 { return -.5 + x*.03 + z*.01 }
	f.Waterline = func(x, z float32) float32 { return x - z - 34 }
	var p gfx.FramePacket
	for frame := range 14 {
		switch frame {
		case 3:
			f.Center[0] += .25
		case 6:
			f.Refraction.Min[1] -= 1
		case 9:
			replacement := *f.Refraction
			replacement.delay = make([][waveCount]float32, len(f.Refraction.delay))
			f.Refraction = &replacement
		case 12:
			f.Refraction = nil
		}
		f.Seconds += .125
		f.Calm = float32(frame) / 14
		f.Wakes[0].Age += .01
		f.Origin[1] += .05
		f.Center[1] += .01
		reference.refraction = refractionGrid{}
		for _, ocean := range []*Ocean{o, reference} {
			p.Reset()
			if err := ocean.Append(&p, f); err != nil {
				t.Fatal(err)
			}
		}
		if want := frame < 12 && frame%3 != 0; o.refraction.ready != want {
			t.Fatalf("frame %d: cache ready=%t, want %t", frame, o.refraction.ready, want)
		}
		if !bytes.Equal(o.data, reference.data) {
			t.Fatalf("frame %d: stale or inconsistent wave data", frame)
		}
	}
	if o.refraction.bends != nil || o.refraction.field != nil {
		t.Fatal("disabled refraction retained its grid")
	}
}

func TestRefractionGridMemoryLimit(t *testing.T) {
	var g refractionGrid
	f := OceanFrame{Refraction: &WaveRefraction{}}
	for range 3 {
		g.prepare(f, 513)
	}
	if g.bends != nil || g.field != nil {
		t.Fatal("oversized grid was retained")
	}
}

func BenchmarkCoastalOcean(b *testing.B) {
	for _, tc := range []struct {
		name    string
		workers int
		moving  bool
	}{{"fixed", 1, false}, {"parallel", 6, false}, {"moving", 6, true}} {
		b.Run(tc.name, func(b *testing.B) {
			o, f := coastalOcean(b, tc.workers)
			var p gfx.FramePacket
			b.ReportAllocs()
			for b.Loop() {
				p.Reset()
				f.Seconds += 1.0 / 60
				if tc.moving {
					f.Center[0] += .002
				}
				if err := o.Append(&p, f); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
