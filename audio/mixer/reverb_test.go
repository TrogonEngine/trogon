package mixer

import (
	"math"
	"math/rand/v2"
	"testing"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

var front = [][2]uint8{{0, 1}}

func newRoom(p a.Reverb, rate int) *reverb {
	r := newReverb(rate)
	r.transmit(0, rate)
	r.set(p, rate)
	return r
}

// through feeds stereo input and then silence through a room, in stereo.
func (r *reverb) through(in []float32, frames int) []float32 {
	out := make([]float32, 2*frames)
	for at := 0; at < frames; at += blockFrames {
		n := min(blockFrames, frames-at)
		if 2*at < len(in) {
			r.fed = copy(r.in[:2*n], in[2*at:]) > 0
		}
		r.process(out[2*at:2*(at+n)], 2, front, .1)
	}
	return out
}

// rt60 fits the Schroeder decay of one channel from -5 to -35 dB.
func rt60(x []float32, rate int) float64 {
	energy := make([]float64, len(x)/2+1)
	for i := len(x)/2 - 1; i >= 0; i-- {
		energy[i] = energy[i+1] + float64(x[2*i])*float64(x[2*i])
	}
	var n, st, sd, stt, std float64
	for i := range len(x) / 2 {
		db := 10 * math.Log10(energy[i]/energy[0])
		if db > -5 {
			continue
		}
		if db < -35 {
			break
		}
		s := float64(i) / float64(rate)
		n, st, sd, stt, std = n+1, st+s, sd+db, stt+s*s, std+s*db
	}
	return -60 * (n*stt - st*st) / (n*std - st*sd)
}

func TestReverbDecayTime(t *testing.T) {
	for _, rate := range []int{16000, 48000} {
		for _, decay := range []float32{.3, 1, 5} {
			for _, size := range []float32{3, 10, 30} {
				r := newRoom(a.Reverb{Decay: decay, Size: size, PreDelay: .02, Wet: 1}, rate)
				got := rt60(r.through([]float32{1, 1}, int(decay*1.3*float32(rate))), rate)
				if math.Abs(got/float64(decay)-1) > .1 {
					t.Errorf("%d Hz, %g m: RT60 %.3f s, want %g", rate, size, got, decay)
				}
			}
		}
	}
	// With damping the low band keeps Decay and 5 kHz loses its share.
	const rate = 48000
	p := a.Reverb{Decay: 2, Size: 12, Damping: .6, Wet: 1}
	for hz, want := range map[float32]float64{150: 2, 5000: 2 * (1 - .95*.6)} {
		x := newRoom(p, rate).through([]float32{1, 1}, 3*rate)
		for range 2 {
			newInsert(a.Effect{Kind: a.BandPass, Frequency: hz, Q: 3}, rate, 2).run(x, 2, nil)
		}
		if got := rt60(x, rate); math.Abs(got/want-1) > .1 {
			t.Errorf("RT60 at %g Hz is %.3f s, want %.3f", hz, got, want)
		}
	}
	for i, p := range []a.Reverb{a.SmallRoom, a.Hall, a.Cave, a.Tunnel, a.Outdoors} {
		x := newRoom(p, rate).through([]float32{1, 1}, int(p.Decay*1.3*rate))
		newInsert(a.Effect{Kind: a.LowPass, Frequency: 300}, rate, 2).run(x, 2, nil)
		if got := rt60(x, rate); math.Abs(got/float64(p.Decay)-1) > .1 {
			t.Errorf("preset %d: RT60 %.3f s, want %g", i, got, p.Decay)
		}
	}
}

func power(x []float32) float64 {
	var sum float64
	for _, v := range x {
		sum += float64(v) * float64(v)
	}
	return sum / float64(len(x))
}

// Steady noise comes back as loud as it was sent, whatever the room, and
// from one side it fills both without any correlation between them.
func TestReverbLevel(t *testing.T) {
	const rate = 48000
	r := rand.New(rand.NewPCG(7, 8))
	in := make([]float32, 2*6*rate)
	for i := 0; i < len(in); i += 2 {
		in[i] = r.Float32() - .5
	}
	for _, p := range []a.Reverb{{Decay: .3, Size: 5, Wet: 1}, {Decay: 2, Size: 20, Wet: 1}, {Decay: 3, Size: 60, Wet: .5}} {
		x := newRoom(p, rate).through(in, 6*rate)[2*3*rate:]
		if db := 10 * math.Log10(power(x)/power(in)/float64(p.Wet*p.Wet)); math.Abs(db) > 1.5 {
			t.Errorf("%+v: level off by %.2f dB", p, db)
		}
		var l, rr, lr float64
		for i := 0; i < len(x); i += 2 {
			a, b := float64(x[i]), float64(x[i+1])
			l, rr, lr = l+a*a, rr+b*b, lr+a*b
		}
		if c := math.Abs(lr / math.Sqrt(l*rr)); c > .25 || math.Abs(10*math.Log10(l/rr)) > 1.5 {
			t.Errorf("%+v: correlation %.2f, balance %.2f dB", p, c, 10*math.Log10(l/rr))
		}
	}
}

// One simulated minute of loud noise on a constant offset, in the longest and
// least damped room, then silence.
func TestReverbStability(t *testing.T) {
	const rate = 16000
	r := rand.New(rand.NewPCG(9, 10))
	room := newRoom(a.Reverb{Decay: 20, Size: 8, Wet: 1}, rate)
	var early, late float64
	in := make([]float32, 2*rate)
	for second := range 60 {
		for i := range in {
			in[i] = .5 + r.Float32() - .5
		}
		x := room.through(in, rate)
		var mean float64
		for _, v := range x {
			if !finiteSample(v) {
				t.Fatal("not finite after", second)
			}
			mean += float64(v) / float64(len(x))
		}
		// The offset is as large as the noise. None of it may build up.
		if second > 1 && math.Abs(mean) > .02 {
			t.Fatalf("offset of %g after %d s", mean, second)
		}
		if second >= 20 && second < 40 {
			early += power(x)
		} else if second >= 40 {
			late += power(x)
		}
	}
	if db := 10 * math.Log10(late/early); math.Abs(db) > 1.5 {
		t.Fatalf("level drifts by %.2f dB", db)
	}
	// 120 dB take two decays. Then the room sleeps, and wakes for new sound.
	for range 50 {
		room.through(nil, rate)
	}
	if room.awake {
		t.Fatal("never sleeps")
	}
	if x := room.through([]float32{1, 1}, rate); !room.awake || power(x) == 0 {
		t.Fatal("did not wake")
	}
}

// emit is a looped sound in a room that the listener stands next to.
func emit(id uint32, room uint8, send float32) a.Command {
	c := emitter(id, 0, 0, -1)
	c.Sound.Clip = tone(440)
	c.Sound.Pose.Room, c.Sound.Send = room, send
	return c
}

func TestRoomsUseTheirOwnReverb(t *testing.T) {
	const rate = 48000
	m := spatialMixer(t, "stereo", 4)
	long, short := a.Reverb{Decay: 3, Size: 10, Wet: 1}, a.Reverb{Decay: .2, Size: 3, Wet: 1}
	m.Submit(a.Command{Kind: a.SetReverb, Room: 1, Reverb: long})
	m.Submit(a.Command{Kind: a.SetReverb, Room: 2, Reverb: short})
	m.Submit(a.Command{Kind: a.Door, From: 0, To: 1})
	m.Submit(a.Command{Kind: a.Door, From: 0, To: 2})
	listen := func(room uint8) a.Command {
		return a.Command{Kind: a.Listener, Sound: a.Sound{Pose: a.Pose{Room: room}}}
	}
	b := make([]float32, rate/5*2)
	tail := func(c a.Command) float64 {
		m.Submit(c)
		for range 10 {
			m.Render(b)
		}
		m.Submit(a.Command{Kind: a.Stop, ID: c.ID})
		m.Render(b)
		m.Render(b) // 0.2 to 0.4 s after the sound
		return 10 * math.Log10(power(b)+1e-12)
	}
	quiet := func() {
		for range 40 {
			m.Render(b)
		}
	}
	if got := tail(emit(1, 1, 1)); got < -35 {
		t.Errorf("no long tail in room 1: %.1f dB", got)
	}
	quiet()
	if got := tail(emit(1, 2, 1)); got > -60 {
		t.Errorf("room 2 rings like room 1: %.1f dB", got)
	}
	quiet()
	if got := tail(emit(1, 0, 1)); got > -100 {
		t.Errorf("a room without reverb rings: %.1f dB", got)
	}
	if got := tail(emit(1, 1, 0)); got > -100 {
		t.Errorf("a sound without a send rings: %.1f dB", got)
	}
	// A sound that has no position is wherever the listener is.
	ui := play(1, a.UI, tone(440))
	ui.Sound.Send = 1
	m.Submit(listen(1))
	if got := tail(ui); got < -35 {
		t.Errorf("no tail around the listener: %.1f dB", got)
	}
	quiet()
	// Behind one door the tail loses 12 dB and its highs.
	open := tail(ui)
	m.Submit(a.Command{Kind: a.Door, From: 0, To: 1, Closed: true})
	m.Submit(listen(0))
	m.Render(b)
	m.Render(b)
	if got := 10*math.Log10(power(b)) - open; got > -15 || got < -35 {
		t.Errorf("tail changes by %.1f dB behind a door", got)
	}
	// Without Wet the room goes quiet and stays configured for later.
	quiet()
	m.Submit(a.Command{Kind: a.SetReverb, Room: 1})
	m.Submit(listen(1))
	if got := tail(ui); got > -100 {
		t.Errorf("a removed reverb rings: %.1f dB", got)
	}
	m.Submit(a.Command{Kind: a.SetReverb, Room: 1, Reverb: long})
	if got := tail(ui); got < -35 {
		t.Errorf("reverb did not come back: %.1f dB", got)
	}
	if m.Dropped() != 0 {
		t.Fatal(m.Dropped())
	}
}

// The listener walks between two rooms and their settings change, while a low
// tone plays. Only the reverb is audible: the dry sound is muted at the end.
func TestReverbChangesDoNotClick(t *testing.T) {
	const rate = 48000
	m := New(stereo, 2)
	clip := &a.Clip{Format: a.Format{Rate: rate, Channels: 1}, PCM: sine(79, .5, rate, rate), LoopEnd: rate}
	for room := range uint8(2) {
		m.Submit(a.Command{Kind: a.SetReverb, Room: room, Reverb: a.Reverb{Decay: 2, Size: 8, Wet: .5}})
	}
	c := play(1, a.UI, clip)
	c.Sound.Send = 1
	m.Submit(c)
	m.Render(make([]float32, 2*rate))
	var out []float32
	for i := range 24 {
		switch i % 4 {
		case 0:
			m.Submit(a.Command{Kind: a.Listener, Sound: a.Sound{Pose: a.Pose{Room: uint8(i / 4 % 2)}}})
		case 1:
			m.Submit(a.Command{Kind: a.SetReverb, Reverb: a.Reverb{Decay: []float32{5, .5}[i/4%2], Size: []float32{20, 5}[i/4%2], Damping: []float32{.8, 0}[i/4%2], PreDelay: .03, Wet: .5}})
		case 2:
			m.Submit(a.Command{Kind: a.Door, From: 0, To: 1, Closed: i%8 < 4})
		case 3:
			m.Submit(a.Command{Kind: a.SetReverb, Room: 1, Reverb: a.Reverb{Decay: 2, Size: 8, Wet: float32(i / 4 % 2)}})
		}
		b := make([]float32, 2*(1500+i*311%5000))
		m.Render(b)
		out = append(out, b...)
	}
	if got := roughness(out, 2); got > 2.5e-3 {
		t.Fatalf("an edge of %g", got)
	}
}

// Every pair of speakers carries the room, and the centre and LFE do not.
func TestReverbLayouts(t *testing.T) {
	for mode, silent := range map[string][]int{"stereo": nil, "headphones": nil, "quad": nil, "5.1": {2, 3}, "7.1": {2, 3}, "7.1.4": {2, 3}} {
		m := spatialMixer(t, mode, 2)
		m.Submit(a.Command{Kind: a.SetReverb, Reverb: a.Hall})
		c := emit(1, 0, 1)
		m.Submit(c)
		ch := m.format.Channels
		b := make([]float32, ch*48000)
		m.Render(b)
		m.Submit(a.Command{Kind: a.Stop, ID: 1})
		m.Render(b[:ch*4800])
		m.Render(b)
		level := make([]float64, ch)
		for i, v := range b {
			level[i%ch] += float64(v) * float64(v)
		}
		for i, v := range level {
			want := true
			for _, s := range silent {
				want = want && s != i
			}
			if (v > .01) != want {
				t.Errorf("%s channel %d has energy %g", mode, i, v)
			}
		}
	}
	m := New(a.Format{Rate: 8000, Channels: 1}, 1)
	m.Submit(a.Command{Kind: a.SetReverb, Reverb: a.Hall})
	c := play(1, a.SFX, &a.Clip{Format: a.Format{Rate: 8000, Channels: 1}, PCM: constant(.5, 800)})
	c.Sound.Send = 1
	m.Submit(c)
	b := make([]float32, 1600)
	m.Render(b)
	if power(b[800:]) == 0 {
		t.Error("no reverb in mono")
	}
}

// A steady room rendered in runs gives what it gives frame by frame, and
// keeps the same state, from sound through its tail to sleep and back.
func TestReverbRunsMatchFrames(t *testing.T) {
	if fused() {
		t.Skip("the compiler may contract the two loops differently")
	}
	rnd := rand.New(rand.NewPCG(31, 32))
	runs, slept := 0, 0
	for round := range 40 {
		rate := []int{8000, 22050, 48000}[rnd.IntN(3)]
		ch := []int{1, 2, 6, 12}[round%4]
		speakers := [][2]uint8{{0, 1}, {4, 5}, {2, 3}, {6, 7}, {8, 9}}[:max(1, ch/2-1)]
		if ch == 6 {
			speakers = speakers[:2]
		}
		random := func() a.Reverb {
			return a.Reverb{Decay: .1 + rnd.Float32()*.5, Size: 1 + rnd.Float32()*rnd.Float32()*59, Damping: rnd.Float32(),
				PreDelay: max(0, rnd.Float32()*.3-.05), Wet: rnd.Float32() * 2}
		}
		p := random()
		got, want := newRoom(p, rate), newRoom(p, rate)
		alpha, _ := rateConstants(rate)
		// Loud, faint enough for denormal squares, denormal, broken, silent.
		level, left := float32(0), 0
		for step := range 1500 {
			if left--; left < 0 {
				level, left = []float32{.5, 0, 1e-20, 0, 1e-41, 0, 1e6}[rnd.IntN(7)], rnd.IntN(300)
			}
			switch rnd.IntN(400) {
			case 0:
				p = random()
				got.set(p, rate)
				want.set(p, rate)
			case 1:
				closed := uint8(rnd.IntN(3))
				got.transmit(closed, rate)
				want.transmit(closed, rate)
			}
			n := 1 + rnd.IntN(blockFrames)
			if level != 0 {
				for i := range 2 * n {
					got.in[i] = 0
					if rnd.IntN(4) > 0 {
						got.in[i] = level * (rnd.Float32() - .5)
					}
				}
				if rnd.IntN(200) == 0 {
					got.in[rnd.IntN(2*n)] = float32(math.NaN())
				}
				want.in, got.fed, want.fed = got.in, true, true
			}
			if got.steady(n) {
				runs++
			}
			x, y := make([]float32, n*ch), make([]float32, n*ch)
			got.process(x, ch, speakers, alpha)
			if want.awake || want.fed {
				want.walk(y, ch, speakers, alpha, 1/math.Sqrt(float64(len(speakers))))
			} else {
				slept++
			}
			for i := range x {
				if !same(x[i], y[i]) {
					t.Fatalf("round %d, step %d, sample %d: %g, want %g", round, step, i, x[i], y[i])
				}
			}
			if got.awake != want.awake || got.quiet != want.quiet || got.age != want.age || got.clock != want.clock ||
				got.low != want.low || got.muffled != want.muffled || got.dc != want.dc || got.in != want.in {
				t.Fatalf("round %d, step %d: state differs", round, step)
			}
		}
	}
	if runs < 10000 || slept < 1000 {
		t.Fatal("too few runs or sleeps", runs, slept)
	}
}

// BenchmarkReverb renders a block of a room with sound in it, of a tail, of a
// room that hears almost nothing, and of a sleeping one.
func BenchmarkReverb(b *testing.B) {
	for _, state := range []string{"sound", "tail", "faint", "sleep"} {
		b.Run(state, func(b *testing.B) {
			r := newRoom(a.Hall, 48000)
			noise := rand.New(rand.NewPCG(33, 34))
			var loud, faint [2 * blockFrames]float32
			for i := range loud {
				loud[i] = noise.Float32() - .5
				faint[i] = loud[i] * 1e-20
			}
			dst := make([]float32, 2*blockFrames)
			i := 0
			step := func() {
				switch {
				case state == "sound" || state == "tail" && i%400 == 0:
					r.in, r.fed = loud, true
				case state == "faint":
					r.in, r.fed = faint, true
				}
				i++
				r.process(dst, 2, front, .1)
			}
			for range 1000 {
				step()
			}
			b.ReportAllocs()
			for b.Loop() {
				step()
			}
		})
	}
}
