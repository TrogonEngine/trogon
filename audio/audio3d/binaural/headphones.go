// Package binaural renders mono PCM for headphones. It provides a simple
// spherical-head approximation and a renderer for supplied impulse responses.
package binaural

import (
	"errors"
	"math"

	"github.com/trogonengine/trogon/audio/audio3d"
)

// ErrRate indicates a sample rate outside the supported range of 8–384 kHz.
var ErrRate = errors.New("binaural: invalid sample rate")

const radius = 0.0875 // metres
const speed = 343.0   // metres per second

// block is how many frames a renderer handles between moves of its history.
const block = 128

type ear struct {
	delay, shadow, gain float64
}

// Headphones uses a fractional delay and a low-pass shelf at the far ear.
// Its spherical head is symmetric front-to-back. For direction-specific
// pinna cues use Measured with your own impulse responses.
type Headphones struct {
	history     []float32 // oldest first, contiguous
	keep        int       // samples before the current one that a delay can reach
	cursor      int       // where the next sample goes
	quiet       int       // zero samples at the end of history
	scale, pole float64
	filter      [2]float64
	ears        [2]ear
	ready       bool
}

var _ audio3d.Renderer = (*Headphones)(nil)

// New constructs a renderer at the PCM sample rate. Use one per voice.
func New(rate int) (*Headphones, error) {
	if rate < 8000 || rate > 384000 {
		return nil, ErrRate
	}
	scale := radius * float64(rate) / speed
	keep := int(math.Ceil(scale*(math.Pi/2+1))) + 1
	return &Headphones{
		history: make([]float32, keep+block),
		keep:    keep, cursor: keep, quiet: keep,
		scale: scale, pole: math.Exp(-2 * math.Pi * 1600 / float64(rate)),
	}, nil
}

// Channels returns two, left first.
func (*Headphones) Channels() int { return 2 }

// TailFrames bounds the delay plus the filter decay to below -100 dB.
func (h *Headphones) TailFrames() int { return h.keep + 1 + int(math.Ceil(-12/math.Log(h.pole))) }

// Reset clears delayed samples and interpolation history.
func (h *Headphones) Reset() {
	clear(h.history)
	h.cursor = h.keep
	h.quiet = h.keep
	h.filter = [2]float64{}
	h.ready = false
}

// Woodworth's spherical-head model uses the lateral angle. A positive
// azimuth places the emitter on the right, delaying the left ear.
func (h *Headphones) targets(c audio3d.Cue) [2]ear {
	lateral := math.Sin(c.Azimuth) * math.Cos(c.Elevation)
	delay := h.scale * (math.Asin(lateral) + lateral)
	return [2]ear{
		{delay: max(0., delay), shadow: max(0., lateral), gain: c.Gain},
		{delay: max(0., -delay), shadow: max(0., -lateral), gain: c.Gain},
	}
}

// Mix adds interleaved stereo. Changes of direction and amplitude are
// interpolated across the block. No temporary per-block buffers are needed.
func (h *Headphones) Mix(dst, mono []float32, c audio3d.Cue) error {
	if len(dst)%2 != 0 || len(dst)/2 != len(mono) {
		return audio3d.ErrBuffer
	}
	if !c.Valid() {
		return audio3d.ErrCue
	}
	if len(mono) == 0 {
		return nil
	}
	target := h.targets(c)
	if !h.ready {
		h.ears = target
		h.ready = true
	}
	steady := h.ears == target
	for start := 0; start < len(mono); {
		if h.cursor == len(h.history) {
			copy(h.history, h.history[h.cursor-h.keep:])
			h.cursor = h.keep
		}
		n := copy(h.history[h.cursor:], mono[start:])
		out := dst[2*start : 2*(start+n)]
		silent := h.quiet >= h.keep
		h.quiet = trailingZeros(h.history[h.cursor:h.cursor+n], h.quiet)
		switch {
		case silent && h.quiet >= h.keep+n && h.settled(out):
			// Nothing to add, and the filters no longer change.
		case steady:
			h.mixSteady(out, n)
		default:
			h.mixMoving(out, n, start, len(mono), &target)
		}
		h.cursor += n
		start += n
	}
	h.ears = target
	return nil
}

