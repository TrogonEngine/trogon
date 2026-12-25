package effects

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// replay is trace as it was before trails: every step from birth, each time.
func (w *Weather) replay(s *Source, start, v, phase vec3, born, t, life float64) (vec3, vec3, impact, bool) {
	if w.Height != nil && w.clearance(start) <= 0 {
		return vec3{}, vec3{}, impact{}, false
	}
	step := max(1./20, life/96)
	prev := start
	var drift vec3
	for i := 0; ; i++ {
		from := float64(i) * step
		to := min(t, float64(i+1)*step)
		var wind vec3
		if w.Flow != nil {
			wind = vec(w.Flow(prev.f32(), born+from*60))
		}
		at := func(seconds float64) (vec3, vec3) {
			pos, vel, _ := s.flight(start, v, phase, seconds)
			return pos.add(drift).add(wind.mul(seconds - from)), vel.add(wind)
		}
		pos, vel := at(to)
		if w.Height != nil && w.clearance(pos) <= 0 {
			if !(w.RippleSeconds > 0 && w.RippleRadius > 0) || t-to >= float64(w.RippleSeconds) {
				return vec3{}, vec3{}, impact{}, false
			}
			lo, hi := from, to
			for range 12 {
				mid := (lo + hi) * .5
				p, _ := at(mid)
				if w.clearance(p) > 0 {
					lo = mid
				} else {
					hi = mid
					pos = p
				}
			}
			seconds := t - hi
			if seconds >= float64(w.RippleSeconds) {
				return vec3{}, vec3{}, impact{}, false
			}
			x, z := float32(pos[0]), float32(pos[2])
			h := max(.01, w.RippleRadius*.25)
			n := mgl32.Vec3{w.Height(x-h, z) - w.Height(x+h, z), 2 * h, w.Height(x, z-h) - w.Height(x, z+h)}.Normalize()
			pos[1] = float64(w.Height(x, z))
			hit := impact{ripple: true, age: float32(seconds / float64(w.RippleSeconds)), seconds: float32(seconds), radius: w.RippleRadius, normal: n}
			return pos.add(vec(n).mul(.003)), vec3{}, hit, true
		}
		if to == t {
			return pos, vel, impact{}, true
		}
		prev = pos
		drift = drift.add(wind.mul(to - from))
	}
}

// TestTraceMatchesReplay visits random times of random flights in random
// order, with and without a trail, and changes the ripple on the way.
func TestTraceMatchesReplay(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 2))
	f := func(limit float64) float64 { return (2*r.Float64() - 1) * limit }
	seen := map[trailStage]int{}
	rings := 0
	for range 4000 {
		s := &Source{Drag: float32(max(0, f(3))), Wind: vec3{f(3), f(1), f(3)}.f32(), Acceleration: vec3{f(1), f(9), f(1)}.f32()}
		if r.IntN(2) == 0 {
			s.Wobble = Wobble{Amplitude: mgl32.Vec3{.3, 0, .2}, Frequency: 1.3}
		}
		w := &Weather{}
		if kind := r.IntN(4); kind != 0 {
			gust := f(3)
			w.Flow = func(p mgl32.Vec3, tick float64) mgl32.Vec3 {
				return vec3{gust * math.Sin(tick*.05+float64(p[2])), .2 * gust, math.Cos(float64(p[0]))}.f32()
			}
		}
		if kind := r.IntN(4); kind != 0 {
			tilt := f(.5)
			w.Height = func(x, z float32) float32 { return float32(tilt)*x + .3*float32(math.Sin(float64(z)*2)) }
		}
		start, v := vec3{f(3), .3 + f(3) + 2, f(3)}, vec3{f(2), f(4) - 3, f(2)}
		phase := vec3{f(3), f(3), f(3)}
		born, life := f(500), .02+12*r.Float64()*r.Float64()
		step := max(1./20, life/96)
		var tr trail
		at := 0.
		for range 60 {
			switch r.IntN(12) {
			case 0:
				at = life * r.Float64()
			case 1: // Exactly on a step, where the old and the new wind meet.
				at = float64(r.IntN(97)) * step
			case 2:
				at -= r.Float64() / 60
			case 3: // Pause.
			case 4:
				w.RippleSeconds, w.RippleRadius = float32(max(0, f(1))), float32(max(0, f(1)))
			default:
				at += 1. / 60
			}
			if !(at >= 0 && at < life) {
				at = 0
			}
			pos, vel, hit, ok := w.replay(s, start, v, phase, born, at, life)
			for _, keep := range []*trail{nil, &tr} {
				if p, u, h, alive := w.trace(s, start, v, phase, born, at, life, keep); p != pos || u != vel || h != hit || alive != ok {
					t.Fatalf("t=%v of %v, trail %+v: got %v %v %+v %v, want %v %v %+v %v", at, life, keep, p, u, h, alive, pos, vel, hit, ok)
				}
			}
			seen[tr.stage]++
			if hit.ripple {
				rings++
			}
		}
	}
	for stage := flying; stage <= struck; stage++ {
		if seen[stage] < 1000 {
			t.Errorf("stage %d reached only %d times", stage, seen[stage])
		}
	}
	if rings < 1000 {
		t.Errorf("only %d ripples", rings)
	}
}
