package mixer

import "math"

// Audio entering an effect is bounded so that no voice gain, however large,
// can put an infinity into a filter or a feedback line.
const loudest = 1e4

func tame(x float32) float32 {
	switch {
	case x > -loudest && x < loudest:
		return x
	case x >= loudest:
		return loudest
	case x <= -loudest:
		return -loudest
	}
	return 0
}

// flush rounds to a multiple of about 1e-25, or 1e-28 in the second form.
// Decaying feedback would otherwise reach the denormals, which slow the
// callback by an order of magnitude.
func flush(x float32) float32   { return x + 1e-18 - 1e-18 }
func flush64(x float64) float64 { return x + 1e-12 - 1e-12 }

func clamp(x, lo, hi float32) float32 { return min(hi, max(lo, x)) }

func decibels(db float64) float64 { return math.Pow(10, db/20) }

// pole is the coefficient of a one-pole smoother that covers 63% of a step
// in the given time.
func pole(seconds float32, rate int) float64 {
	return 1 - math.Exp(-1/(float64(seconds)*float64(rate)))
}

// cutoff is the coefficient of a one-pole low-pass.
func cutoff(hz float64, rate int) float64 {
	return 1 - math.Exp(-2*math.Pi*hz/float64(rate))
}

// glide moves a set of parameters linearly, one step per frame, and lands
// exactly on the targets. Counting frames instead of blocks keeps the output
// independent of the callback size.
type glide struct {
	value, target, step [5]float64
	left                int
}

func (g *glide) aim(target [5]float64, frames int) {
	if frames == 0 {
		*g = glide{value: target, target: target}
		return
	}
	if target == g.target {
		return
	}
	g.target, g.left = target, frames
	for i := range target {
		g.step[i] = (target[i] - g.value[i]) / float64(frames)
	}
}

func (g *glide) tick() {
	if g.left--; g.left == 0 {
		g.value = g.target
		return
	}
	for i, s := range g.step {
		g.value[i] += s
	}
}

// ramp is a glide of one value.
type ramp struct {
	value, target, step float64
	left                int
}

func (r *ramp) aim(target float64, frames int) {
	if frames == 0 {
		*r = ramp{value: target, target: target}
		return
	}
	if target == r.target {
		return
	}
	r.target, r.left, r.step = target, frames, (target-r.value)/float64(frames)
}

// stretch keeps the ramp's place and its length in seconds at a new rate.
func (r *ramp) stretch(ratio float64) {
	if r.left > 0 {
		r.left = max(1, int(math.Round(float64(r.left)*ratio)))
		r.step = (r.target - r.value) / float64(r.left)
	}
}

func (r *ramp) next() float64 {
	if r.left > 0 {
		if r.left--; r.left == 0 {
			r.value = r.target
		} else {
			r.value += r.step
		}
	}
	return r.value
}
