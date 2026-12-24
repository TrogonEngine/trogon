package audio3d

import (
	"io"
	"math"
	"slices"
	"sync"
	"testing"
)

func TestDopplerRadialVelocity(t *testing.T) {
	l := Listener{Position: Vec3{X: 12, Y: 4}}
	p := Point{Position: Vec3{X: 15, Y: 8}}
	for _, tc := range []struct {
		name             string
		listener, source Vec3
		want             float64
	}{
		{"stationary", Vec3{}, Vec3{}, 1},
		{"tangential", Vec3{Z: 90}, Vec3{X: 80, Y: -60}, 1},
		{"same velocity", Vec3{X: 30}, Vec3{X: 30}, 1},
		{"approaching source", Vec3{}, Vec3{X: -12, Y: -16}, 1.25},
		{"receding source", Vec3{}, Vec3{X: 12, Y: 16}, 1 / 1.2},
		{"approaching listener", Vec3{X: 12, Y: 16}, Vec3{}, 1.2},
		{"both moving", Vec3{X: 12, Y: 16}, Vec3{X: -12, Y: -16}, 1.5},
		{"near singularity", Vec3{}, Vec3{X: -60, Y: -80}, 2},
		{"supersonic", Vec3{X: -240, Y: -320}, Vec3{}, .5},
	} {
		got, err := l.Doppler(p, tc.listener, tc.source, 100)
		if err != nil || math.Abs(got-tc.want) > 1e-12 {
			t.Fatal(tc.name, got, err)
		}
	}
	if ratio, err := l.Doppler(Point{Position: l.Position}, Vec3{X: 50}, Vec3{}, 0); ratio != 1 || err != nil {
		t.Fatal(ratio, err)
	}
	if ratio, err := l.Doppler(p, Vec3{X: 30, Y: 40}, Vec3{}, 0); ratio != 393./343 || err != nil {
		t.Fatal(ratio, err)
	}
	for _, bad := range []float64{math.NaN(), math.Inf(-1), math.Inf(1)} {
		pos := Vec3{X: bad}
		for _, args := range [][3]Vec3{{pos, {}, {}}, {p.Position, pos, {}}, {l.Position, {}, pos}} {
			if _, err := l.Doppler(Point{Position: args[0]}, args[1], args[2], 0); err != ErrGeometry {
				t.Fatal(args, err)
			}
		}
		if _, err := l.Doppler(p, Vec3{}, Vec3{}, bad); err != ErrGeometry {
			t.Fatal(bad, err)
		}
	}
	if _, err := l.Doppler(p, Vec3{}, Vec3{}, -1); err != ErrGeometry {
		t.Fatal(err)
	}
}

type dopplerSamples struct {
	data  []float32
	chunk int
	err   error
	done  bool
}

func (s *dopplerSamples) ReadFloat32s(dst []float32) (int, error) {
	if s.done {
		panic("read after terminal result")
	}
	n := copy(dst[:min(s.chunk, len(dst))], s.data)
	s.data = s.data[n:]
	if len(s.data) == 0 && (s.err != nil || n == 0) {
		s.done = true
		if s.err == nil {
			return n, io.EOF
		}
		return n, s.err
	}
	return n, nil
}

