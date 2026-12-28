package binaural

import (
	"math"

	"github.com/trogonengine/trogon/mixer/audio3d"
)

// The types in this file are copies of the renderers as first released. They
// define the exact samples the current ones must produce.

type refHeadphones struct {
	history     []float32
	cursor      int
	scale, pole float64
	filter      [2]float64
	ears        [2]ear
	ready       bool
}

func newRefHeadphones(rate int) *refHeadphones {
	scale := radius * float64(rate) / speed
	return &refHeadphones{
		history: make([]float32, int(math.Ceil(scale*(math.Pi/2+1)))+2),
		scale:   scale, pole: math.Exp(-2 * math.Pi * 1600 / float64(rate)),
	}
}

func (*refHeadphones) Channels() int { return 2 }

func (h *refHeadphones) TailFrames() int {
	return len(h.history) + int(math.Ceil(-12/math.Log(h.pole)))
}

func (h *refHeadphones) Reset() {
	clear(h.history)
	h.cursor = 0
	h.filter = [2]float64{}
	h.ready = false
}

func (h *refHeadphones) targets(c audio3d.Cue) [2]ear {
	lateral := math.Sin(c.Azimuth) * math.Cos(c.Elevation)
	delay := h.scale * (math.Asin(lateral) + lateral)
	return [2]ear{
		{delay: max(0., delay), shadow: max(0., lateral), gain: c.Gain},
		{delay: max(0., -delay), shadow: max(0., -lateral), gain: c.Gain},
	}
}

func (h *refHeadphones) Mix(dst, mono []float32, c audio3d.Cue) error {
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
	for i, x := range mono {
		h.history[h.cursor] = x
		t := float64(i+1) / float64(len(mono))
		for ch, a := range h.ears {
			b := target[ch]
			d := a.delay + (b.delay-a.delay)*t
			v := h.delayed(d)
			shadow := a.shadow + (b.shadow-a.shadow)*t
			gain := a.gain + (b.gain-a.gain)*t
			h.filter[ch] = h.pole*h.filter[ch] + (1-h.pole)*v
			// Blend in the low-passed signal off axis. The shelf and broadband
			// reduction are approximations, not a measured listener response.
			v += .75 * shadow * (h.filter[ch] - v)
			dst[2*i+ch] += float32(gain * (1 - .12*shadow) * v)
		}
		h.cursor = (h.cursor + 1) % len(h.history)
	}
	h.ears = target
	return nil
}

func (h *refHeadphones) delayed(delay float64) float64 {
	offset := int(delay)
	i := h.cursor - offset
	if i < 0 {
		i += len(h.history)
	}
	j := i - 1
	if j < 0 {
		j += len(h.history)
	}
	x := float64(h.history[i])
	return x + (float64(h.history[j])-x)*(delay-float64(offset))
}

type refMeasured struct {
	bank          []filter
	history       []float32
	cursor, prior int
	gain          float64
}

func newRefMeasured(responses []Response) *refMeasured {
	h := &refMeasured{prior: -1}
	size := 0
	for _, r := range responses {
		h.bank = append(h.bank, filter{unit(r.Azimuth, r.Elevation), r.Left, r.Right})
		size = max(size, len(r.Left))
	}
	h.history = make([]float32, size)
	return h
}

func (*refMeasured) Channels() int { return 2 }

func (h *refMeasured) TailFrames() int { return len(h.history) - 1 }

func (h *refMeasured) Reset() {
	clear(h.history)
	h.cursor = 0
	h.prior = -1
	h.gain = 0
}

func (h *refMeasured) nearest(c audio3d.Cue) int {
	dir := unit(c.Azimuth, c.Elevation)
	high := -2.
	best := 0
	for i := range h.bank {
		v := h.bank[i].vector
		if dot := v[0]*dir[0] + v[1]*dir[1] + v[2]*dir[2]; dot > high {
			best, high = i, dot
		}
	}
	return best
}

func (h *refMeasured) convolve(index int) (float64, float64) {
	f := &h.bank[index]
	var l, r float64
	pos := h.cursor
	for i := range f.left {
		value := float64(h.history[pos])
		l += value * float64(f.left[i])
		r += value * float64(f.right[i])
		pos--
		if pos < 0 {
			pos = len(h.history) - 1
		}
	}
	return l, r
}

func (h *refMeasured) Mix(dst, mono []float32, c audio3d.Cue) error {
	if len(dst)%2 != 0 || len(dst)/2 != len(mono) {
		return audio3d.ErrBuffer
	}
	if !c.Valid() {
		return audio3d.ErrCue
	}
	if len(mono) == 0 {
		return nil
	}
	next := h.nearest(c)
	if h.prior < 0 {
		h.prior, h.gain = next, c.Gain
	}
	for i, x := range mono {
		h.history[h.cursor] = x
		t := float64(i+1) / float64(len(mono))
		l, r := h.convolve(next)
		if h.prior != next {
			a, b := h.convolve(h.prior)
			l = a + (l-a)*t
			r = b + (r-b)*t
		}
		gain := h.gain + (c.Gain-h.gain)*t
		dst[i*2] += float32(l * gain)
		dst[i*2+1] += float32(r * gain)
		h.cursor = (h.cursor + 1) % len(h.history)
	}
	h.prior, h.gain = next, c.Gain
	return nil
}
