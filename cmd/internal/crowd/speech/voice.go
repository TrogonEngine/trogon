package speech

import (
	"math"
	"math/cmplx"
	"math/rand/v2"
)

// resonator is a band of sound, the second order section that Klatt's
// synthesiser is made of.
type resonator struct{ a, b, c, y1, y2 float64 }

func (r *resonator) tune(hz, width float64) {
	r.c = -math.Exp(-2 * math.Pi * width / Rate)
	r.b = 2 * math.Exp(-math.Pi*width/Rate) * math.Cos(2*math.Pi*hz/Rate)
	r.a = 1 - r.b - r.c
}

// pass tunes r to let a band through at its own level.
func (r *resonator) pass(hz, width float64) {
	r.tune(hz, width)
	z := cmplx.Rect(1, -2*math.Pi*hz/Rate)
	r.a = cmplx.Abs(1 - complex(r.b, 0)*z - complex(r.c, 0)*z*z)
}

func (r *resonator) next(x float64) float64 {
	y := r.a*x + r.b*r.y1 + r.c*r.y2
	r.y1, r.y2 = y, r.y1
	return y
}

// sound is how the mouth and the throat are set at a moment.
type sound struct {
	f                           [3]float64
	voice, breath, hiss, hissAt float64
}

func (a sound) to(b sound, t float64) sound {
	mix := func(x, y float64) float64 { return x + (y-x)*t }
	for i := range a.f {
		a.f[i] = mix(a.f[i], b.f[i])
	}
	if a.hiss == 0 { // a hiss starts at its own pitch
		a.hissAt = b.hissAt
	} else if b.hiss == 0 {
		b.hissAt = a.hissAt
	}
	return sound{a.f, mix(a.voice, b.voice), mix(a.breath, b.breath), mix(a.hiss, b.hiss), mix(a.hissAt, b.hissAt)}
}

// of is the sound of a phone at a part t of its length.
func (p phone) of(t float64) sound {
	s := sound{p.f, p.voice, p.breath, p.hiss, p.hissAt}
	if p.burst && t < .6 {
		s.hiss = 0
	}
	if p.glide != "" && t > .35 {
		q := phones[p.glide]
		return s.to(q.of(0), min((t-.35)/.5, 1)*.85)
	}
	return s
}

// synthesise makes the sound of a line: pulses of a voice and noise through
// the resonances of a throat.
func synthesise(text []said) []float32 {
	total := 0
	for _, s := range text {
		total += s.ms * Rate / 1000
	}
	out := make([]float32, total)
	noise := rand.New(rand.NewPCG(1, 2))
	throat := [5]resonator{}
	throat[3].tune(3400, 250)
	throat[4].tune(4400, 350)
	var teeth [2]resonator
	const slice, soft = Rate / 250, Rate * 3 / 200 // 4 ms, and 15 ms of either side of a change
	phase, before, begin, stress := 0.0, 0.0, 0, 0.0
	now := phones["-"].of(0)
	for i, s := range text {
		long := s.ms * Rate / 1000
		for n := range long {
			k := begin + n
			if n%slice == 0 {
				want := phones[s.phone].of(float64(n) / float64(long))
				// Runs into its neighbours.
				if n < soft && i > 0 {
					want = phones[text[i-1].phone].of(1).to(want, .5+.5*float64(n)/soft)
				} else if left := long - n; left < soft && i+1 < len(text) {
					want = phones[text[i+1].phone].of(0).to(want, .5+.5*float64(left)/soft)
				}
				if s.phone == "h" && i+1 < len(text) { // has the shape of what follows
					want.f = phones[text[i+1].phone].f
				}
				now = now.to(want, .6)
				for j, width := range [3]float64{80, 100, 140} {
					throat[j].tune(now.f[j], width)
				}
				at := max(now.hissAt, 500)
				teeth[0].pass(at, at*.22)
				teeth[1].pass(min(at*1.25, Rate*.45), at*.3)
				target := 0.0
				if s.stress {
					target = 1
				}
				stress += (target - stress) * .08
			}
			// The voice falls over the line and rises on what matters.
			t := float64(k) / float64(total)
			pitch := (118 - 22*t) * (1 + .17*stress + .012*math.Sin(2*math.Pi*5.2*float64(k)/Rate))
			phase += pitch / Rate
			phase -= math.Floor(phase)
			open := 0.0 // the flow between the cords, then its change
			if phase < .6 {
				x := phase / .6
				open = x * x * (3 - 2*x) * closing(x)
			}
			pulse := (open - before) * 9
			before = open
			hiss := noise.Float64()*2 - 1
			x := pulse*now.voice + hiss*now.breath*.35
			for j := range throat {
				x = throat[j].next(x)
			}
			y := hiss * now.hiss
			for j := range teeth {
				y = teeth[j].next(y)
			}
			out[k] = float32(x + y*2)
		}
		begin += long
	}
	loudest := float32(1e-9)
	for _, v := range out {
		loudest = max(loudest, v, -v)
	}
	for i := range out {
		edge := min(float32(i)/240, float32(total-1-i)/240, 1)
		out[i] *= .8 / loudest * edge
	}
	return out
}

// closing lets the flow fall quickly at the end, which is what makes a voice
// bright.
func closing(x float64) float64 {
	if x < .75 {
		return 1
	}
	return (1 - x) / .25
}
