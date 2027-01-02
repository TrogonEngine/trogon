package mixer

import (
	"math"
	"testing"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// scene drives a stereo mixer with one room, in seconds.
type scene struct {
	*Mixer
	next uint32
}

func newScene() *scene { return &scene{Mixer: New(stereo, 4)} }

func (s *scene) room(r a.Reverb) { s.Submit(a.Command{Kind: a.SetReverb, Reverb: r}) }

func (s *scene) shot(pcm []float32) {
	s.next++
	c := play(s.next, a.SFX, &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: pcm})
	c.Sound.Send = 1
	s.Submit(c)
}

// sec renders in callbacks of 10 ms and returns the last second of them.
func (s *scene) sec(t float64) []float32 {
	rate := s.format.Rate
	var out []float32
	for left := int(math.Round(t * float64(rate))); left > 0; {
		n := min(left, rate/100)
		b := make([]float32, 2*n)
		s.Render(b)
		if left <= rate {
			out = append(out, b...)
		}
		left -= n
	}
	return out
}

func top(x []float32) float64 { return float64(peak(x)) }

// The damping pole used to round to zero in a large, short, damped room: the
// lines froze on whatever they held.
func TestReverbAlwaysDrains(t *testing.T) {
	s := newScene()
	s.room(a.Hall)
	s.shot(sine(200, .5, 48000, 24000))
	s.sec(.5)
	s.room(a.Reverb{Decay: .5, Size: 60, Damping: 1, Wet: 1})
	if x := s.sec(20); top(x) != 0 || s.reverbs[0].awake {
		t.Fatalf("room still at %g, awake %v", top(x), s.reverbs[0].awake)
	}
	for _, rate := range []int{8000, 48000, 384000} {
		for _, decay := range []float32{.1, 1, 20} {
			for _, size := range []float32{1, 10, 60} {
				for _, damping := range []float32{0, .5, .9, 1} {
					r := newRoom(a.Reverb{Decay: decay, Size: size, Damping: damping, Wet: 1}, rate)
					for i, d := range r.damp {
						if !(d > .01 && d <= 1 && r.gain[i] < 1) {
							t.Fatalf("%d Hz, %+v: pole %g, gain %g", rate, r.want, d, r.gain[i])
						}
					}
				}
			}
		}
	}
}

func TestDampingLeavesTheLows(t *testing.T) {
	const rate, seconds = 48000, 4
	// Many tones, so that single modes of the room average out.
	in := make([]float32, 2*seconds*rate)
	for hz := 100; hz <= 300; hz += 3 {
		for i, v := range sine(float64(hz), .02, rate, seconds*rate) {
			in[2*i] += v * float32(1-2*(hz/3&1))
			in[2*i+1] = in[2*i]
		}
	}
	for _, p := range []a.Reverb{{Decay: 1, Size: 25}, {Decay: 1, Size: 40}, {Decay: .5, Size: 60}, {Decay: .1, Size: 60}, {Decay: 1, Size: 3}} {
		for _, damping := range []float32{.5, .9, 1} {
			p.Damping, p.Wet = damping, 1
			x := newRoom(p, rate).through(in, seconds*rate)[2*2*rate:]
			if db := 10 * math.Log10(power(x)/power(in[2*2*rate:])); math.Abs(db) > 2 {
				t.Errorf("%+v: lows come back at %.1f dB", p, db)
			}
		}
	}
}

// A room that wakes must not play what it held when it fell asleep.
func TestSleepingRoomForgets(t *testing.T) {
	for _, longer := range []a.Reverb{{Decay: 2, Size: 1, Wet: 1, PreDelay: .25}, {Decay: 2, Size: 60, Wet: 1}, {Decay: 2, Size: 60, Wet: 1, PreDelay: .25}} {
		s := newScene()
		s.room(a.Reverb{Decay: .1, Size: 1, Wet: 1})
		s.shot(sine(760, .5, 48000, 2400))
		s.sec(60)
		s.room(longer)
		s.shot([]float32{1e-4, 0})
		if got := top(s.sec(1)); got == 0 || got > 1e-5 {
			t.Errorf("%+v: peak %g after a click of 5e-7", longer, got)
		}
	}
}

