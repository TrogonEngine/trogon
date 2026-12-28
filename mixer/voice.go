package mixer

import "math"

// setSpeed takes a finite, non-negative speed; zero means 1.
func (v *voice) setSpeed(speed float32) {
	if speed == 0 {
		speed = 1
	}
	v.speed = float64(clamp(speed, 1./16, 16))
	v.ratio = v.speed * v.pitch.value
}

// fadeStep is the change per frame of a fade of the given length.
func (m *Mixer) fadeStep(seconds float32) float64 {
	return 1 / max(1, float64(min(60, seconds))*float64(m.format.Rate))
}

// stop releases a voice. An authored fade keeps it among the mixed voices,
// where it counts with the level it still has, and frees it at the end.
// Repeating a Stop never makes the fade longer.
func (m *Mixer) stop(v *voice, fade float32) {
	if fade <= 0 {
		if v.swellStep < 0 {
			return
		}
		fade = v.FadeOut
	}
	if fade <= 0 || v.envelope == 0 && !v.active || v.swell == 0 {
		if v.envelope == 0 {
			*v = voice{} // silent: the slot is free for the next command
			return
		}
		v.stopping = true
		v.active = false
		return
	}
	if step := -v.swell * m.fadeStep(fade); v.swellStep >= 0 || step < v.swellStep {
		v.swellStep = step
	}
}

// faded advances an authored fade by one frame and reports its end.
func (v *voice) faded() bool {
	v.swell += v.swellStep
	if v.swell >= 1 {
		v.swell, v.swellStep = 1, 0
	}
	// The last step can land a rounding error above zero.
	return v.swellStep < 0 && v.swell < -v.swellStep/2
}

// cubic reads the clip between frames through a Catmull-Rom spline.
func (v *voice) cubic(channel int) float32 {
	i := int(v.phase)
	t := float32(v.phase - float64(i))
	x0, x1, x2, x3 := v.at(i-1, channel), v.at(i, channel), v.at(i+1, channel), v.at(i+2, channel)
	return spline(x0, x1, x2, x3, t)
}

func spline(x0, x1, x2, x3, t float32) float32 {
	return x1 + .5*t*(x2-x0+t*(2*x0-5*x1+4*x2-x3+t*(3*(x1-x2)+x3-x0)))
}

// at reads one frame near the cursor, across the loop point.
func (v *voice) at(i, channel int) float32 {
	c := v.Clip
	if span := c.LoopEnd - c.LoopStart; c.LoopEnd > 0 {
		if i >= c.LoopEnd {
			i = c.LoopStart + (i-c.LoopEnd)%span
		} else if i < c.LoopStart && v.looped {
			i += span
		}
	}
	i = min(max(i, 0), len(c.PCM)/c.Channels-1)
	return c.PCM[i*c.Channels+min(channel, c.Channels-1)]
}

// feed sends one frame to the reverb of the voice's room. A level change, and
// the move to another room, take the few milliseconds of a voice fade.
func (m *Mixer) feed(v *voice, j int, l, r float32) {
	goal := v.sendLevel
	if v.sendRoom != v.room {
		if goal = 0; v.send == 0 {
			v.sendRoom, goal = v.room, v.sendLevel
		}
	}
	if v.send < goal {
		v.send = min(goal, v.send+m.fade)
	} else if v.send > goal {
		v.send = max(goal, v.send-m.fade)
	}
	to := m.reverbs[v.sendRoom]
	if to == nil || v.send == 0 {
		return
	}
	if v.Spatial {
		l = .5*l + .5*r
		r = l
	}
	g := v.send * v.envelope * float32(v.swell)
	to.in[2*j] += l * g
	to.in[2*j+1] += r * g
	to.fed = true
}

// muffle passes one frame through the filter of a closed door, by the share
// the door has while it opens or shuts.
func (v *voice) muffle(l, r, alpha float32) (float32, float32) {
	share := float32(v.place.value[2])
	if share == 0 {
		v.filter = [2]float32{l, r} // where the next door to shut begins
		return l, r
	}
	v.filter[0] += alpha * (l - v.filter[0])
	v.filter[1] += alpha * (r - v.filter[1])
	if share == 1 {
		return v.filter[0], v.filter[1]
	}
	return l + share*(v.filter[0]-l), r + share*(v.filter[1]-r)
}

