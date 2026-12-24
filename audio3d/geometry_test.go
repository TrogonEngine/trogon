package audio3d

import (
	"errors"
	"io"
	"math"
	"sync"
	"testing"
)

func TestWorldToListener(t *testing.T) {
	const half = math.Pi / 2
	for _, s := range []struct {
		delta         Vec3
		az, el, level float64
	}{
		{Vec3{}, 0, 0, 1}, {Vec3{Z: -1}, 0, 0, 1}, {Vec3{X: 1}, half, 0, 1},
		{Vec3{X: -2}, -half, 0, .5}, {Vec3{Y: 1}, 0, half, 1}, {Vec3{Y: -10}, 0, -half, .1},
		{Vec3{Z: 4}, math.Pi, 0, .25}, {Vec3{X: 1, Y: math.Sqrt2, Z: -1}, math.Pi / 4, math.Pi / 4, .5},
	} {
		c, err := (Listener{}).Locate(Point{Position: s.delta, Gain: 1})
		if err != nil || math.Abs(c.Azimuth-s.az) > 1e-12 || math.Abs(c.Elevation-s.el) > 1e-12 || math.Abs(c.Gain-s.level) > 1e-12 {
			t.Fatal(s, c, err)
		}
	}
	l := Listener{Vec3{X: 7}, Vec3{X: 2}, Vec3{X: 1, Y: 3}}
	c, err := l.Locate(Point{Position: Vec3{X: 7, Z: 1}, Gain: .25})
	if err != nil || c != (Cue{Azimuth: half, Gain: .25}) {
		t.Fatal(c, err)
	}
}
func TestGeometryErrorsAndFade(t *testing.T) {
	l := Listener{}
	for _, p := range []Point{{Reference: -1}, {Limit: 1}, {Limit: math.Inf(1)}, {Gain: -1}, {Position: Vec3{Y: math.NaN()}}, {Reference: math.NaN()}} {
		if _, err := l.Locate(p); err == nil {
			t.Fatal(p)
		}
	}
	for _, l := range []Listener{{Forward: Vec3{X: 1}}, {Forward: Vec3{X: 1}, Up: Vec3{X: 2}}, {Up: Vec3{Z: math.NaN()}}} {
		if _, err := l.Locate(Point{}); !errors.Is(err, ErrGeometry) {
			t.Fatal(l, err)
		}
	}
	for _, x := range []float64{10, 10.5, 11, 12} {
		c, err := l.Locate(Point{Position: Vec3{X: x}, Gain: 1, Limit: 11})
		if err != nil || math.Abs(c.Gain-map[float64]float64{10: .1, 10.5: 1. / 21}[x]) > 1e-12 {
			t.Fatal(x, c, err)
		}
	}
}
func TestStereoPowerAndTransition(t *testing.T) {
	var s Stereo
	for i := -180; i <= 180; i++ {
		s.Reset()
		b := [2]float32{}
		c := Cue{Azimuth: float64(i) * math.Pi / 180, Gain: .5}
		if err := s.Mix(b[:], []float32{1}, c); err != nil {
			t.Fatal(err)
		}
		if math.Abs(float64(b[0]*b[0]+b[1]*b[1])-.25) > 1e-7 {
			t.Fatal(i, b)
		}
	}
	s.Reset()
	b := [4]float32{1, 2, 3, 4}
	if s.Mix(b[:3], []float32{1}, Cue{}) != ErrBuffer || s.Mix(b[:], []float32{1, 1}, Cue{Gain: -1}) != ErrCue || s.Mix(nil, nil, Cue{}) != nil {
		t.Fatal("validation")
	}
	if s.Mix(b[:], []float32{1, 1}, Cue{-math.Pi / 2, 0, 1}) != nil || b != [4]float32{2, 2, 4, 4} {
		t.Fatal(b)
	}
	if s.Mix(b[:], []float32{1, 1}, Cue{math.Pi / 2, 0, 1}) != nil || b != [4]float32{2.5, 2.5, 4, 5} {
		t.Fatal(b)
	}
}

type readFunc func([]float32) (int, error)

func (f readFunc) ReadFloat32s(b []float32) (int, error) { return f(b) }

type drain struct{ Stereo }

func (*drain) TailFrames() int { return 2 }
func TestVoice(t *testing.T) {
	calls := 0
	src := readFunc(func(b []float32) (int, error) {
		calls++
		b[0] = .25
		if calls == 1 {
			return 1, nil
		}
		return 1, io.EOF
	})
	v, err := NewVoice(src, new(drain), Cue{Azimuth: math.Pi / 2, Gain: 1})
	if err != nil {
		t.Fatal(err)
	}
	b := [6]float32{3, 3, 3, 3, 3, 3}
	if _, err = v.ReadFloat32s(b[:1]); err != ErrBuffer || calls != 0 {
		t.Fatal(err, calls)
	}
	n, err := v.ReadFloat32s(b[:])
	if n != 6 || err != nil || b != [6]float32{0, .25, 0, .25, 0, 0} {
		t.Fatal(n, err, b)
	}
	n, err = v.ReadFloat32s(b[:])
	if n != 2 || err != io.EOF || calls != 2 || b != [6]float32{} {
		t.Fatal(n, err, calls, b)
	}
	if n, err = v.ReadFloat32s(b[:]); n != 0 || err != io.EOF {
		t.Fatal(n, err)
	}
}
func TestSourceErrors(t *testing.T) {
	for _, s := range []struct {
		n         int
		err, want error
	}{
		{-1, nil, ErrSource}, {3, nil, ErrSource}, {0, nil, io.ErrNoProgress}, {1, io.ErrUnexpectedEOF, io.ErrUnexpectedEOF},
	} {
		v, err := NewVoice(readFunc(func([]float32) (int, error) { return s.n, s.err }), &Stereo{}, Cue{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = v.ReadFloat32s(make([]float32, 4)); !errors.Is(err, s.want) {
			t.Fatal(s, err)
		}
	}
	if _, err := NewVoice(nil, &Stereo{}, Cue{}); err != ErrSource {
		t.Fatal(err)
	}
	if _, err := NewVoice(readFunc(func([]float32) (int, error) { return 0, nil }), &Stereo{}, Cue{Gain: -1}); err != ErrCue {
		t.Fatal(err)
	}
}
func TestVoiceConcurrentPose(t *testing.T) {
	v, err := NewVoice(readFunc(func(b []float32) (int, error) {
		for i := range b {
			b[i] = .5
		}
		return len(b), nil
	}), &Stereo{}, Cue{Gain: 1})
	if err != nil {
		t.Fatal(err)
	}
	if v.SetCue(Cue{Gain: -1}) != ErrCue {
		t.Fatal("invalid gain")
	}
	var b [2048]float32
	if n := testing.AllocsPerRun(200, func() { _, _ = v.ReadFloat32s(b[:]) }); n != 0 {
		t.Fatal(n)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 1000 {
			_ = v.SetCue(Cue{Azimuth: math.Sin(float64(i)), Gain: 1})
		}
	})
	for range 100 {
		if n, err := v.ReadFloat32s(b[:]); n != len(b) || err != nil {
			t.Fatal(n, err)
		}
	}
	wg.Wait()
}