// Of several settings in quick succession the last one wins, also when the
// room falls asleep at any point between them.
func TestLastOfQuickReverbChangesWins(t *testing.T) {
	last := a.Reverb{Decay: 5, Size: 30, Wet: 1}
	for wait := .05; wait < .21; wait += .02 {
		s := newScene()
		s.room(a.Reverb{Decay: .1, Size: 20, Wet: 1})
		s.shot([]float32{.5, -.5, .5})
		s.sec(wait)
		for _, r := range []a.Reverb{{Decay: .1, Size: 21, Wet: 1}, {Decay: .1, Size: 22, Wet: 1}, last} {
			s.room(r)
			s.sec(1. / 30)
		}
		s.sec(20)
		s.shot(sine(760, .5, 48000, 2400))
		s.sec(1)
		if got := top(s.sec(.5)); got < .05 || s.reverbs[0].tuned != last {
			t.Errorf("wait %.2f s: tail at %g, lines set to %+v", wait, got, s.reverbs[0].tuned)
		}
	}
	// Repeating the settings must not keep a silent room awake either.
	s := newScene()
	for range 60 {
		s.room(a.SmallRoom)
		if s.sec(1. / 30); s.next == 0 {
			s.shot([]float32{.5, -.5})
		}
	}
	if s.reverbs[0].awake {
		t.Error("resending the settings keeps the room awake")
	}
}

// Values are clamped for the rate in use, not for good.
func TestRateChangeKeepsTheRequest(t *testing.T) {
	chain := a.Chain{{Kind: a.LowPass, Frequency: 15000}, {Kind: a.Delay, Time: 1.9, Wet: .5}, {Kind: a.HighShelf, Frequency: 1e6, Gain: 3}}
	moved, fresh := newScene(), newScene()
	for _, s := range []*scene{moved, fresh} {
		s.Submit(a.Command{Kind: a.SetChain, Bus: a.SFX, Chain: chain})
		s.room(a.Cave)
		s.sec(.1)
	}
	for _, rate := range []int{8000, 48000} {
		if err := moved.SetRate(rate); err != nil {
			t.Fatal(err)
		}
		moved.sec(.1)
	}
	for i := range chain {
		got, want := &moved.strips[a.SFX].slots[i], &fresh.strips[a.SFX].slots[i]
		if got.param.value != want.param.value || got.to != want.to {
			t.Errorf("slot %d: %v, delay %d; want %v, %d", i, got.param.value, got.to, want.param.value, want.to)
		}
	}
	if got, want := moved.reverbs[0], fresh.reverbs[0]; got.to != want.to || got.gain != want.gain || got.damp != want.damp || got.preTo != want.preTo {
		t.Error("reverb changed across the rates")
	}
}

