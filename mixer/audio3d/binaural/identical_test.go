package binaural

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/trogonengine/trogon/mixer/audio3d"
)

// sameSample compares bits, except that any NaN equals any other: which of
// two NaNs survives an addition depends on register allocation.
func sameSample(a, b float32) bool {
	return math.Float32bits(a) == math.Float32bits(b) || a != a && b != b
}

func randomCue(rng *rand.Rand, last audio3d.Cue) audio3d.Cue {
	zero := math.Copysign(0, rng.Float64()-.5)
	random := audio3d.Cue{
		Azimuth: (rng.Float64()*2 - 1) * math.Pi, Elevation: (rng.Float64() - .5) * math.Pi, Gain: rng.Float64() * 2,
	}
	switch rng.IntN(16) {
	case 0:
		return random
	case 1: // a small step
		return audio3d.Cue{
			Azimuth:   max(-math.Pi, min(math.Pi, last.Azimuth+rng.Float64()*.02-.01)),
			Elevation: last.Elevation, Gain: last.Gain,
		}
	case 2:
		last.Gain = rng.Float64()
	case 3:
		last.Gain = 0
	case 4:
		return audio3d.Cue{Azimuth: zero, Elevation: zero, Gain: 1}
	case 5: // the longest delay, at either ear
		return audio3d.Cue{Azimuth: math.Copysign(math.Pi/2, zero), Gain: 1}
	case 6:
		return audio3d.Cue{Azimuth: math.Copysign(1e-300, zero), Gain: math.MaxFloat32}
	case 7:
		return audio3d.Cue{Azimuth: math.NaN(), Gain: 1}
	}
	return last // most blocks keep their cue
}

func randomInput(rng *rand.Rand, x []float32, kind int) {
	for i := range x {
		switch kind {
		case 0:
			x[i] = rng.Float32()*2 - 1
		case 1:
			x[i] = 0
		case 2:
			x[i] = float32(math.Copysign(0, rng.Float64()-.5))
		case 3: // sparse impulses
			x[i] = 0
			if rng.IntN(40) == 0 {
				x[i] = rng.Float32()*2 - 1
			}
		case 4: // subnormal and huge
			x[i] = math.Float32frombits(rng.Uint32() & 0x807fffff)
			if rng.IntN(4) == 0 {
				x[i] = math.MaxFloat32 * (rng.Float32()*2 - 1)
			}
		case 5: // not valid PCM
			x[i] = rng.Float32()
			if rng.IntN(60) == 0 {
				x[i] = [3]float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1))}[rng.IntN(3)]
			}
		}
	}
}

// compare feeds both renderers the same random calls.
func compare(t *testing.T, rng *rand.Rand, name string, got, want audio3d.Renderer, calls int) {
	t.Helper()
	sizes := []int{0, 1, 2, 3, 4, 5, 31, 64, 127, 128, 128, 128, 129, 256, 480, 1000}
	cue := audio3d.Cue{Gain: 1}
	kind := 0
	for call := range calls {
		if rng.IntN(8) == 0 {
			kind = rng.IntN(5)
		}
		if rng.IntN(100) == 0 {
			kind = 5
		}
		if kind == 5 && rng.IntN(4) == 0 || rng.IntN(150) == 0 {
			got.Reset()
			want.Reset()
			kind = rng.IntN(5)
		}
		n := sizes[rng.IntN(len(sizes))]
		x := make([]float32, n)
		randomInput(rng, x, kind)
		a := make([]float32, 2*n)
		if rng.IntN(2) == 0 {
			for i := range a {
				a[i] = [4]float32{0, float32(math.Copysign(0, -1)), .25, -1e-40}[rng.IntN(4)]
			}
		}
		if rng.IntN(50) == 0 {
			a = append(a, 1)
		}
		b := append([]float32(nil), a...)
		c := randomCue(rng, cue)
		if c.Valid() {
			cue = c
		}
		if e, f := got.Mix(a, x, c), want.Mix(b, x, c); e != f {
			t.Fatal(name, call, e, f)
		}
		for i := range a {
			if !sameSample(a[i], b[i]) {
				t.Fatalf("%s: call %d (input %d, %d frames, %+v), sample %d: %x, want %x", name, call, kind, n, c, i, a[i], b[i])
			}
		}
	}
}

func TestHeadphonesMatchReference(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	rates := []int{8000, 11025, 22050, 44100, 48000, 96000, 192000, 384000}
	for range 24 {
		rates = append(rates, 8000+rng.IntN(376001))
	}
	for _, rate := range rates {
		got, want := newHead(t, rate), newRefHeadphones(rate)
		if got.TailFrames() != want.TailFrames() {
			t.Fatal("tail", rate)
		}
		compare(t, rng, fmt.Sprint(rate, " Hz"), got, want, 800)
		for ch := range got.filter {
			if a, b := got.filter[ch], want.filter[ch]; a != b && (a == a || b == b) {
				t.Fatal("filter", rate, a, b)
			}
		}
	}
}

// A voice that has gone silent takes a shortcut; it must hold the same state
// when sound returns.
func TestSilenceMatchesReference(t *testing.T) {
	bank := testBank(rand.New(rand.NewPCG(7, 8)), 9, 200)
	h, err := NewMeasured(bank)
	if err != nil {
		t.Fatal(err)
	}
	head := newHead(t, 48000)
	for _, r := range [][2]audio3d.Renderer{{head, newRefHeadphones(48000)}, {h, newRefMeasured(bank)}} {
		for call := range 300 {
			x := make([]float32, 128)
			if call%100 == 0 {
				x[3], x[120] = -.5, -.7
			}
			c := audio3d.Cue{Azimuth: math.Sin(float64(call / 20)), Gain: 1}
			a, b := make([]float32, 256), make([]float32, 256)
			for i := range a {
				if call%7 == 0 {
					a[i] = float32(math.Copysign(0, -1))
					b[i] = a[i]
				}
			}
			if r[0].Mix(a, x, c) != nil || r[1].Mix(b, x, c) != nil {
				t.Fatal("mix")
			}
			for i := range a {
				if !sameSample(a[i], b[i]) {
					t.Fatal(call, i, a[i], b[i])
				}
			}
		}
	}
	if !head.settled(nil) {
		t.Fatal("the shortcut was never reached", head.filter)
	}
}

func TestMeasuredMatchesReference(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 10))
	for _, taps := range []int{1, 2, 3, 4, 5, 31, 128, 200, 512} {
		bank := testBank(rng, 1+rng.IntN(12), taps)
		got, err := NewMeasured(bank)
		if err != nil {
			t.Fatal(err)
		}
		want := newRefMeasured(bank)
		if got.TailFrames() != want.TailFrames() {
			t.Fatal("tail", taps)
		}
		compare(t, rng, fmt.Sprint(taps, " taps"), got, want, 500)
	}
}
