package mixer

import "math"

// compress applies one gain to every channel. The detector takes the peak of
// the frame; the static curve with its quadratic knee gives a reduction in
// dB, which is held by the release and then smoothed by the attack.
func (s *insert) compress(x []float32, ch int, key []float32) {
	for i, j := 0, 0; i < len(x); i, j = i+ch, j+1 {
		if s.param.left > 0 {
			s.param.tick()
			s.derive()
		}
		w, frame := s.mix.next(), x[i:i+ch]
		var level float32
		if key != nil {
			level = key[j]
		} else {
			level = peak(frame)
		}
		p := &s.param.value
		var over float64
		if float64(level) > s.coef[0] {
			over = reduction(20*math.Log10(float64(level)), p[1], p[2], p[3])
		}
		held := s.comp[0]
		held = max(over, held+s.speed[1]*(over-held))
		s.comp[0] = flush64(held)
		s.comp[1] = flush64(s.comp[1] + s.speed[0]*(held-s.comp[1]))
		gain := p[0]
		if s.comp[1] > 0 {
			gain *= math.Exp(-s.comp[1] * (math.Ln10 / 20))
		}
		gain = 1 + w*(gain-1)
		for k, v := range frame {
			frame[k] = flush(float32(float64(v) * gain))
		}
	}
}

// reduction is the static curve in dB; slope is 1-1/ratio.
func reduction(level, threshold, slope, knee float64) float64 {
	over := level - threshold
	switch {
	case 2*over <= -knee:
		return 0
	case 2*over < knee:
		over += knee / 2
		return slope * over * over / (2 * knee)
	}
	return slope * over
}

// window is the look-ahead of a limiter. The gain each frame needs is held at
// its minimum over the window and then averaged over it, so the gain arrives
// at the value a peak needs on the frame where the delayed peak leaves.
type window struct {
	audio []float32 // interleaved, one window long
	gains []int64   // fixed point: the running sum must not drift
	sum   int64
	at    int
	heard int // frames since the reset, up to one window

	low         []float64 // ascending minima, a ring
	when        []uint64
	first, held int
	frame       uint64
	gain        float64
}

const unity = 1 << 30

// lookAhead is 1.5 ms.
func lookAhead(rate int) int { return rate*3/2000 + 1 }

func newWindow(rate, channels int) *window {
	n := lookAhead(rate)
	w := &window{audio: make([]float32, n*channels), gains: make([]int64, n), low: make([]float64, n), when: make([]uint64, n)}
	w.reset()
	return w
}

func (w *window) reset() {
	clear(w.audio)
	for i := range w.gains {
		w.gains[i] = unity
	}
	w.sum = unity * int64(len(w.gains))
	w.at, w.heard, w.first, w.held, w.frame, w.gain = 0, 0, 0, 0, 0, 1
}

// next takes the gain the newest frame needs and returns the one to apply to
// the oldest, which is then at the cursor.
func (w *window) next(need, release float64) float64 {
	return w.push(min(w.hold(need), w.gain+release*(1-w.gain)))
}

// hold returns the least gain that any frame in the window needs.
func (w *window) hold(need float64) float64 {
	n := len(w.gains)
	for w.held > 0 && w.low[(w.first+w.held-1)%n] >= need {
		w.held--
	}
	if w.held > 0 && w.frame-w.when[w.first] >= uint64(n) {
		w.first = (w.first + 1) % n
		w.held--
	}
	i := (w.first + w.held) % n
	w.low[i], w.when[i] = need, w.frame
	w.held++
	w.frame++
	return w.low[w.first]
}

// push advances the window by one frame and returns the average gain.
func (w *window) push(gain float64) float64 {
	n := len(w.gains)
	w.gain = gain
	fixed := int64(w.gain * unity)
	w.sum += fixed - w.gains[w.at]
	w.gains[w.at] = fixed
	if w.at++; w.at == n {
		w.at = 0
	}
	return float64(w.sum) / float64(int64(n)*unity)
}

// resample carries the window to another device rate, so that the limiter goes
// on with the frames and the gains it holds. step is how many old frames one
// new frame lasts.
func (w *window) resample(step float64, rate, ch int, ceiling float64) *window {
	r := newWindow(rate, ch)
	n, size := len(w.gains), len(r.gains)
	for back := size; back > 0; back-- {
		// Frame back of the new window falls between two old ones. The
		// newest frame it can use is the last one heard.
		at := min(float64(n), max(1, float64(back)*step))
		i := int(at)
		t := at - float64(i)
		near, far := (w.at+n-i)%n, (w.at+n-min(n, i+1))%n
		frame := r.audio[r.at*ch : (r.at+1)*ch]
		for j := range frame {
			x, y := float64(w.audio[near*ch+j]), float64(w.audio[far*ch+j])
			frame[j] = float32(x + t*(y-x))
		}
		need := 1.
		if p := float64(peak(frame)); p > ceiling {
			need = ceiling / p
		}
		gain := (float64(w.gains[near]) + t*float64(w.gains[far]-w.gains[near])) / unity
		r.push(min(r.hold(need), gain))
	}
	r.heard = w.heard * size / n
	return r
}

func (s *insert) limit(x []float32, ch int) {
	win := s.window
	n := len(win.gains)
	for i := 0; i < len(x); i += ch {
		if s.param.left > 0 {
			s.param.tick()
		}
		frame, ceiling := x[i:i+ch], s.param.value[0]
		need := 1.
		if p := float64(peak(frame)); p > ceiling {
			need = ceiling / p
		}
		in := win.at * ch
		gain := win.next(need, s.speed[1])
		out := win.at * ch
		// Until the window has filled there is nothing to fade in.
		w := 0.
		if win.heard < n {
			win.heard++
		} else {
			w = s.mix.next()
		}
		for j, v := range frame {
			win.audio[in+j] = v
			// The clamp only trims rounding, and a ceiling that is moving.
			y := min(ceiling, max(-ceiling, float64(win.audio[out+j])*gain))
			frame[j] = float32(float64(v) + w*(y-float64(v)))
		}
	}
}