// A limiter and a compressor carry on through a rate change: no burst, no
// gap, and no jump in time.
func TestRateChangeKeepsDynamics(t *testing.T) {
	for _, kind := range []a.EffectKind{a.Limiter, a.Compressor} {
		for _, rate := range []int{44100, 96000, 8000} {
			s := newScene()
			s.Submit(a.Command{Kind: a.SetChain, Bus: a.Master, Chain: a.Chain{{Kind: kind, Threshold: -20, Ratio: 100, Attack: .01, Release: 1}}})
			s.Submit(play(1, a.SFX, &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: sine(100, .8, 48000, 48000), LoopEnd: 48000}))
			before := s.sec(1.0025)
			if err := s.SetRate(rate); err != nil {
				t.Fatal(err)
			}
			after := s.sec(.5)
			limit := .1 * 1.15 // a compressor of 100:1 leaves a little over
			if kind == a.Limiter {
				limit = .1 + 1e-6
			}
			if got := top(after); got > limit || got < .08 {
				t.Errorf("kind %d at %d Hz: peak %g", kind, rate, got)
			}
			// Fit the sine on each side of the change and compare phases.
			mono := func(x []float32) []float32 {
				y := make([]float32, len(x)/2)
				for i := range y {
					y[i] = x[2*i]
				}
				return y
			}
			phase := func(x []float32, rate int, from float64) float64 {
				var sin, cos float64
				for i, v := range x {
					a, b := math.Sincos(2 * math.Pi * 100 * (from + float64(i)/float64(rate)))
					sin, cos = sin+float64(v)*a, cos+float64(v)*b
				}
				return math.Atan2(cos, sin)
			}
			pre, post := mono(before), mono(after)
			jump := math.Remainder(phase(pre[len(pre)-4800:], 48000, -.1)-phase(post[:rate/10], rate, 0), 2*math.Pi) / (2 * math.Pi * 100)
			if math.Abs(jump) > 3e-5 {
				t.Errorf("kind %d at %d Hz: jumps %.2f ms", kind, rate, 1000*jump)
			}
			// The first samples continue the last ones.
			if step := math.Abs(float64(post[0] - pre[len(pre)-1])); step > 2*math.Pi*100*.11/float64(min(rate, 48000)) {
				t.Errorf("kind %d at %d Hz: edge of %g", kind, rate, step)
			}
		}
	}
}

// A fading voice counts for what it still sounds like.
func TestFadingVoiceIsStolen(t *testing.T) {
	m := New(stereo, 1)
	b := make([]float32, 2*480)
	old := play(1, a.SFX, tone(0))
	old.Sound.FadeOut = 10
	m.Submit(old)
	for range 60 {
		m.Render(b)
	}
	m.Submit(a.Command{Kind: a.Stop, ID: 1})
	m.Submit(play(2, a.SFX, tone(0)))
	heard := -1
	for i := range 1000 {
		m.Render(b)
		if m.Audible(2) {
			heard = i
			break
		}
	}
	// The fade passes the 3 dB of the hysteresis after 2.92 s.
	if heard < 285 || heard > 300 {
		t.Fatalf("heard after %d0 ms", heard)
	}
	if m.Steals() != 1 || m.Audible(1) {
		t.Fatal("both play", m.Steals())
	}
	// A sound that is still fading in does not push out a louder one, and
	// does once it has passed it.
	m = New(stereo, 1)
	soft := play(1, a.SFX, tone(0))
	soft.Sound.Gain = .25
	m.Submit(soft)
	for range 60 {
		m.Render(b)
	}
	in := play(2, a.SFX, tone(0))
	in.Sound.FadeIn = 2
	m.Submit(in)
	for i := range 100 {
		m.Render(b)
		if want := i > 71; m.Audible(2) != want && i != 70 && i != 71 {
			t.Fatalf("after %d0 ms: audible %v", i, !want)
		}
	}
}

// Rounding used to put the pole just above 1 for a damping near zero, and the
// room grew until it clipped.
func TestDampingPoleIsBounded(t *testing.T) {
	shares := []float32{0, math.SmallestNonzeroFloat32, 1e-40, 6.456542e-13, .25, .5, .9, 1}
	for x := float32(1e-38); x < 1; x *= 1.37 {
		shares = append(shares, x)
	}
	for _, rate := range []int{8000, 44100, 48000, 384000} {
		cos := math.Cos(2 * math.Pi * min(5000/float64(rate), .45))
		for _, size := range []float32{1, 2, 7.3, 60} {
			for _, decay := range []float32{.1, .7, 4.5, 20} {
				for _, s := range spread() {
					pass := -60 * meanPath(size) * s / float64(decay)
					bare := damping(pass, 0, cos, rate)
					for _, share := range shares {
						c := damping(pass, float64(share), cos, rate)
						if !(c > 0 && c <= 1) || bare != 1 || share < 1e-6 && c < .99 {
							t.Fatalf("%d Hz, %g m, %g s, damping %g: pole %g", rate, size, decay, share, c)
						}
					}
				}
			}
		}
	}
	var level [2][4]float64
	for i, d := range []float32{0, 6.456542e-13} {
		s := newScene()
		s.room(a.Reverb{Decay: 20, Size: 2, Damping: d, Wet: 1})
		s.shot([]float32{.5})
		s.sec(1)
		for j := range level[i] {
			level[i][j] = power(s.sec(1))
		}
	}
	for j, want := range level[0] {
		if got := level[1][j]; math.Abs(got/want-1) > .01 || j > 0 && got >= level[1][j-1] {
			t.Fatalf("powers %g, undamped %g", level[1], level[0])
		}
	}
}

