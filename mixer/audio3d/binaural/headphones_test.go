package binaural

import (
	"math"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/mixer/audio3d"
)

func newHead(t *testing.T, rate int) *Headphones {
	t.Helper()
	h, err := New(rate)
	if err != nil {
		t.Fatal(err)
	}
	return h
}
func mix(t *testing.T, r audio3d.Renderer, x []float32, c audio3d.Cue) []float32 {
	t.Helper()
	y := make([]float32, len(x)*2)
	if err := r.Mix(y, x, c); err != nil {
		t.Fatal(err)
	}
	return y
}
func TestImpulseAndSymmetry(t *testing.T) {
	for _, rate := range []int{8000, 44100, 48000, 96000, 384000} {
		h := newHead(t, rate)
		x := make([]float32, h.TailFrames()+20)
		x[0] = 1
		l := mix(t, h, x, audio3d.Cue{Azimuth: -math.Pi / 2, Gain: 1})
		h.Reset()
		r := mix(t, h, x, audio3d.Cue{Azimuth: math.Pi / 2, Gain: 1})
		if l[0] != 1 || r[1] != 1 {
			t.Fatal("near ear")
		}
		first := -1
		for i := range x {
			if l[2*i] != r[2*i+1] || l[2*i+1] != r[2*i] {
				t.Fatal("asymmetry", rate, i)
			}
			if first < 0 && l[2*i+1] != 0 {
				first = i
			}
			if i > h.TailFrames() && math.Abs(float64(l[2*i+1])) >= 1e-5 {
				t.Fatal("tail", i)
			}
		}
		if want := int(math.Floor(0.0875 / 343 * (math.Pi/2 + 1) * float64(rate))); first != want {
			t.Fatal(rate, first, want)
		}
		h.Reset()
		center := mix(t, h, x, audio3d.Cue{Gain: .5})
		for i, v := range x {
			if center[2*i] != v*.5 || center[2*i+1] != v*.5 {
				t.Fatal("center", i)
			}
		}
		t.Logf("%d Hz, far ear onset %d frames", rate, first)
	}
}

func TestFrequencyShadow(t *testing.T) {
	ratio := func(hz float64) float64 {
		x := make([]float32, 4800)
		for i := range x {
			x[i] = float32(math.Sin(2 * math.Pi * hz * float64(i) / 48000))
		}
		y := mix(t, newHead(t, 48000), x, audio3d.Cue{Azimuth: math.Pi / 2, Gain: 1})
		var low, high float64
		for i := 480; i < len(x); i++ {
			low += float64(y[i*2] * y[i*2])
			high += float64(y[i*2+1] * y[i*2+1])
		}
		return 10 * math.Log10(low/high)
	}
	bass, treble := ratio(200), ratio(8000)
	t.Logf("far/near ear at 200 and 8000 Hz %.2f and %.2f dB", bass, treble)
	if !(bass < 0 && treble < bass-6) {
		t.Fatal(bass, treble)
	}
}
func TestMeasured(t *testing.T) {
	bank := []Response{
		{Left: []float32{.5, 0, .25}, Right: []float32{1, .1, 0}},
		{Elevation: math.Pi / 2, Left: []float32{1}, Right: []float32{.5}},
		{Azimuth: math.Pi, Left: []float32{.1}, Right: []float32{.1}},
	}
	h, err := NewMeasured(bank)
	if err != nil {
		t.Fatal(err)
	}
	bank[0].Left[0] = 1
	if h.TailFrames() != 2 || h.Channels() != 2 {
		t.Fatal("layout")
	}
	x := mix(t, h, []float32{1}, audio3d.Cue{Gain: 1})
	y := mix(t, h, []float32{0, 0, 0}, audio3d.Cue{Gain: 1})
	if !slices.Equal(append(x, y...), []float32{.5, 1, 0, .1, .25, 0, 0, 0}) {
		t.Fatal(x, y)
	}
	h.Reset()
	rear := mix(t, h, []float32{1}, audio3d.Cue{Azimuth: -math.Pi, Gain: 1})
	if rear[0] != .1 || rear[1] != .1 {
		t.Fatal(rear)
	}
	above := mix(t, h, []float32{1, 1}, audio3d.Cue{Elevation: math.Pi / 2, Gain: 1})
	if !slices.Equal(above, []float32{.55, .30, 1, .5}) {
		t.Fatal("crossfade", above)
	}
}
func TestValidation(t *testing.T) {
	for _, rate := range []int{0, 7999, 384001} {
		if _, err := New(rate); err != ErrRate {
			t.Fatal(rate, err)
		}
	}
	for _, bad := range [][]Response{nil, {{}}, make([]Response, 4097),
		{{Left: make([]float32, 513), Right: make([]float32, 513)}},
		{{Left: []float32{1}, Right: []float32{float32(math.NaN())}}},
		{{Left: []float32{1}, Right: []float32{1}, Azimuth: 4}},
		{{Left: []float32{1}, Right: []float32{1, 1}}},
	} {
		if _, err := NewMeasured(bad); err != ErrResponse {
			t.Fatal(err)
		}
	}
}
func TestBlockInvariance(t *testing.T) {
	h, err := NewMeasured([]Response{{Left: []float32{0, .1, .75}, Right: []float32{1, .5, .3}}})
	if err != nil {
		t.Fatal(err)
	}
	c := audio3d.Cue{Azimuth: 1, Gain: .8}
	x := make([]float32, 1024)
	for i := range x {
		x[i] = float32(math.Sin(.053 * float64(i)))
	}
	for _, r := range []audio3d.Renderer{newHead(t, 48000), h} {
		if r.Channels() != 2 {
			t.Fatal(r)
		}
		want := mix(t, r, x, c)
		r.Reset()
		dst := []float32{1, 1}
		if r.Mix(nil, nil, c) != nil || r.Mix(dst, x, c) != audio3d.ErrBuffer || r.Mix(dst, x[:1], audio3d.Cue{Gain: -1}) != audio3d.ErrCue || dst[0] != 1 {
			t.Fatal("validation")
		}
		got := append(mix(t, r, x[:31], c), mix(t, r, x[31:], c)...)
		if !slices.Equal(got, want) {
			t.Fatal("split block")
		}
		if n := testing.AllocsPerRun(200, func() { _ = r.Mix(got, x, c) }); n != 0 {
			t.Fatal("allocations", n)
		}
	}
}
