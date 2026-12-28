package weather

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestStrike(t *testing.T) {
	strokes := map[int]bool{}
	for seed := range uint32(40) {
		s := Strike{From: mgl32.Vec3{0, 1500, 0}, To: mgl32.Vec3{200, 0, 0}, Seed: seed}
		var peak, last float32
		n := 0
		rising := false
		for i := -50; i < 4000; i++ {
			s.Age = float32(i) / 1000
			b := s.Brightness()
			if b < 0 || b > 1 || b != b || s.Age < StrikeLeader && b != 0 {
				t.Fatalf("seed %d at %v: %v", seed, s.Age, b)
			}
			if s.Done() && b != 0 {
				t.Fatalf("seed %d shines after its end: %v", seed, b)
			}
			if b > last && !rising {
				n++
			}
			rising, last, peak = b > last, b, max(peak, b)
		}
		if peak < .9 || !s.Done() {
			t.Errorf("seed %d reaches %v, done %v", seed, peak, s.Done())
		}
		strokes[n] = true
		s.Soft = true
		var step float32
		last = 0
		for i := range 1200 {
			s.Age = float32(i) / 1000
			step, last = max(step, s.Brightness()-last), s.Brightness()
		}
		if step > .01 || last != 0 || !s.Done() {
			t.Errorf("a soft strike jumps by %v and ends at %v", step, last)
		}
	}
	if len(strokes) < 3 {
		t.Errorf("all strikes flicker alike: %v", strokes)
	}
}

func TestThunder(t *testing.T) {
	s := Strike{From: mgl32.Vec3{0, 2000, 0}, To: mgl32.Vec3{0, 0, 0}}
	th := s.Thunder(mgl32.Vec3{3430, 0, 0})
	if math.Abs(float64(th.Delay-10-StrikeLeader)) > .01 || th.Length < 1 || th.Loudness <= 0 || th.Loudness > .2 {
		t.Errorf("3430 m away: %+v", th)
	}
	if n := s.Thunder(mgl32.Vec3{30, 2, 0}); n.Loudness != 1 || n.Delay > .2 {
		t.Errorf("close by: %+v", n)
	}
	if f := s.Thunder(mgl32.Vec3{40000, 0, 0}); f.Loudness != 0 {
		t.Errorf("40 km away: %+v", f)
	}
}