// What enters an empty delay line or room after a rate change fades in, while
// the dry sound carries on.
func TestRateChangeStartsEchoesSoftly(t *testing.T) {
	step := func(x []float32) float64 {
		var top float64
		for i := 2; i < len(x); i++ {
			top = max(top, math.Abs(float64(x[i]-x[i-2])))
		}
		return top
	}
	tone := &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: sine(100, .4, 48000, 48000), LoopEnd: 48000}
	for _, rate := range []int{44100, 96000} {
		s := newScene()
		s.Submit(a.Command{Kind: a.SetChain, Bus: a.SFX, Chain: a.Chain{{Kind: a.Delay, Time: .1, Wet: 1}}})
		s.Submit(play(1, a.SFX, tone))
		s.sec(1.0025)
		if err := s.SetRate(rate); err != nil {
			t.Fatal(err)
		}
		x := s.sec(.5)
		if got := step(x); got > .015 {
			t.Errorf("delay at %d Hz: step of %g", rate, got)
		}
		// Only the dry tone for the first tenth of a second, at full level.
		for i := range rate / 10 {
			if want := .4 * math.Cos(2*math.Pi*100*float64(i)/float64(rate)); math.Abs(float64(x[2*i])-want) > .001 {
				t.Fatalf("dry frame %d at %g, want %g", i, x[2*i], want)
			}
		}
		// The room alone: the dry sound is taken away.
		var out [2][]float32
		for i, send := range []float32{0, 1} {
			s := newScene()
			s.room(a.Reverb{Decay: 1, Size: 10, Wet: 1})
			c := play(1, a.SFX, tone)
			c.Sound.Gain, c.Sound.Send = .5, send
			s.Submit(c)
			s.sec(1.0025)
			if err := s.SetRate(rate); err != nil {
				t.Fatal(err)
			}
			out[i] = s.sec(.5)
		}
		for i := range out[1] {
			out[1][i] -= out[0][i]
		}
		if got := step(out[1]); got > .015 || top(out[1]) < .05 {
			t.Errorf("room at %d Hz: step of %g, peak %g", rate, got, top(out[1]))
		}
	}
}

// The frame counters of a room have 31 bits on a 32-bit build: half a day.
func TestRoomOutlivesItsCounters(t *testing.T) {
	s := newScene()
	s.room(a.Hall)
	c := play(1, a.SFX, &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: sine(440, .5, 48000, 48000), LoopEnd: 48000})
	c.Sound.Send = 1
	s.Submit(c)
	s.sec(3)
	r := s.reverbs[0]
	held := func() float64 {
		var top float32
		for _, f := range r.ring {
			top = max(top, peak(f[:]))
		}
		return float64(top)
	}
	want := held()
	// Keep the position within each ring, and end one second before the wrap.
	size := max(len(r.ring), len(r.pre))
	r.clock += (math.MaxInt - 48000 - r.clock) / size * size
	r.age = max(r.age, min(r.age+math.MaxInt-3*48000, math.MaxInt-48000))
	for range 10 {
		x := s.sec(1)
		if got := held(); math.Abs(got/want-1) > .3 || power(x) == 0 {
			t.Fatalf("lines at %g, want %g; clock %d, age %d", got, want, r.clock, r.age)
		}
		if r.clock < 0 && r.age > 0 {
			break
		}
	}
	if r.clock > 0 {
		t.Fatal("never wrapped")
	}
	// Settings that never stop changing keep a silent room from sleeping.
	s.Submit(a.Command{Kind: a.Stop, ID: 1})
	s.sec(20)
	if r.awake {
		t.Fatal("awake after the wrap")
	}
	s.shot([]float32{.5, -.5})
	s.sec(.01)
	r.quiet = math.MaxInt - 10
	s.room(a.Reverb{Decay: .1, Size: 2, Wet: 1})
	s.sec(.04)
	if r.quiet < 0 {
		t.Fatal("quiet wrapped")
	}
}