// steady reports that nothing but the pitch of a clip can change from here to
// the end of the block: the voice is fully in or virtual, at its level. Such a
// voice is rendered in runs, with the same arithmetic as frame by frame.
func (v *voice) steady() bool {
	if v.swellStep != 0 || v.place.left > 0 || v.pitch.left > 0 && v.Clip.Stream != nil {
		return false
	}
	if v.active {
		return v.envelope == 1
	}
	return v.envelope == 0 && !v.stopping
}

// take reads the next frames of a steady voice and returns how many there
// were. ended means that the voice is over after them.
func (m *Mixer) take(v *voice, l, r []float32) (n int, ended bool) {
	if s := v.native; s != nil {
		n = s.fill(l, r, v.rate, &m.gaps)
		return n, n < len(l)
	}
	if s := v.Clip.Stream; s != nil {
		for j := range l {
			var done bool
			if l[j], r[j], done = s.Next(v.rate); done {
				return j, true
			}
		}
		return len(l), false
	}
	return v.play(l, r, m.format.Rate)
}

// play reads a clip. A virtual voice only moves its cursor, and a mono clip
// leaves r alone.
func (v *voice) play(l, r []float32, rate int) (n int, ended bool) {
	c := v.Clip
	pcm, ch := c.PCM, c.Channels
	frames := len(pcm) / ch
	last := frames
	if c.LoopEnd > 0 {
		last = c.LoopEnd
	}
	end, pace := float64(last), float64(c.Rate)/float64(rate)
	phase, ratio := v.phase, v.ratio
	gliding, audible := v.pitch.left > 0, v.active
	r = r[:len(l)]
	for j := range l {
		if gliding {
			ratio = v.speed * v.pitch.next()
			gliding = v.pitch.left > 0
		}
		if audible {
			i := int(phase)
			t := float32(phase - float64(i))
			// Frames next to an end or a loop point take the long way.
			first := 1
			if v.looped {
				first += c.LoopStart
			}
			switch {
			case ratio == 1 && i+1 < last:
				x := pcm[i*ch:][:ch+1]
				l[j] = x[0] + (x[ch]-x[0])*t
				if ch == 2 {
					x = pcm[i*2+1:][:3]
					r[j] = x[0] + (x[2]-x[0])*t
				}
			case ratio != 1 && i >= first && i+2 < last && ch == 1:
				x := pcm[i-1:][:4]
				l[j] = spline(x[0], x[1], x[2], x[3], t)
			case ratio != 1 && i >= first && i+2 < last:
				x := pcm[2*i-2:][:8]
				l[j] = spline(x[0], x[2], x[4], x[6], t)
				r[j] = spline(x[1], x[3], x[5], x[7], t)
			case ratio == 1:
				v.phase = phase
				l[j], r[j] = v.sample(0), v.sample(1)
			default:
				v.phase = phase
				l[j], r[j] = v.cubic(0), v.cubic(1)
			}
		}
		phase += pace * ratio
		if phase >= end {
			if c.LoopEnd == 0 {
				return j + 1, true
			}
			phase = float64(c.LoopStart) + math.Mod(phase-end, float64(c.LoopEnd-c.LoopStart))
			v.looped = true
		}
	}
	v.phase, v.ratio = phase, ratio
	return len(l), false
}

