package render

import (
	"math"
	"testing"
)

func TestShoreGroupTravel(t *testing.T) {
	// Track the energy at the group speed. A point moving at the crest speed
	// must pass into another packet instead of carrying its envelope with it.
	w := swell{x: 1, k: 1, speed: 2, shorePacket: shorePacket{key: 744}}
	sample := func(x, t float64) float64 {
		w.placePacket(OceanFrame{Seconds: t})
		_, _, h := w.packet(float32(x), 0, 0, 1, 0)
		return h
	}
	start := sample(0, 0)
	if math.Abs(sample(10, 10)-start) > 1e-5 || math.Abs(sample(20, 10)-start) < .005 {
		t.Fatal("crest and packet velocities", start, sample(10, 10), sample(20, 10))
	}
	w.placePacket(OceanFrame{Seconds: 1.5})
	for _, u := range []float32{-1, 0, 1, 65536} {
		w.along = u
		a, b, c := w.packet(-.00001, 0, 0, .6, .8)
		d, e, f := w.packet(.00001, 0, 0, .6, .8)
		if math.Abs(a-d)+math.Abs(b-e)+math.Abs(c-f) > .0005 || f > packetBound {
			t.Fatal("packet seam", u, a, b, c, d, e, f)
		}
	}
}

func TestShoreEventTiming(t *testing.T) {
	// Use the actual displacement at one site over two minutes, then
	// resample at half the frame rate and with a different seed.
	series := func(seed uint64, hz int) []float64 {
		o, _ := coastalTestScene(t, OceanConfig{Grid: 32, Radius: 95, Amplitude: .151, WindAngle: 1.28, ShoreBreak: true, ShoreSeed: seed})
		ys := make([]float64, 120*hz)
		for i := range ys {
			f := OceanFrame{Seconds: float64(i) / float64(hz)}
			for _, w := range o.waves {
				w.placePacket(f)
				s, c := math.Sincos(o.phase(w, f))
				s, c, amp := w.packet(0, 0, 0, s, c)
				amount, sharp := o.shoreProfile(.34)
				y, _ := shoreShape(s, c, sharp)
				ys[i] += amount * amp * w.height * y
			}
		}
		return ys
	}
	a, b, c := series(354, 60), series(354, 30), series(355, 30)
	changed := 0.0
	var last, count int
	early, late := 120., 0.
	for i, y := range b {
		if y != a[2*i] {
			t.Fatal("sampling rate changed sea", i)
		}
		changed += math.Abs(y - c[i])
		if i == 0 || i+1 == len(b) || y < .045 || y <= b[i-1] || y <= b[i+1] {
			continue
		}
		if count > 0 {
			gap := float64(i-last) / 30
			early = min(early, gap)
			late = max(late, gap)
		}
		last = i
		count++
	}
	t.Logf("%d crests over 4.5 cm, gap %.2f to %.2f s, mean difference between seeds %.3f m", count, early, late, changed/float64(len(b)))
	if changed/float64(len(b)) < .02 || count < 16 || late-early < 1.2 {
		t.Fatal("weak or regular swell")
	}
}

func TestShoreForwardFace(t *testing.T) {
	front, _ := shoreShape(math.Sin(2.2), math.Cos(2.2), .17)
	back, _ := shoreShape(math.Sin(2.2), -math.Cos(2.2), .17)
	if front <= back {
		t.Fatal("crest does not lean forward")
	}
}