func newDoppler(t testing.TB, src Reader, ratio float64) *DopplerReader {
	t.Helper()
	r, err := NewDopplerReader(src, ratio)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDopplerEnding(t *testing.T) {
	for _, n := range []int{0, 1, 2, 15, 16, 17, 31, 32, 255, 256, 257, 901} {
		input := make([]float32, n)
		for i := range input {
			input[i] = .25
		}
		for _, ratio := range []float64{.5, .75, 1, 1.25, 2} {
			for _, chunk := range []int{1, 3, 256} {
				for _, terminal := range []error{nil, io.EOF, io.ErrUnexpectedEOF} {
					r := newDoppler(t, &dopplerSamples{data: input, chunk: chunk, err: terminal}, ratio)
					out := make([]float32, 2*n+3)
					for i := range out {
						out[i] = 1
					}
					count, err := r.ReadFloat32s(out)
					want := terminal
					if want == nil {
						want = io.EOF
					}
					if count != int(math.Ceil(float64(n)/ratio)) || err != want {
						t.Fatal(n, ratio, chunk, count, err)
					}
					for i, x := range out {
						if i < count && math.Abs(float64(x)-.25) > 1e-6 || i >= count && x != 0 {
							t.Fatal(i, x, count, ratio)
						}
					}
					if m, e := r.ReadFloat32s(out[:1]); m != 0 || e != want || out[0] != 0 {
						t.Fatal(m, e, out[0])
					}
				}
			}
		}
	}
}

func TestDopplerReaderErrors(t *testing.T) {
	if _, err := NewDopplerReader(nil, 1); err != ErrSource {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		n    int
		want error
	}{{-1, ErrSource}, {257, ErrSource}, {0, io.ErrNoProgress}} {
		r := newDoppler(t, readFunc(func([]float32) (int, error) { return tc.n, nil }), 1)
		b := [2]float32{1, 1}
		if n, err := r.ReadFloat32s(b[:]); n != 0 || err != tc.want || b != [2]float32{} {
			t.Fatal(n, err, b)
		}
	}
	for _, x := range []float32{float32(math.NaN()), float32(math.Inf(1)), 1.1} {
		r := newDoppler(t, &dopplerSamples{data: []float32{.3, x, .5}, chunk: 3}, 1)
		b := [3]float32{1, 1, 1}
		if n, err := r.ReadFloat32s(b[:]); n != 1 || err != ErrSource || b != [3]float32{.3, 0, 0} {
			t.Fatal(n, err, b)
		}
	}
	src := &dopplerSamples{data: []float32{.1, .2, .3}, chunk: 2}
	r := newDoppler(t, src, 1)
	for _, x := range []float64{math.NaN(), math.Inf(1), 0, .499, 2.01} {
		if _, err := NewDopplerReader(src, x); err != ErrRatio || r.SetRatio(x) != ErrRatio {
			t.Fatal(x, err)
		}
	}
	if n, err := r.ReadFloat32s(nil); n != 0 || err != nil || len(src.data) != 3 {
		t.Fatal(n, err)
	}
	b := [3]float32{}
	if n, err := r.ReadFloat32s(b[:]); n != 3 || err != io.EOF || b != [3]float32{.1, .2, .3} {
		t.Fatal(n, err, b)
	}
}

func dopplerTone(hz float64, n int) []float32 {
	in := make([]float32, n)
	for i := range in {
		in[i] = float32(.5 * math.Sin(2*math.Pi*hz*float64(i)/48000))
	}
	return in
}

func TestDopplerFrequency(t *testing.T) {
	for _, speed := range []float64{-20, 0, 25} {
		ratio, err := (Listener{}).Doppler(Point{Position: Vec3{X: 5}}, Vec3{}, Vec3{X: speed}, 100)
		if err != nil {
			t.Fatal(err)
		}
		r := newDoppler(t, &dopplerSamples{data: dopplerTone(440, 70000), chunk: 31}, ratio)
		v, err := NewVoice(r, &Stereo{}, Cue{Azimuth: math.Pi / 2, Gain: 1})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]float32, 2*49000)
		if n, err := v.ReadFloat32s(out); n != len(out) || err != nil {
			t.Fatal(n, err)
		}
		cycles := 0
		for i := 1001; i < 1001+2*48000; i += 2 {
			if out[i-1] != 0 || !(out[i] >= -.51 && out[i] <= .51) {
				t.Fatal(i, out[i-1], out[i])
			}
			if out[i] <= 0 && out[i+2] > 0 {
				cycles++
			}
		}
		if math.Abs(float64(cycles)-44000/(100+speed)) > 1 {
			t.Fatal(speed, cycles)
		}
		t.Logf("source radial speed %g m/s, c=100: %d Hz", speed, cycles)
	}
	r := newDoppler(t, &dopplerSamples{data: dopplerTone(18000, 10000), chunk: 198}, 2)
	out := make([]float32, 4000)
	if n, err := r.ReadFloat32s(out); n != len(out) || err != nil {
		t.Fatal(n, err)
	}
	var power float64
	for _, x := range out[100:] {
		power += float64(x * x)
	}
	db := 10 * math.Log10(power/float64(len(out)-100)/.125)
	t.Logf("18 kHz at 2x: %.1f dB relative alias level", db)
	if !(db < -45) {
		t.Fatal(db)
	}
}

func TestDopplerSeams(t *testing.T) {
	input := dopplerTone(440, 6000)
	render := func(chunk, block int) []float32 {
		r := newDoppler(t, &dopplerSamples{data: input, chunk: chunk}, 1)
		out := make([]float32, 3000)
		for j, speed := range []float64{1, .5, 2, 1, 1.25, 1.25} {
			if err := r.SetRatio(speed); err != nil {
				t.Fatal(err)
			}
			for i := j * 500; i < (j+1)*500; i += block {
				b := out[i:min(i+block, (j+1)*500)]
				if n, err := r.ReadFloat32s(b); n != len(b) || err != nil {
					t.Fatal(n, err)
				}
			}
		}
		return out
	}
	a, b := render(1, 1), render(256, 211)
	if !slices.Equal(a, b) || !slices.Equal(a[:500], input[:500]) {
		t.Fatal("phase changed with block sizes or at unity")
	}
	for i := 1; i < len(a); i++ {
		if math.Abs(float64(a[i]-a[i-1])) > .059 {
			t.Fatal("discontinuity", i, a[i], a[i-1])
		}
	}
}

func TestDopplerControl(t *testing.T) {
	r := newDoppler(t, readFunc(func(dst []float32) (int, error) {
		for i := range dst {
			dst[i] = .25
		}
		return len(dst), nil
	}), 1.4)
	var buf [512]float32
	if allocs := testing.AllocsPerRun(100, func() { _, _ = r.ReadFloat32s(buf[:]) }); allocs != 0 {
		t.Fatal(allocs)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 5000 {
			if err := r.SetRatio(1.25 + .75*math.Sin(float64(i))); err != nil {
				t.Error(err)
				return
			}
		}
	})
	for range 100 {
		n, err := r.ReadFloat32s(buf[:])
		if err != nil || n != len(buf) {
			t.Fatal(n, err)
		}
		for _, x := range buf {
			if !(x >= .24999 && x <= .25001) {
				t.Fatal(x)
			}
		}
	}
	wg.Wait()
}

func BenchmarkDoppler(b *testing.B) {
	for _, ratio := range []float64{1, 1.25, .8, 1.3} {
		b.Run(map[float64]string{1: "unity", 1.25: "pitch", .8: "down", 1.3: "up"}[ratio], func(b *testing.B) {
			r := newDoppler(b, readFunc(func(dst []float32) (int, error) { clear(dst); return len(dst), nil }), ratio)
			buf := make([]float32, 512)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := r.ReadFloat32s(buf); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
