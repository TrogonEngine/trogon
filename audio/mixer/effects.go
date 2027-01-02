package mixer

import (
	"math"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// insert runs one effect slot of a bus. A parameter change glides. A change
// of effect fades to the dry signal, swaps and fades back in.
type insert struct {
	now, want a.Effect // as requested; now is the one running
	rate      int
	width     int  // channels
	mix       ramp // 0 dry, 1 effect
	param     glide

	coef  [3]float64     // derived from param
	state [32][2]float64 // per channel: filter integrators, or delay damping
	comp  [2]float64     // compressor: reduction in dB, held and smoothed
	speed [2]float64     // compressor: attack and release coefficients

	line     []float32 // delay: interleaved, MaxDelay long
	cursor   int
	age      int  // frames written since the line was last reset
	feed     ramp // delay: fades the input into a line emptied by a rate change
	from, to int  // delay: frames; shift crossfades between the two
	shift    ramp
	window   *window // limiter
}

// family groups the kinds that share state and can glide into each other.
func family(k a.EffectKind) a.EffectKind {
	if k >= a.LowPass && k <= a.HighShelf {
		return a.LowPass
	}
	return k
}

func clampEffect(e a.Effect, rate int) a.Effect {
	e.Frequency = clamp(e.Frequency, 10, .49*float32(rate))
	if e.Q == 0 {
		e.Q = math.Sqrt2 / 2
	}
	e.Q = clamp(e.Q, .1, 30)
	e.Gain = clamp(e.Gain, -36, 36)
	if e.Kind == a.Saturator {
		e.Gain = max(0, e.Gain)
	}
	e.Threshold = clamp(e.Threshold, -80, 0)
	e.Ratio = clamp(e.Ratio, 1, 100)
	e.Knee = clamp(e.Knee, 0, 40)
	e.Attack = clamp(e.Attack, .0001, 1)
	e.Release = clamp(e.Release, .005, 5)
	e.Time = clamp(e.Time, 0, a.MaxDelay)
	e.Feedback = clamp(e.Feedback, -.95, .95)
	e.Damping = clamp(e.Damping, 0, 1)
	e.Wet = clamp(e.Wet, 0, 1)
	return e
}

// glideFrames is the 20 ms over which effects change.
func glideFrames(rate int) int { return rate / 50 }

func (s *insert) set(e a.Effect, rate int) {
	s.rate = rate
	s.want = e
	switch {
	case family(s.want.Kind) == family(s.now.Kind):
		s.now = s.want
		s.tune(glideFrames(rate))
		s.mix.aim(1, glideFrames(rate))
	case s.now.Kind == a.NoEffect:
		s.adopt()
	default:
		s.mix.aim(0, glideFrames(rate))
	}
}

// adopt starts the wanted effect from silence.
func (s *insert) adopt() {
	s.now = s.want
	s.state = [32][2]float64{}
	s.comp = [2]float64{}
	s.cursor, s.age = 0, 0
	s.feed.aim(1, 0)
	if s.window != nil {
		s.window.reset()
	}
	s.tune(0)
	s.mix.aim(0, 0)
	s.mix.aim(1, glideFrames(s.rate))
}

// rerate moves the insert to another device rate. Filters, detectors, the
// limiter's window and a fade carry on; a delay starts with an empty line.
func (s *insert) rerate(rate int) {
	old := s.rate
	if old == 0 {
		return // never used
	}
	s.rate = rate
	if s.line != nil {
		s.line = newLine(rate, s.width)
		s.cursor, s.age = 0, 0
		s.feed.aim(0, 0)
		s.feed.aim(1, glideFrames(rate))
	}
	s.tune(0)
	s.mix.stretch(float64(rate) / float64(old))
	if s.window != nil {
		ceiling := 1.
		if s.now.Kind == a.Limiter {
			ceiling = s.param.value[0]
		}
		s.window = s.window.resample(float64(old)/float64(rate), rate, s.width, ceiling)
	}
}

// tune points the parameters at the effect; zero frames jump there.
func (s *insert) tune(frames int) {
	e := clampEffect(s.now, s.rate)
	var p [5]float64
	switch family(e.Kind) {
	case a.LowPass:
		p = filterParams(e, s.rate)
	case a.Compressor:
		s.speed = [2]float64{pole(e.Attack, s.rate), pole(e.Release, s.rate)}
		p = [5]float64{decibels(float64(e.Gain)), float64(e.Threshold), 1 - 1/float64(e.Ratio), float64(e.Knee)}
	case a.Limiter:
		s.speed[1] = pole(e.Release, s.rate)
		p[0] = decibels(float64(e.Threshold))
	case a.Saturator:
		p[0] = decibels(float64(e.Gain))
	case a.Delay:
		c := 1.
		if e.Damping > 0 {
			c = cutoff(20000*math.Pow(40, -float64(e.Damping)), s.rate)
		}
		p = [5]float64{float64(e.Feedback), c, float64(e.Wet)}
		s.retime(frames)
	}
	s.param.aim(p, frames)
	s.derive()
}

// derive refreshes the values computed from gliding parameters.
func (s *insert) derive() {
	p := &s.param.value
	switch family(s.now.Kind) {
	case a.LowPass:
		g := p[0]
		a1 := 1 / (1 + g*(g+p[1]))
		s.coef = [3]float64{a1, g * a1, g * g * a1}
	case a.Compressor:
		s.coef[0] = decibels(p[1] - p[3]/2) // below this level nothing happens
	case a.Saturator:
		s.coef[0] = 1 / saturate(p[0])
	}
}

// run processes whole interleaved frames in place. peaks holds the level of
// each keyed bus for the same frames.
func (s *insert) run(x []float32, ch int, peaks *[a.Buses][blockFrames]float32) {
	for at, end := 0, len(x)/ch; at < end; {
		if s.mix.left == 0 && family(s.now.Kind) != family(s.want.Kind) {
			s.adopt()
		}
		if s.now.Kind == a.NoEffect {
			return
		}
		// Stop where a fade ends, so that a swap falls on the same frame
		// whatever the block size.
		n := end - at
		if s.mix.left > 0 {
			n = min(n, s.mix.left)
		}
		part := x[at*ch : (at+n)*ch]
		switch family(s.now.Kind) {
		case a.LowPass:
			s.filter(part, ch)
		case a.Compressor:
			var key []float32
			if s.now.SideChain != a.Master {
				key = peaks[s.now.SideChain][at : at+n]
			}
			s.compress(part, ch, key)
		case a.Delay:
			s.echo(part, ch)
		case a.Saturator:
			s.saturate(part, ch)
		case a.Limiter:
			s.limit(part, ch)
		}
		at += n
	}
}

// filterParams designs a trapezoidal state-variable filter (A. Simper,
// "Solving the continuous SVF equations using trapezoidal integration", 2013).
// It has the response of the RBJ cookbook biquads, but stays well behaved
// while its parameters move. The values are g, k and the three output gains.
func filterParams(e a.Effect, rate int) [5]float64 {
	g := math.Tan(math.Pi * float64(e.Frequency) / float64(rate))
	k := 1 / float64(e.Q)
	A := math.Pow(10, float64(e.Gain)/40)
	switch e.Kind {
	case a.HighPass:
		return [5]float64{g, k, 1, -k, -1}
	case a.BandPass:
		return [5]float64{g, k, 0, k, 0}
	case a.Peaking:
		k /= A
		return [5]float64{g, k, 1, k * (A*A - 1), 0}
	case a.LowShelf:
		return [5]float64{g / math.Sqrt(A), k, 1, k * (A - 1), A*A - 1}
	case a.HighShelf:
		return [5]float64{g * math.Sqrt(A), k, A * A, k * (1 - A) * A, 1 - A*A}
	}
	return [5]float64{g, k, 0, 0, 1}
}

func (s *insert) filter(x []float32, ch int) {
	for i := 0; i < len(x); i += ch {
		if s.param.left > 0 {
			s.param.tick()
			s.derive()
		}
		w, c, m := s.mix.next(), &s.coef, &s.param.value
		frame := x[i : i+ch]
		for j, v := range frame {
			z := &s.state[j&31]
			in := float64(v)
			v3 := in - z[1]
			v1 := c[0]*z[0] + c[1]*v3
			v2 := z[1] + c[1]*z[0] + c[2]*v3
			z[0] = flush64(2*v1 - z[0])
			z[1] = flush64(2*v2 - z[1])
			out := m[2]*in + m[3]*v1 + m[4]*v2
			frame[j] = flush(float32(in + w*(out-in)))
		}
	}
}

// saturate is a rational approximation of tanh that reaches 1 at 3.
func saturate(x float64) float64 {
	if x >= 3 {
		return 1
	}
	if x <= -3 {
		return -1
	}
	return x * (27 + x*x) / (27 + 9*x*x)
}

// The curve is scaled to keep full scale at full scale: drive raises
// everything below it.
func (s *insert) saturate(x []float32, ch int) {
	for i := 0; i < len(x); i += ch {
		if s.param.left > 0 {
			s.param.tick()
			s.derive()
		}
		w, drive, scale := s.mix.next(), s.param.value[0], s.coef[0]
		for j, v := range x[i : i+ch] {
			in := float64(v)
			x[i+j] = float32(in + w*(saturate(in*drive)*scale-in))
		}
	}
}

// retime points the delay at its new length, crossfading the two taps. A
// change during a crossfade waits for it, so a swept time never clicks.
func (s *insert) retime(frames int) {
	if frames > 0 && s.shift.left > 0 {
		return
	}
	// The line can be shorter than asked when the device rate rose after
	// the producer allocated it.
	d := int(math.Round(float64(clamp(s.now.Time, 0, a.MaxDelay)) * float64(s.rate)))
	d = max(1, min(d, s.frames()-1))
	s.from, s.to = s.to, d
	s.shift.aim(0, 0)
	if frames > 0 && s.from != d {
		s.shift.aim(1, frames)
	} else {
		s.from = d
	}
}

func (s *insert) frames() int { return len(s.line) / s.width }

func (s *insert) echo(x []float32, ch int) {
	size := len(s.line) / ch
	for i := 0; i < len(x); i += ch {
		if s.param.left > 0 {
			s.param.tick()
		}
		if s.shift.left > 0 {
			if s.shift.next(); s.shift.left == 0 {
				s.from = s.to
				s.retime(glideFrames(s.rate))
			}
		}
		w, p, t := s.mix.next(), &s.param.value, s.shift.value
		fed := w * s.feed.next()
		at, was := s.tap(s.to, size)*ch, s.tap(s.from, size)*ch
		for j, v := range x[i : i+ch] {
			var y float64
			if s.age >= s.to {
				y = float64(s.line[at+j])
			}
			if s.from != s.to {
				var old float64
				if s.age >= s.from {
					old = float64(s.line[was+j])
				}
				y = old + t*(y-old)
			}
			z := &s.state[j][0]
			*z = flush64(*z + p[1]*(y-*z))
			// The input fades in with the effect: the first echo of a delay
			// inserted in the middle of a sound must not start on an edge.
			s.line[s.cursor*ch+j] = flush(float32(float64(v)*fed + p[0]**z))
			x[i+j] = float32(float64(v) + w*p[2]**z)
		}
		if s.cursor++; s.cursor == size {
			s.cursor = 0
		}
		s.age = min(s.age+1, size)
	}
}

func (s *insert) tap(delay, size int) int {
	at := s.cursor - delay
	if at < 0 {
		at += size
	}
	return at
}

// strip is the chain of one bus.
type strip struct {
	slots [a.MaxEffects]insert
	// split buses are summed apart from the others. It never turns off again:
	// merging the buffers would change the rounding, and with it the output,
	// at a moment that depends on the block size.
	split bool
	busy  bool // has had an effect, or a listening compressor
	keyed bool // some compressor listens to this bus
}

func (b *strip) run(x []float32, ch int, peaks *[a.Buses][blockFrames]float32) {
	for i := range b.slots {
		b.slots[i].run(x, ch, peaks)
	}
}

func (m *Mixer) setChain(c *a.Command, k *kit) {
	if c.Bus >= a.Buses || c.Chain.Validate() != nil {
		m.dropped.Add(1)
		return
	}
	b := &m.strips[c.Bus]
	for i, e := range c.Chain {
		s := &b.slots[i]
		s.width = m.format.Channels
		if k != nil {
			if k.lines[i] != nil {
				s.line = k.lines[i]
			}
			if k.windows[i] != nil {
				s.window = k.windows[i]
			}
		}
		s.set(e, m.format.Rate)
		if e.Kind != a.NoEffect {
			b.split, b.busy = true, true
		}
		if e.Kind == a.Compressor && e.SideChain != a.Master {
			key := &m.strips[e.SideChain]
			key.split, key.busy, key.keyed = true, true, true
		}
	}
}

// isolate bounds the bus mixes and measures the side chains, before any
// chain runs. The order of the buses then does not matter to a side chain.
func (m *Mixer) isolate(samples int) {
	ch := m.format.Channels
	for i := a.Music; i < a.Buses; i++ {
		b := &m.strips[i]
		if !b.busy {
			continue
		}
		x := m.scratch.buses[i][:samples]
		for j, v := range x {
			x[j] = tame(v)
		}
		if b.keyed {
			for j := range samples / ch {
				m.scratch.peaks[i][j] = peak(x[j*ch : (j+1)*ch])
			}
		}
	}
}

func peak(frame []float32) float32 {
	var p float32
	for _, v := range frame {
		p = max(p, v, -v)
	}
	return p
}
