package binaural

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/trogonengine/trogon/mixer/audio3d"
)

// testBank returns responses of uneven length spread around the listener.
func testBank(rng *rand.Rand, directions, taps int) []Response {
	bank := make([]Response, directions)
	for i := range bank {
		n := taps
		if i%3 == 2 {
			n = 1 + rng.IntN(taps)
		}
		r := Response{
			Azimuth: (rng.Float64()*2 - 1) * math.Pi, Elevation: (rng.Float64() - .5) * math.Pi,
			Left: make([]float32, n), Right: make([]float32, n),
		}
		for k := range r.Left {
			r.Left[k], r.Right[k] = rng.Float32()*2-1, rng.Float32()*2-1
		}
		bank[i] = r
	}
	return bank
}

func benchmarkMix(b *testing.B, r audio3d.Renderer) {
	rng := rand.New(rand.NewPCG(1, 2))
	noise, silence := make([]float32, 128), make([]float32, 128)
	for i := range noise {
		noise[i] = rng.Float32()*2 - 1
	}
	dst := make([]float32, 256)
	for _, c := range []struct {
		name   string
		mono   []float32
		moving bool
	}{{"steady", noise, false}, {"moving", noise, true}, {"silence", silence, false}} {
		b.Run(c.name, func(b *testing.B) {
			r.Reset()
			cue := audio3d.Cue{Azimuth: 1, Elevation: .2, Gain: .5}
			_ = r.Mix(dst, noise, cue)
			for range 100 {
				_ = r.Mix(dst, c.mono, cue)
			}
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				if c.moving {
					cue.Azimuth = 3 * math.Sin(float64(i)*.01)
					cue.Gain = .5 + .25*math.Cos(float64(i)*.01)
				}
				if i%64 == 0 {
					clear(dst) // keep the sum finite
				}
				_ = r.Mix(dst, c.mono, cue)
			}
		})
	}
}

func BenchmarkHeadphones(b *testing.B) {
	h, err := New(48000)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("now", func(b *testing.B) { benchmarkMix(b, h) })
	b.Run("reference", func(b *testing.B) { benchmarkMix(b, newRefHeadphones(48000)) })
}

func BenchmarkMeasured(b *testing.B) {
	bank := testBank(rand.New(rand.NewPCG(3, 4)), 187, 128)
	h, err := NewMeasured(bank)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("now", func(b *testing.B) { benchmarkMix(b, h) })
	b.Run("reference", func(b *testing.B) { benchmarkMix(b, newRefMeasured(bank)) })
}
