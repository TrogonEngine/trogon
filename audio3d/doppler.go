package audio3d

import (
	"errors"
	"io"
	"math"
	"sync"
	"sync/atomic"
)

// Doppler computes a playback ratio from velocities relative to the medium,
// in metres per second. The radial axis points from listener to source.
// Motion toward each other raises pitch. Zero speedOfSound selects 343 m/s.
// Coincident points have no radial direction and return unity.
//
// This is a subsonic model. Limit radial speeds to 99% of sound speed
// before division, then bound playback to [0.5, 2]. Orientation and gain
// do not affect pitch.
func (l Listener) Doppler(p Point, listenerVelocity, sourceVelocity Vec3, speedOfSound float64) (float64, error) {
	if speedOfSound == 0 {
		speedOfSound = 343
	}
	delta := p.Position.relative(l.Position)
	if !(speedOfSound > 0 && speedOfSound <= math.MaxFloat64 &&
		listenerVelocity.length() <= math.MaxFloat64 && sourceVelocity.length() <= math.MaxFloat64 &&
		delta.length() <= math.MaxFloat64) {
		return 0, ErrGeometry
	}
	dir, ok := delta.unit()
	if !ok {
		return 1, nil
	}
	radial := func(v Vec3) float64 {
		return min(.99, max(-.99, v.dot(dir)/speedOfSound))
	}
	return min(2., max(.5, (1+radial(listenerVelocity))/(1+radial(sourceVelocity)))), nil
}

// ErrRatio indicates a nonfinite playback ratio or one outside [0.5, 2].
var ErrRatio = errors.New("audio3d: invalid playback ratio")

const (
	dopplerUnit   = 1 << 48
	dopplerRamp   = 128
	dopplerRadius = 16
	dopplerPhases = 128
	dopplerBands  = 16
)

// DopplerReader resamples one mono Reader at a variable playback speed.
// One goroutine owns reads. SetRatio may run concurrently. Do not copy
// a reader or share its input with another consumer.
type DopplerReader struct {
	source                  Reader
	pending                 atomic.Int64
	step, target, remaining int64
	phase                   int64
	pcm                     [256 + 3*dopplerRadius]float32
	pos, end                int
	terminal                error
}

var _ Reader = (*DopplerReader)(nil)

// NewDopplerReader prepares a resampler outside the callback. Input and
// output have the same nominal sample rate. The initial ratio is immediate.
func NewDopplerReader(src Reader, ratio float64) (*DopplerReader, error) {
	if src == nil {
		return nil, ErrSource
	}
	r := &DopplerReader{source: src, pos: dopplerRadius - 1, end: dopplerRadius - 1}
	if err := r.SetRatio(ratio); err != nil {
		return nil, err
	}
	r.step = r.pending.Load()
	r.target = r.step
	initDoppler.Do(buildDopplerFilters)
	return r, nil
}

// SetRatio publishes a new pitch target. Each read samples the latest target
// once. Changes ramp over 128 output samples, independent of block size.
func (r *DopplerReader) SetRatio(ratio float64) error {
	if !(ratio >= .5 && ratio <= 2) {
		return ErrRatio
	}
	// One fixed-point unit is less than 4e-15 input samples. Round up
	// so an exact duration does not acquire a final sample from truncation.
	r.pending.Store(int64(math.Ceil(ratio * dopplerUnit)))
	return nil
}

// ReadFloat32s fills mono output and silences any unused suffix. The last
// valid sample can accompany EOF or a source error. A stalled or malformed
// source is terminal. No more source reads occur after a terminal result.
func (r *DopplerReader) ReadFloat32s(dst []float32) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if target := r.pending.Load(); target != r.target {
		r.target, r.remaining = target, dopplerRamp
	}
	for i := range dst {
		if r.pos+dopplerRadius >= r.end && r.terminal == nil {
			r.fill()
		}
		if r.pos >= r.end {
			clear(dst[i:])
			return i, r.terminal
		}
		if r.remaining > 0 {
			r.step += (r.target - r.step) / r.remaining
			r.remaining--
		}
		if r.step == dopplerUnit && r.phase == 0 {
			dst[i] = r.pcm[r.pos]
		} else {
			dst[i] = r.interpolate()
		}
		r.phase += r.step
		r.pos += int(r.phase / dopplerUnit)
		r.phase %= dopplerUnit
	}
	if r.pos >= r.end {
		return len(dst), r.terminal
	}
	return len(dst), nil
}

