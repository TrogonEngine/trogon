package binaural

import (
	"errors"
	"math"

	"github.com/trogonengine/trogon/mixer/audio3d"
)

// Response is a directional pair of time-domain head-related impulse
// responses (HRIRs). Angles use audio3d.Cue conventions. Responses must
// already use the playback sample rate and include any desired ear delays.
type Response struct {
	Azimuth, Elevation float64
	Left, Right        []float32
}

// ErrResponse indicates an empty, malformed or oversized impulse bank.
var ErrResponse = errors.New("binaural: invalid impulse response bank")

type direction [3]float64

func unit(az, el float64) direction {
	s, c := math.Sincos(az)
	y, r := math.Sincos(el)
	return direction{s * r, y, c * r}
}

type filter struct {
	vector      direction
	left, right []float32
}

// Measured convolves the mono history with the nearest measured direction.
// Moving between directions crossfades both responses over one Mix block.
type Measured struct {
	bank               []filter
	history            []float64 // newest first, contiguous
	keep               int       // samples before the current one that a response reaches
	cursor             int       // the newest sample; earlier slots are free
	quiet              int       // zero samples at the start of history
	prior              int
	gain               float64
	nearby             int // the entry nearest to the direction below
	azimuth, elevation float64
}

var _ audio3d.Renderer = (*Measured)(nil)

// NewMeasured copies a caller-supplied bank of 1–4096 responses. Each pair
// must contain equal-length, finite channels of 1–512 taps. No response
// data is bundled. The first entry wins angular ties.
func NewMeasured(responses []Response) (*Measured, error) {
	if len(responses) == 0 || len(responses) > 4096 {
		return nil, ErrResponse
	}
	h := &Measured{bank: make([]filter, len(responses)), prior: -1}
	size := 0
	for i, r := range responses {
		cue := audio3d.Cue{Azimuth: r.Azimuth, Elevation: r.Elevation}
		if !cue.Valid() || len(r.Left) == 0 || len(r.Left) != len(r.Right) || len(r.Left) > 512 {
			return nil, ErrResponse
		}
		for k, x := range r.Left {
			if !(math.Abs(float64(x)) <= math.MaxFloat32 && math.Abs(float64(r.Right[k])) <= math.MaxFloat32) {
				return nil, ErrResponse
			}
		}
		h.bank[i] = filter{unit(r.Azimuth, r.Elevation), append([]float32(nil), r.Left...), append([]float32(nil), r.Right...)}
		size = max(size, len(r.Left))
	}
	h.history = make([]float64, size-1+block)
	h.keep = size - 1
	h.cursor, h.quiet = block, h.keep
	h.nearby = h.nearest(audio3d.Cue{})
	return h, nil
}

// Channels returns two, left first.
func (*Measured) Channels() int { return 2 }

// TailFrames returns the number of silent input frames needed to drain history.
func (h *Measured) TailFrames() int { return h.keep }

// Reset clears sample and direction history for a new voice.
func (h *Measured) Reset() {
	clear(h.history)
	h.cursor, h.quiet = block, h.keep
	h.prior = -1
	h.gain = 0
}

func (h *Measured) nearest(c audio3d.Cue) int {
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

// convolve filters one frame, whose newest sample is x[0].
func (f *filter) convolve(x []float64) (l, r float64) {
	right := f.right[:len(f.left)]
	x = x[:len(f.left)]
	for i, a := range f.left {
		l += x[i] * float64(a)
		r += x[i] * float64(right[i])
	}
	return l, r
}

// convolve4 filters four frames at once; x[0] is the newest sample of the
// last. Every sum adds its products in the order convolve does, but the sums
// do not wait for each other.
func (f *filter) convolve4(l, r *[4]float64, x []float64) {
	right := f.right[:len(f.left)]
	x3, x2, x1 := x[0], x[1], x[2]
	x = x[3:][:len(f.left)]
	var l0, l1, l2, l3, r0, r1, r2, r3 float64
	for i, x0 := range x {
		a, b := float64(f.left[i]), float64(right[i])
		l0 += x0 * a
		r0 += x0 * b
		l1 += x1 * a
		r1 += x1 * b
		l2 += x2 * a
		r2 += x2 * b
		l3 += x3 * a
		r3 += x3 * b
		x3, x2, x1 = x2, x1, x0
	}
	*l = [4]float64{l0, l1, l2, l3}
	*r = [4]float64{r0, r1, r2, r3}
}

// Mix adds the filtered signal, applying the cue's amplitude after convolution.
func (h *Measured) Mix(dst, mono []float32, c audio3d.Cue) error {
	if len(dst)%2 != 0 || len(dst)/2 != len(mono) {
		return audio3d.ErrBuffer
	}
	if !c.Valid() {
		return audio3d.ErrCue
	}
	if len(mono) == 0 {
		return nil
	}
	if c.Azimuth != h.azimuth || c.Elevation != h.elevation {
		h.nearby = h.nearest(c)
		h.azimuth, h.elevation = c.Azimuth, c.Elevation
	}
	next := h.nearby
	if h.prior < 0 {
		h.prior, h.gain = next, c.Gain
	}
	for start := 0; start < len(mono); {
		if h.cursor == 0 {
			h.cursor = block
			copy(h.history[h.cursor:], h.history[:h.keep])
		}
		n := min(h.cursor, len(mono)-start)
		in := mono[start : start+n]
		for i, x := range in {
			h.history[h.cursor-1-i] = float64(x)
		}
		h.cursor -= n
		out := dst[2*start : 2*(start+n)]
		silent := h.quiet >= h.keep
		h.quiet = trailingZeros(in, h.quiet)
		if silent && h.quiet >= h.keep+n {
			// The sums are all zero. Adding one still clears the sign of a
			// negative zero in the output.
			for i := range out {
				out[i] += 0
			}
		} else {
			h.mix(out, n, start, len(mono), next, c.Gain)
		}
		start += n
	}
	h.prior, h.gain = next, c.Gain
	return nil
}

// mix renders the newest n frames of history. They begin at frame start of a
// Mix call that is total frames long.
func (h *Measured) mix(out []float32, n, start, total, next int, target float64) {
	var l, r, a, b [4]float64
	for i := 0; i < n; {
		count := 4
		if i+4 <= n {
			x := h.history[h.cursor+n-4-i:]
			h.bank[next].convolve4(&l, &r, x)
			if h.prior != next {
				h.bank[h.prior].convolve4(&a, &b, x)
			}
		} else {
			count = 1
			x := h.history[h.cursor+n-1-i:]
			l[0], r[0] = h.bank[next].convolve(x)
			if h.prior != next {
				a[0], b[0] = h.bank[h.prior].convolve(x)
			}
		}
		for k := range count {
			t := float64(start+i+k+1) / float64(total)
			l, r := l[k], r[k]
			if h.prior != next {
				l = a[k] + (l-a[k])*t
				r = b[k] + (r-b[k])*t
			}
			gain := h.gain + (target-h.gain)*t
			out[2*(i+k)] += float32(l * gain)
			out[2*(i+k)+1] += float32(r * gain)
		}
		i += count
	}
}