// renderRun mixes a steady voice from frame at of the block to its end, or to
// the end of the voice, and returns the number of frames mixed. mono takes
// the sound of a spatial voice instead of out.
func (m *Mixer) renderRun(v *voice, at int, out, mono []float32) int {
	ch := m.format.Channels
	size := len(out)/ch - at
	l, r := m.scratch.left[:size], m.scratch.right[:size]
	n, ended := m.take(v, l, r)
	if !v.active {
		if ended {
			*v = voice{}
		}
		return 0
	}
	l, r = l[:n], r[:n]
	single := v.Clip.Stream == nil && v.Clip.Channels == 1
	// See renderBlock for the order and the reasons of these steps.
	defuse(l)
	if single {
		r = l
	} else {
		defuse(r)
	}
	if v.sendLevel > 0 || v.send > 0 {
		m.feedRun(v, at, l, r)
	}
	still := false
	if v.filtered {
		still = smooth(l, &v.filter[0], m.alpha)
		if single {
			// Both sides have had the same input from the start.
			v.filter[1] = v.filter[0]
		} else {
			still = smooth(r, &v.filter[1], m.alpha) && still
		}
	} else if n > 0 {
		v.filter = [2]float32{l[n-1], r[n-1]} // as in muffle
	}
	// The envelope of a steady voice is 1.
	swell := float32(v.swell)
	left, right := float32(v.place.value[0])*swell, float32(v.place.value[1])*swell
	r = r[:len(l)]
	switch {
	case still:
		if mono != nil {
			x := (.5*l[0] + .5*r[0]) * swell
			for j := range l {
				mono[at+j] = x
			}
			break
		}
		x, y := l[0]*left, r[0]*right
		addStill(out[at*ch:][:n*ch], x, y, ch)
	case mono != nil:
		mono = mono[at:][:len(l)]
		for j, x := range l {
			mono[j] = (.5*x + .5*r[j]) * swell
		}
	case ch == 1:
		out = out[at:][:len(l)]
		for j, x := range l {
			x *= left
			y := r[j] * right
			out[j] += (x + y) * .5
		}
	default:
		out = out[at*ch:]
		for j, x := range l {
			x *= left
			y := r[j]
			y *= right
			o := out[j*ch:][:2]
			o[0] += x
			o[1] += y
		}
	}
	if ended {
		*v = voice{}
	}
	return n
}

// defuse silences invalid samples.
func defuse(x []float32) {
	for i, v := range x {
		if !finiteSample(v) {
			x[i] = 0
		}
	}
}

// smooth is the low-pass of a closed door. In silence its state decays to a
// few times the smallest number there is, and would stay there. Arithmetic on
// such denormals is over ten times slower, here and in the panners after it, so
// a silent run ends the decay at zero. still reports a run of one value.
func smooth(x []float32, state *float32, alpha float32) (still bool) {
	z := *state
	if len(x) > 0 && x[0] == 0 && z+alpha*(x[0]-z) == z && silent(x) {
		if -smallestNormal < z && z < smallestNormal {
			z, *state = 0, 0
		}
		for i := range x {
			x[i] = z
		}
		return true
	}
	for i, v := range x {
		z += alpha * (v - z)
		x[i] = z
	}
	*state = z
	return false
}

// smallestNormal is the smallest float32 that is not a denormal.
const smallestNormal = 0x1p-126

func silent(x []float32) bool {
	for _, v := range x {
		if v != 0 {
			return false
		}
	}
	return true
}

// addStill mixes a voice that has the same value in every frame.
func addStill(out []float32, x, y float32, ch int) {
	if ch == 1 {
		x = (x + y) * .5
		for i := range out {
			out[i] += x
		}
		return
	}
	for i := 0; i+1 < len(out); i += ch {
		out[i] += x
		out[i+1] += y
	}
}

// feedRun is feed for a run of frames.
func (m *Mixer) feedRun(v *voice, at int, l, r []float32) {
	j := 0
	for ; j < len(l) && (v.send != v.sendLevel || v.send > 0 && v.sendRoom != v.room); j++ {
		m.feed(v, at+j, l[j], r[j])
	}
	to := m.reverbs[v.sendRoom]
	if j == len(l) || to == nil || v.send == 0 {
		return
	}
	g := v.send * v.envelope * float32(v.swell)
	in := to.in[2*(at+j):]
	l, r = l[j:], r[j:][:len(l)-j]
	for i, x := range l {
		y := r[i]
		if v.Spatial {
			x = .5*x + .5*y
			y = x
		}
		o := in[2*i:][:2]
		o[0] += x * g
		o[1] += y * g
	}
	to.fed = true
}