// A voice in its last 5 ms keeps its direction and bus on the new panners.
func TestRateChangeDuringStop(t *testing.T) {
	for _, mode := range []string{"stereo", "headphones", "5.1"} {
		m := spatialMixer(t, mode, 4)
		ch := m.format.Channels
		m.Submit(a.Command{Kind: a.SetChain, Bus: a.UI, Chain: a.Chain{{Kind: a.HighPass, Frequency: 10}}})
		for id, bus := range []a.Bus{a.SFX, a.UI, a.Music} {
			c := emitter(uint32(id), 1, 0, -1)
			c.Sound.Bus, c.Sound.Gain = bus, .5
			m.Submit(c)
		}
		b := make([]float32, ch*4800)
		m.Render(b)
		for id := range uint32(3) {
			m.Submit(a.Command{Kind: a.Stop, ID: id})
		}
		m.Render(b[:ch*24])
		last := b[ch*23+1] // the right channel: the emitter is on that side
		if err := m.SetRate(44100); err != nil {
			t.Fatal(err)
		}
		m.Render(b[:ch*176])
		if got := b[1]; got < .99*last || got > last {
			t.Errorf("%s: %g before and %g after the change", mode, last, got)
		}
	}
}

// edges is the largest step between two samples of the left channel, from the
// last one of the render before.
func edges(x []float32, from float32) (top float64) {
	for i := 0; i < len(x); i += 2 {
		top, from = max(top, math.Abs(float64(x[i]-from))), x[i]
	}
	return top
}

// No command cuts a sound off or lets it jump: a tone keeps its slope, at
// whatever point of its wave the command arrives.
func TestCommandsDoNotClick(t *testing.T) {
	door := func(closed bool) a.Command { return a.Command{Kind: a.Door, From: 0, To: 1, Closed: closed} }
	levels := func(master, music float32) a.Command {
		return a.Command{Kind: a.Levels, Gains: [a.Buses]float32{master, music, 1, 1, 1}}
	}
	c := play(1, a.Music, &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: sine(100, .5, 48000, 48000), LoopEnd: 48000})
	c.Sound.Pose.Position[2] = -1
	quiet := c
	quiet.Kind, quiet.Sound.Gain = a.Move, 0
	for _, mode := range []string{"plain", "headphones", "5.1"} {
		for _, tc := range []struct {
			name    string
			spatial bool
			before  a.Command
			after   a.Command
		}{
			{"mute", false, levels(1, 1), levels(1, 0)},
			{"unmute", false, levels(1, 0), levels(1, 1)},
			{"master", false, levels(1, 1), levels(0, 1)},
			{"gain", false, levels(1, 1), quiet},
			{"spatial gain", true, levels(1, 1), quiet},
			{"shut", true, door(false), door(true)},
			{"open", true, door(true), door(false)},
			{"stop", false, levels(1, 1), a.Command{Kind: a.Stop, ID: 1}},
			{"replay", false, levels(1, 1), c},
			{"spatial replay", true, levels(1, 1), c},
		} {
			for at := range 24 {
				m := New(stereo, 2)
				if mode != "plain" {
					m = spatialMixer(t, mode, 2)
				}
				ch := m.format.Channels
				render := func(frames int) []float32 {
					b, x := make([]float32, frames*ch), make([]float32, 0, 2*frames)
					m.Render(b)
					for i := 0; i < len(b); i += ch {
						x = append(x, b[i], b[i+1])
					}
					return x
				}
				c, after := c, tc.after
				if c.Sound.Spatial = tc.spatial; tc.name == "shut" || tc.name == "open" {
					c.Sound.Pose.Room = 1
				}
				if after.Kind == a.Play {
					after = c
				}
				m.Submit(tc.before)
				m.Submit(c)
				was := render(4800 + 20*at)
				m.Submit(after)
				if got := edges(render(960), was[len(was)-2]); got > .012 {
					t.Errorf("%s, %s at %d: step of %g", mode, tc.name, at, got)
					break
				}
			}
		}
	}
	// Muted in silence, the next sound does not slip through.
	for _, frames := range []int{0, 480} {
		m := New(stereo, 1)
		b := make([]float32, 960)
		m.Render(b[:2*frames])
		m.Submit(levels(0, 1))
		m.Submit(c)
		if m.Render(b); top(b) != 0 {
			t.Error("muted sound at", top(b))
		}
	}
}