// Keep 15 samples of history and 16 samples of lookahead. Extend the
// first and last values at the edges without increasing the duration.
func (r *DopplerReader) fill() {
	first := r.end == dopplerRadius-1
	start := r.pos - (dopplerRadius - 1)
	copy(r.pcm[:], r.pcm[start:r.end])
	r.end -= start
	r.pos -= start
	for r.pos+dopplerRadius >= r.end {
		buf := r.pcm[r.end : r.end+256 : r.end+256]
		n, err := r.source.ReadFloat32s(buf)
		if n < 0 || n > len(buf) {
			n, err = 0, ErrSource
		}
		if n == 0 && err == nil {
			err = io.ErrNoProgress
		}
		for j, x := range buf[:n] {
			if !(x >= -1 && x <= 1) {
				n, err = j, ErrSource
				break
			}
		}
		if first && n > 0 {
			for i := range r.pos {
				r.pcm[i] = buf[0]
			}
			first = false
		}
		r.end += n
		if err != nil {
			r.terminal = err
			for j := range dopplerRadius {
				r.pcm[r.end+j] = r.pcm[r.end-1]
			}
			return
		}
	}
}

// Interpolate both fractional phase and low-pass cutoff to avoid switching
// filters abruptly during a pitch glide. The table is built once, off-thread.
type dopplerKernel [2 * dopplerRadius]float32

var (
	initDoppler    sync.Once
	dopplerFilters [dopplerBands + 1][dopplerPhases + 1]dopplerKernel
)

func buildDopplerFilters() {
	for b := range dopplerFilters {
		cutoff := 1 / (1 + float64(b)/dopplerBands)
		for p := range dopplerFilters[b] {
			k := &dopplerFilters[b][p]
			var sum float64
			for i := range k {
				x := float64(i-(dopplerRadius-1)) - float64(p)/dopplerPhases
				weight := cutoff
				if x != 0 {
					weight = math.Sin(math.Pi*cutoff*x) / (math.Pi * x)
				}
				weight *= .5 + .5*math.Cos(math.Pi*x/dopplerRadius)
				k[i] = float32(weight)
				sum += weight
			}
			for i := range k {
				k[i] /= float32(sum)
			}
		}
	}
}

func (r *DopplerReader) interpolate() float32 {
	phase := float64(r.phase) * (float64(dopplerPhases) / dopplerUnit)
	band := float64(max(0, r.step-dopplerUnit)) * (float64(dopplerBands) / dopplerUnit)
	p, b := int(phase), min(dopplerBands-1, int(band))
	u, v := float32(phase-float64(p)), float32(band-float64(b))
	samples := (*[2 * dopplerRadius]float32)(r.pcm[r.pos-(dopplerRadius-1) : r.pos+dopplerRadius+1])
	a0, a1 := &dopplerFilters[b][p], &dopplerFilters[b][p+1]
	var sum float32
	if v == 0 {
		// At most unity speed, or exactly on a band: a+v*(c-a) is a but
		// for the sign of a zero, which cannot change sum, a sum of
		// finite terms that starts at +0.
		for i, x := range samples {
			sum += x * (a0[i] + u*(a1[i]-a0[i]))
		}
		return min(1, max(-1, sum))
	}
	c0, c1 := &dopplerFilters[b+1][p], &dopplerFilters[b+1][p+1]
	for i, x := range samples {
		a := a0[i] + u*(a1[i]-a0[i])
		c := c0[i] + u*(c1[i]-c0[i])
		sum += x * (a + v*(c-a))
	}
	return min(1, max(-1, sum))
}
