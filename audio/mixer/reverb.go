package mixer

import (
	"math"
	"math/bits"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

const (
	taps      = 8
	diffusers = 3
	// A room below -120 dBFS is asleep and costs nothing.
	silence = 1e-12
)

// spread keeps the delays of the network apart from each other, around a mean
// that comes from the room size.
func spread() [taps]float64 { return [taps]float64{.62, .70, .79, .89, 1.00, 1.12, 1.26, 1.42} }

func diffusion() [diffusers]float64 { return [diffusers]float64{.0017, .0037, .0061} }

const diffuse = .5

// frame is one instant of the delay network.
type frame = [taps]float32

// reverb is the feedback delay network of one room (Jot and Chaigne, 1991):
// eight delay lines, a one-pole damping filter after each, and an orthogonal
// matrix that mixes them back into each other. The matrix keeps energy, so the
// decay depends only on the gain of each line and the network is stable for
// any gain below 1, also while the parameters move.
type reverb struct {
	want  a.Reverb // clamped
	tuned a.Reverb // what the lines are set to, or gliding to
	rate  int

	in    [2 * blockFrames]float32 // the sends of this block
	fed   bool
	awake bool
	quiet int // frames without input or audible energy
	age   int // frames since waking, up to what the rings hold; older samples are from before the sleep

	dc     [2][2]float64
	block  float64
	pre    [][2]float32
	smear  [diffusers][][2]float32
	smears [diffusers]int
	ring   []frame
	clock  int // shared write position; overflow is harmless under a mask
	low    frame

	from, to       [taps]int
	preFrom, preTo int
	shift          ramp

	left         int // frames until gain and damp reach their targets
	gain, gainTo [taps]float32
	damp, dampTo [taps]float32
	drive, wet   ramp
	open, muffle ramp // how much of the room reaches the listener
	muffled      frame
}

func newReverb(rate int) *reverb {
	r := &reverb{}
	pow2 := func(seconds float64) int { return 1 << bits.Len(uint(seconds*float64(rate))+128) }
	r.ring = make([]frame, pow2(meanPath(60)*spread()[taps-1]))
	r.pre = make([][2]float32, pow2(.25))
	for i, d := range diffusion() {
		r.smear[i] = make([][2]float32, pow2(d))
	}
	return r
}

// meanPath is the time between reflections in a cube: four times the volume
// over the surface, at the speed of sound.
func meanPath(size float32) float64 { return float64(size) * 2 / 3 / 343 }

func clampReverb(r a.Reverb) a.Reverb {
	return a.Reverb{
		Decay: clamp(r.Decay, .1, 20), Size: clamp(r.Size, 1, 60), Damping: clamp(r.Damping, 0, 1),
		PreDelay: clamp(r.PreDelay, 0, .25), Wet: clamp(r.Wet, 0, 4),
	}
}

func prime(n int) bool {
	for i := 2; i*i <= n; i++ {
		if n%i == 0 {
			return false
		}
	}
	return n > 1
}

func (r *reverb) live() bool { return r != nil && r.want.Wet > 0 }

func (r *reverb) set(w a.Reverb, rate int) {
	w = clampReverb(w)
	if w.Wet == 0 {
		// The tail keeps its shape while it fades.
		w = r.want
		w.Wet = 0
	}
	r.want, r.rate = w, rate
	r.block = math.Exp(-2 * math.Pi * 20 / float64(rate))
	for i, d := range diffusion() {
		r.smears[i] = max(1, min(int(d*float64(rate)), len(r.smear[i])-1))
	}
	frames := rate / 20
	if !r.awake {
		frames = 0
	}
	r.wet.aim(float64(w.Wet), frames)
	r.resize(frames)
	if frames == 0 {
		r.settle()
	}
}

// damping returns the coefficient of the low-pass after a line that loses
// pass dB each time round. Its loss at 5 kHz shortens the decay there by the
// damping, as far as the low frequencies allow.
func damping(pass, share, cos float64, rate int) float64 {
	h := decibels(pass * (1/(1-.95*share) - 1))
	// Solve the one-pole for a gain of h, which is at most 1. In this form
	// the result lies between 0 and 1 whatever the rounding: the square root
	// is never below 1, and an h of zero makes it infinite.
	c := 2 / (1 + math.Sqrt(1+2*(1-h*h)/(h*h*(1-cos))))
	// The pole also acts on the lows. Keep it above 1 kHz, and where it adds
	// no more than a tenth to the loss of the line at 300 Hz.
	return max(c, cutoff(max(1000, 300*math.Sqrt(43.4/-pass)), rate))
}

// resize crossfades the delay lines to the current Size and PreDelay, and
// aims the gains that give those lines the current Decay. A change during a
// crossfade waits for it.
func (r *reverb) resize(frames int) {
	if frames > 0 && (r.shift.left > 0 || r.want == r.tuned) {
		return
	}
	r.tuned = r.want
	w, rate := &r.want, float64(r.rate)
	r.from, r.preFrom = r.to, r.preTo
	r.preTo = min(int(float64(w.PreDelay)*rate), len(r.pre)-1)
	last, mean := 1, 0.
	// 5 kHz is where Damping is defined. A slower device takes its highest band.
	cos := math.Cos(2 * math.Pi * min(5000/rate, .45))
	for i, s := range spread() {
		d := max(last+1, int(meanPath(w.Size)*s*rate))
		for !prime(d) {
			d++
		}
		last = d
		r.to[i] = min(d, len(r.ring)-1)
		// The level falls by 60 dB in Decay seconds, so by this much per pass.
		pass := -60 * float64(r.to[i]) / (float64(w.Decay) * rate)
		r.gainTo[i] = float32(decibels(pass))
		mean += pass / taps
		r.dampTo[i] = float32(damping(pass, float64(w.Damping), cos, r.rate))
	}
	// Steady noise settles at the level of the send.
	g := decibels(mean)
	r.drive.aim(math.Sqrt(1-g*g), frames)
	r.left = frames
	r.shift.aim(0, 0)
	if frames > 0 {
		r.shift.aim(1, frames)
	} else {
		r.from, r.preFrom = r.to, r.preTo
	}
}

// settle lands every glide. Nothing is audible when it runs.
func (r *reverb) settle() {
	r.gain, r.damp, r.left = r.gainTo, r.dampTo, 0
	r.from, r.preFrom = r.to, r.preTo
	r.shift.aim(0, 0)
	for _, p := range []*ramp{&r.drive, &r.wet, &r.open, &r.muffle} {
		p.aim(p.target, 0)
	}
}

// transmit sets how much of the room the listener hears through the doors.
func (r *reverb) transmit(closed uint8, rate int) {
	open, muffle := 1., 1.
	switch closed {
	case 0:
		muffle = 0
	case 1:
		open = .25
	default:
		open = .0625
	}
	frames := rate / 10
	if !r.awake {
		frames = 0
	}
	r.open.aim(open, frames)
	r.muffle.aim(muffle, frames)
}

// hadamard mixes the lines with an orthogonal matrix.
func hadamard(x *frame) {
	a0, a1, a2, a3 := x[0]+x[1], x[0]-x[1], x[2]+x[3], x[2]-x[3]
	a4, a5, a6, a7 := x[4]+x[5], x[4]-x[5], x[6]+x[7], x[6]-x[7]
	b0, b1, b2, b3 := a0+a2, a1+a3, a0-a2, a1-a3
	b4, b5, b6, b7 := a4+a6, a5+a7, a4-a6, a5-a7
	const s = .35355339059327373 // 1/sqrt(8)
	x[0], x[1], x[2], x[3] = s*(b0+b4), s*(b1+b5), s*(b2+b6), s*(b3+b7)
	x[4], x[5], x[6], x[7] = s*(b0-b4), s*(b1-b5), s*(b2-b6), s*(b3-b7)
}

// routes returns the order and the signs in which the matrix feeds the lines:
// output route[i], with the sign turn[i], enters line i. The plain matrix
// would return part of each line to itself, always with the same sign, and
// one speaker would end up 3 dB louder than the other.
func routes() (route [taps]int, turn [taps]float32) {
	return [taps]int{5, 2, 7, 0, 3, 6, 1, 4}, [taps]float32{1, -1, 1, 1, -1, 1, -1, -1}
}

// tailPairs returns the two lines that each pair of speakers hears. Each
// output of the matrix is a different mix of all the lines, which makes any
// two of them uncorrelated. The numbers of a pair differ in at least two bits
// so that a sound sent to one side also comes back on both. The highest
// speakers have to share with the lower ones across the room.
func tailPairs() [5][2]int { return [5][2]int{{1, 2}, {0, 5}, {3, 4}, {6, 0}, {7, 1}} }

// process adds the room to dst and clears its sends. speakers lists the
// left and right channels of each pair in the layout.
func (r *reverb) process(dst []float32, ch int, speakers [][2]uint8, alpha float32) {
	if !r.awake && !r.fed {
		return
	}
	share := 1 / math.Sqrt(float64(len(speakers)))
	if r.steady(len(dst) / ch) {
		r.run(dst, ch, speakers, alpha, share)
	} else {
		r.walk(dst, ch, speakers, alpha, share)
	}
}

// walk is process frame by frame, for a room that wakes, changes or falls
// asleep.
func (r *reverb) walk(dst []float32, ch int, speakers [][2]uint8, alpha float32, share float64) {
	route, turn := routes()
	tails := tailPairs()
	n := len(dst) / ch
	mask, preMask := len(r.ring)-1, len(r.pre)-1
	for j := range n {
		in := [2]float32{tame(r.in[2*j]), tame(r.in[2*j+1])}
		heard := in[0] != 0 || in[1] != 0
		if !r.awake {
			if !heard {
				continue
			}
			r.awake, r.quiet, r.age = true, 0, 0
			r.dc, r.low, r.muffled = [2][2]float64{}, frame{}, frame{}
		}
		drive := float32(r.drive.next())
		for k, x := range in {
			z := &r.dc[k]
			y := flush64(float64(x) - z[0] + float64(r.block*z[1]))
			z[0], z[1] = float64(x), y
			in[k] = float32(y) * drive
		}
		// The gains end on the same frame as the crossfade below, which may
		// then start the next one for both.
		if r.left > 0 {
			r.left--
			for i := range r.gain {
				if r.left == 0 {
					r.gain[i], r.damp[i] = r.gainTo[i], r.dampTo[i]
					continue
				}
				f := 1 / float32(r.left+1)
				r.gain[i] += (r.gainTo[i] - r.gain[i]) * f
				r.damp[i] += (r.dampTo[i] - r.damp[i]) * f
			}
		}
		t := float32(1)
		if r.shift.left > 0 {
			if t = float32(r.shift.next()); r.shift.left == 0 {
				r.from, r.preFrom = r.to, r.preTo
				if r.want != r.tuned {
					r.resize(r.rate / 20)
					t = 0
				}
			}
		}
		r.pre[r.clock&preMask] = in
		in = [2]float32{}
		if r.preTo <= r.age {
			in = r.pre[(r.clock-r.preTo)&preMask]
		}
		if r.preFrom != r.preTo {
			var old [2]float32
			if r.preFrom <= r.age {
				old = r.pre[(r.clock-r.preFrom)&preMask]
			}
			in[0], in[1] = old[0]+t*(in[0]-old[0]), old[1]+t*(in[1]-old[1])
		}
		for i := range r.smear {
			s := r.smear[i]
			m := len(s) - 1
			var z [2]float32
			if r.smears[i] <= r.age {
				z = s[(r.clock-r.smears[i])&m]
			}
			v := [2]float32{flush(in[0] + diffuse*z[0]), flush(in[1] + diffuse*z[1])}
			s[r.clock&m] = v
			in[0], in[1] = z[0]-diffuse*v[0], z[1]-diffuse*v[1]
		}
		var x frame
		for i := range x {
			var y float32
			if r.to[i] <= r.age {
				y = r.ring[(r.clock-r.to[i])&mask][i]
			}
			if r.from[i] != r.to[i] {
				var old float32
				if r.from[i] <= r.age {
					old = r.ring[(r.clock-r.from[i])&mask][i]
				}
				y = old + t*(y-old)
			}
			r.low[i] = flush(r.low[i] + r.damp[i]*(y-r.low[i]))
			x[i] = r.low[i]
		}
		hadamard(&x)
		w := &r.ring[r.clock&mask]
		var energy float32
		for i := range w {
			w[i] = r.gain[i]*turn[i]*x[route[i]] + in[i&1]
			energy += w[i] * w[i]
		}
		r.clock++
		r.age = min(r.age+1, len(r.ring)+len(r.pre))
		if heard || energy > silence {
			r.quiet = 0
		} else if r.quiet <= r.patience() {
			r.quiet++
		} else if r.left == 0 {
			r.awake = false
			r.settle()
			continue
		}
		if muffle := float32(r.muffle.next()); muffle > 0 || r.muffle.left > 0 {
			for i := range x {
				r.muffled[i] = flush(r.muffled[i] + alpha*(x[i]-r.muffled[i]))
				x[i] += muffle * (r.muffled[i] - x[i])
			}
		}
		level := float32(r.wet.next() * r.open.next() * share)
		if ch == 1 {
			dst[j] += (x[tails[0][0]] + x[tails[0][1]]) * .5 * level
			continue
		}
		for i, pair := range speakers {
			dst[j*ch+int(pair[0])] += x[tails[i][0]] * level
			dst[j*ch+int(pair[1])] += x[tails[i][1]] * level
		}
	}
	if r.fed {
		clear(r.in[:])
		r.fed = false
	}
}

// patience is how many quiet frames put the room to sleep. By then a sound
// has left every line.
func (r *reverb) patience() int { return r.to[taps-1] + r.preTo + len(r.smear[diffusers-1]) }

// steady reports that nothing glides, that the room stays awake for the next
// n frames, and that its lines hold nothing from before its last sleep.
func (r *reverb) steady(n int) bool {
	return r.awake && r.quiet+n <= r.patience() && r.age >= max(r.to[taps-1], r.preTo, len(r.smear[diffusers-1])) &&
		r.left == 0 && r.shift.left == 0 && r.drive.left == 0 && r.wet.left == 0 && r.open.left == 0 && r.muffle.left == 0
}

func lowpass(z, y, damp float32) float32 { return flush(z + damp*(y-z)) }

// run is walk for a steady room, with the same arithmetic. It takes one
// stage after the other through the whole block, which it keeps in r.in.
func (r *reverb) run(dst []float32, ch int, speakers [][2]uint8, alpha float32, share float64) {
	n := len(dst) / ch
	in, pre, ring := r.in[:2*n], r.pre, r.ring
	drive := float32(r.drive.value)
	loud := 0 // frames up to the last one with input
	x0, y0, x1, y1 := r.dc[0][0], r.dc[0][1], r.dc[1][0], r.dc[1][1]
	// The conversion of a product, here and in walk, keeps a compiler that
	// fuses multiply and add from doing so in only one of the two.
	for j := range n {
		x := in[2*j:][:2]
		left, right := tame(x[0]), tame(x[1])
		if left != 0 || right != 0 {
			loud = j + 1
		}
		y0 = flush64(float64(left) - x0 + float64(r.block*y0))
		y1 = flush64(float64(right) - x1 + float64(r.block*y1))
		x0, x1 = float64(left), float64(right)
		w := &pre[(r.clock+j)&(len(pre)-1)]
		w[0], w[1] = float32(y0)*drive, float32(y1)*drive
		z := &pre[(r.clock+j-r.preTo)&(len(pre)-1)]
		x[0], x[1] = z[0], z[1]
	}
	r.dc = [2][2]float64{{x0, y0}, {x1, y1}}
	for i, s := range r.smear {
		for j := range n {
			x := in[2*j:][:2]
			z := &s[(r.clock+j-r.smears[i])&(len(s)-1)]
			z0, z1 := z[0], z[1]
			v0, v1 := flush(x[0]+diffuse*z0), flush(x[1]+diffuse*z1)
			w := &s[(r.clock+j)&(len(s)-1)]
			w[0], w[1] = v0, v1
			x[0], x[1] = z0-diffuse*v0, z1-diffuse*v1
		}
	}
	if loud > 0 {
		r.quiet = 0
	}
	route, turn := routes()
	tails := tailPairs()
	gain, damp, to := r.gain, r.damp, r.to
	for i := range gain {
		gain[i] *= turn[i]
		route[i] &= taps - 1 // for the compiler
	}
	muffle, level := float32(r.muffle.value), float32(r.wet.value*r.open.value*share)
	// The filters of the lines stay in registers.
	l0, l1, l2, l3 := r.low[0], r.low[1], r.low[2], r.low[3]
	l4, l5, l6, l7 := r.low[4], r.low[5], r.low[6], r.low[7]
	var x frame
	for j := range n {
		clock := r.clock + j
		l0 = lowpass(l0, ring[(clock-to[0])&(len(ring)-1)][0], damp[0])
		l1 = lowpass(l1, ring[(clock-to[1])&(len(ring)-1)][1], damp[1])
		l2 = lowpass(l2, ring[(clock-to[2])&(len(ring)-1)][2], damp[2])
		l3 = lowpass(l3, ring[(clock-to[3])&(len(ring)-1)][3], damp[3])
		l4 = lowpass(l4, ring[(clock-to[4])&(len(ring)-1)][4], damp[4])
		l5 = lowpass(l5, ring[(clock-to[5])&(len(ring)-1)][5], damp[5])
		l6 = lowpass(l6, ring[(clock-to[6])&(len(ring)-1)][6], damp[6])
		l7 = lowpass(l7, ring[(clock-to[7])&(len(ring)-1)][7], damp[7])
		x[0], x[1], x[2], x[3], x[4], x[5], x[6], x[7] = l0, l1, l2, l3, l4, l5, l6, l7
		hadamard(&x)
		w := &ring[clock&(len(ring)-1)]
		for i := 0; i < taps; i += 2 {
			w[i] = gain[i]*x[route[i]] + in[2*j]
			w[i+1] = gain[i+1]*x[route[i+1]] + in[2*j+1]
		}
		if j >= loud {
			// Squares of a very faint input would be denormal. They are
			// not needed while there is one.
			var energy float32
			for _, y := range w {
				energy += y * y
			}
			if r.quiet++; energy > silence {
				r.quiet = 0
			}
		}
		if muffle > 0 {
			for i := range x {
				r.muffled[i] = flush(r.muffled[i] + alpha*(x[i]-r.muffled[i]))
				x[i] += muffle * (r.muffled[i] - x[i])
			}
		}
		if ch == 1 {
			dst[j] += (x[tails[0][0]] + x[tails[0][1]]) * .5 * level
			continue
		}
		for i, pair := range speakers {
			dst[j*ch+int(pair[0])] += x[tails[i][0]] * level
			dst[j*ch+int(pair[1])] += x[tails[i][1]] * level
		}
	}
	r.low = frame{l0, l1, l2, l3, l4, l5, l6, l7}
	r.clock += n
	r.age = min(r.age+n, len(ring)+len(pre))
	clear(r.in[:])
	r.fed = false
}

func (m *Mixer) setReverb(c *a.Command, k *kit) {
	if c.Room >= rooms || c.Reverb.Validate() != nil {
		m.dropped.Add(1)
		return
	}
	r := m.reverbs[c.Room]
	if k != nil && k.reverb != nil {
		r = k.reverb
		m.reverbs[c.Room] = r
		r.transmit(m.graph.closed[c.Room], m.format.Rate)
	}
	if r != nil {
		r.set(c.Reverb, m.format.Rate)
	}
}

// transmit follows the listener and the doors.
func (m *Mixer) transmit() {
	for i, r := range m.reverbs {
		if r != nil {
			r.transmit(m.graph.closed[i], m.format.Rate)
		}
	}
}