// trailingZeros returns the length of the run of zeros that ends with x,
// given the run before it.
func trailingZeros(x []float32, before int) int {
	for i := len(x) - 1; i >= 0; i-- {
		if x[i] != 0 {
			return len(x) - 1 - i
		}
	}
	return min(before+len(x), 1<<20) // far above any history, and never overflows
}

// settled reports whether zero input leaves both filters and out unchanged.
// The low-pass decays to a subnormal number that rounding holds in place, and
// arithmetic on those is many times slower than on normal numbers.
func (h *Headphones) settled(out []float32) bool {
	for _, f := range h.filter {
		// The bound keeps the output, at any valid gain, a float32 zero.
		if !(math.Abs(f) < 1e-300) || math.Float64bits(h.pole*f+0) != math.Float64bits(f) {
			return false
		}
	}
	for _, y := range out {
		// Adding a positive zero would clear this sign.
		if math.Float32bits(y) == 1<<31 {
			return false
		}
	}
	return true
}

// The two loops below must round alike, also on processors that fuse a
// multiply and an add. Keep the shape of their expressions the same, and the
// ears in local copies: the compiler does not fuse with a value in memory.

// mixSteady renders n frames from the cursor with both ears at rest.
func (h *Headphones) mixSteady(out []float32, n int) {
	left, right := h.ears[0], h.ears[1]
	lo, ro := int(left.delay), int(right.delay)
	lt, rt := left.delay-float64(lo), right.delay-float64(ro)
	ls, rs := .75*left.shadow, .75*right.shadow
	lg, rg := left.gain*(1-.12*left.shadow), right.gain*(1-.12*right.shadow)
	lx, rx := h.history[h.cursor-lo:][:n], h.history[h.cursor-ro:][:n]
	// Each sample is also the older neighbour of the next one.
	lp, rp := float64(h.history[h.cursor-lo-1]), float64(h.history[h.cursor-ro-1])
	pole, rest := h.pole, 1-h.pole
	lf, rf := h.filter[0], h.filter[1]
	for i, x := range lx {
		l, r := float64(x), float64(rx[i])
		lv, rv := l+(lp-l)*lt, r+(rp-r)*rt
		lp, rp = l, r
		lf = pole*lf + rest*lv
		rf = pole*rf + rest*rv
		lv += ls * (lf - lv)
		rv += rs * (rf - rv)
		y := out[2*i : 2*i+2 : 2*i+2]
		y[0] += float32(lg * lv)
		y[1] += float32(rg * rv)
	}
	h.filter = [2]float64{lf, rf}
}

// mixMoving renders n frames from the cursor on the way to target. They
// begin at frame start of a Mix call that is total frames long.
func (h *Headphones) mixMoving(out []float32, n, start, total int, target *[2]ear) {
	a, b := h.ears[0], h.ears[1]
	ad, as, ag := target[0].delay-a.delay, target[0].shadow-a.shadow, target[0].gain-a.gain
	bd, bs, bg := target[1].delay-b.delay, target[1].shadow-b.shadow, target[1].gain-b.gain
	pole, rest := h.pole, 1-h.pole
	lf, rf := h.filter[0], h.filter[1]
	for i := range n {
		t := float64(start+i+1) / float64(total)
		lv := delayed(h.history, h.cursor+i, a.delay+ad*t)
		rv := delayed(h.history, h.cursor+i, b.delay+bd*t)
		ls, rs := a.shadow+as*t, b.shadow+bs*t
		lf = pole*lf + rest*lv
		rf = pole*rf + rest*rv
		// Blend in the low-passed signal off axis. The shelf and broadband
		// reduction are approximations, not a measured listener response.
		lv += .75 * ls * (lf - lv)
		rv += .75 * rs * (rf - rv)
		y := out[2*i : 2*i+2 : 2*i+2]
		y[0] += float32((a.gain + ag*t) * (1 - .12*ls) * lv)
		y[1] += float32((b.gain + bg*t) * (1 - .12*rs) * rv)
	}
	h.filter = [2]float64{lf, rf}
}

func delayed(history []float32, cursor int, delay float64) float64 {
	offset := int(delay)
	pair := history[cursor-offset-1:][:2]
	x := float64(pair[1])
	return x + (float64(pair[0])-x)*(delay-float64(offset))
}