// After a sound took over an ID, commands reach the new sound while the old
// one fades out. A stream has one reader, which the new sound takes over.
func TestReplayTakesTheID(t *testing.T) {
	m := New(stereo, 4)
	b := make([]float32, 960)
	c := play(1, a.SFX, tone(0))
	m.Submit(c)
	m.Render(b)
	m.Submit(c)
	c.Kind, c.Sound.Gain = a.Move, .5
	m.Submit(c)
	m.Render(b[:200])
	if v := m.find(1); v == nil || v.Gain != .5 || !m.Audible(1) || !m.voices[0].stopping || m.Mixed() != 1 {
		t.Fatalf("new voice %+v", v)
	}
	m.Render(b)
	if b[958] != .125 || m.voices[0].Clip != nil {
		t.Fatal("the old sound goes on", b[958])
	}
	m.Submit(a.Command{Kind: a.Stop, ID: 1})
	m.Render(b)
	music := play(2, a.Music, &a.Clip{Stream: &steady{.1, .1}})
	for _, stop := range []bool{false, true} {
		m.Submit(music)
		m.Render(b)
		if stop {
			m.Submit(a.Command{Kind: a.Stop, ID: 2})
		}
	}
	music.ID = 3
	m.Submit(music)
	m.Render(b)
	if m.Dropped() != 0 || m.find(2) != nil || !m.Audible(3) || m.Mixed() != 1 {
		t.Fatal("stream restart: dropped", m.Dropped())
	}
}

// A restart stops every sound and plays as many new ones at once, also while
// the mixer is paused and renders nothing in between.
func TestRestartKeepsEverySound(t *testing.T) {
	for _, paused := range []bool{false, true} {
		for _, n := range []uint32{65, 80, MaxVoices} {
			m := New(stereo, 32)
			b := make([]float32, 960)
			for i := range n {
				m.Submit(play(i, a.SFX, tone(100)))
			}
			m.Render(b)
			m.Submit(a.Command{Kind: a.Pause, Paused: paused})
			m.Render(b)
			for i := range n {
				m.Submit(a.Command{Kind: a.Stop, ID: i})
			}
			if paused {
				m.Render(b)
				m.Submit(a.Command{Kind: a.Pause})
			}
			for i := range n {
				if !m.Submit(play(1000+i, a.SFX, tone(100))) {
					t.Fatal("full queue")
				}
			}
			m.Render(b)
			live := 0
			for i := range n {
				if m.find(1000+i) != nil {
					live++
				}
			}
			if live != int(n) || m.Dropped() != 0 || m.Mixed() != 32 {
				t.Errorf("paused %v: %d of %d new sounds, dropped %d, mixed %d", paused, live, n, m.Dropped(), m.Mixed())
			}
		}
	}
	// Without a sound that ends, a full mixer still refuses.
	m := New(stereo, 1)
	for i := range uint32(MaxVoices + 1) {
		m.Submit(play(i, a.SFX, tone(100)))
	}
	if m.Render(make([]float32, 2)); m.Dropped() != 1 {
		t.Error("dropped", m.Dropped())
	}
}
