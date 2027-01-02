package mixer

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

var everything = []a.Command{
	{Kind: a.SetChain, Bus: a.Music, Chain: a.Chain{{Kind: a.LowPass, Frequency: 3000}, {Kind: a.Compressor, SideChain: a.SFX, Threshold: -30, Ratio: 4, Attack: .01, Release: .2}}},
	{Kind: a.SetChain, Bus: a.SFX, Chain: a.Chain{{Kind: a.Peaking, Frequency: 900, Gain: 4, Q: 2}, {Kind: a.Delay, Time: .03, Feedback: .4, Damping: .3, Wet: .4}, {Kind: a.Saturator, Gain: 3}}},
	{Kind: a.SetChain, Bus: a.Voice, Chain: a.Chain{{Kind: a.HighPass, Frequency: 120}, {Kind: a.HighShelf, Frequency: 5000, Gain: 3}}},
	{Kind: a.SetChain, Bus: a.Master, Chain: a.Chain{{Kind: a.LowShelf, Frequency: 100, Gain: 2}, {Kind: a.Limiter, Threshold: -1, Release: .1}}},
	{Kind: a.SetReverb, Room: 0, Reverb: a.Hall},
	{Kind: a.SetReverb, Room: 1, Reverb: a.Cave},
	{Kind: a.Door, From: 0, To: 1},
}

// The frame on which a command arrives decides the output, not the size of
// the callbacks around it.
func TestBlockSizeDoesNotMatter(t *testing.T) {
	const step, steps = 1200, 24
	noise := rand.New(rand.NewPCG(11, 12))
	clip := &a.Clip{Format: a.Format{Rate: 44100, Channels: 2}, PCM: make([]float32, 2*30000), LoopEnd: 30000}
	for i := range clip.PCM {
		clip.PCM[i] = noise.Float32() - .5
	}
	// The panner of audio3d spreads a move over the block it arrives in, so
	// sounds stand still in the spatial layouts. The plain mixer moves them.
	for _, mode := range []string{"plain", "stereo", "headphones", "7.1.4"} {
		play := func(block int) []float32 {
			var m *Mixer
			if mode == "plain" {
				m = New(stereo, 32)
			} else {
				m = spatialMixer(t, mode, 32)
			}
			r := rand.New(rand.NewPCG(13, 14))
			var out []float32
			for i := range steps {
				if i == 0 || i == 12 {
					for _, c := range everything {
						m.Submit(c)
					}
				}
				if i == 8 { // swaps, removals and new parameters
					m.Submit(a.Command{Kind: a.SetChain, Bus: a.SFX, Chain: a.Chain{{Kind: a.Delay, Time: .05, Wet: .4}, {Kind: a.LowPass, Frequency: 500}}})
					m.Submit(a.Command{Kind: a.SetChain, Bus: a.Music})
					m.Submit(a.Command{Kind: a.SetReverb, Reverb: a.SmallRoom})
				}
				c := a.Command{Kind: a.Play, ID: uint32(i % 8), Sound: a.Sound{
					Clip: clip, Bus: a.Music + a.Bus(i%4), Gain: .3, Spatial: i%3 == 0, Send: .5,
					Speed: .5 + r.Float32(), FadeIn: .02 * float32(i%3), FadeOut: .05,
					Pose: a.Pose{Position: [3]float32{r.Float32() * 4, 0, -2}, Room: uint8(i % 2)},
				}}
				m.Submit(c)
				if mode == "plain" {
					c.Kind, c.ID, c.Sound.Pose.Room = a.Move, uint32(i/2%8), uint8(i/2%2)
					m.Submit(c)
					m.Submit(a.Command{Kind: a.Listener, Sound: a.Sound{Pose: a.Pose{Room: uint8(i / 6 % 2)}}})
				}
				m.Submit(a.Command{Kind: a.Stop, ID: uint32((i + 3) % 8)})
				b := make([]float32, step*m.format.Channels)
				for at := 0; at < len(b); at += block * m.format.Channels {
					m.Render(b[at:min(len(b), at+block*m.format.Channels)])
				}
				out = append(out, b...)
			}
			return out
		}
		want := play(step)
		if power(want) < 1e-4 {
			t.Fatal("silent scene")
		}
		for _, block := range []int{1, 127, 480} {
			for i, v := range play(block) {
				if v != want[i] {
					t.Errorf("%s: blocks of %d differ at sample %d: %g, want %g", mode, block, i, v, want[i])
					break
				}
			}
		}
	}
}

func TestEffectsZeroAllocs(t *testing.T) {
	for _, mode := range []string{"stereo", "headphones", "5.1", "7.1.4"} {
		m := spatialMixer(t, mode, 32)
		loadSpatial(m)
		block := make([]float32, 256*m.format.Channels)
		run := 0
		c := emit(0, 0, .5)
		c.Sound.Speed, c.Sound.FadeOut = 1.3, .1
		// After two rounds every slot has its buffers, and Submit stops
		// allocating too. AllocsPerRun rounds its average down.
		if n := testing.AllocsPerRun(20, func() {
			for _, c := range everything {
				if run%2 == 1 && c.Kind == a.SetChain {
					c.Chain[0], c.Chain[1] = c.Chain[1], c.Chain[0]
				}
				if run%2 == 1 && c.Kind == a.SetReverb {
					c.Reverb = a.Tunnel
				}
				m.Submit(c)
			}
			c.ID, c.Sound.Pose.Room = uint32(run%32), uint8(run%2)
			m.Submit(c)
			m.Submit(a.Command{Kind: a.Stop, ID: uint32((run + 9) % 32)})
			run++
			for range 3 {
				m.Render(block)
			}
		}); n != 0 {
			t.Errorf("%s: %g allocations", mode, n)
		}
		if n := testing.AllocsPerRun(100, func() { m.Render(block) }); n != 0 || m.Dropped() != 0 {
			t.Errorf("%s: Render allocates %g, dropped %d", mode, n, m.Dropped())
		}
	}
	// The first use of everything, when Submit does allocate.
	m := spatialMixer(t, "stereo", 32)
	for _, c := range everything {
		m.Submit(c)
	}
	m.Submit(emit(1, 0, 1))
	block := make([]float32, 256)
	before := m.read.Load()
	if n := testing.AllocsPerRun(1, func() { m.Render(block) }); n != 0 || before == m.read.Load() {
		t.Fatal("Render allocates on the first use", n)
	}
}

// Random commands, valid or not, never produce a sample outside [-1, 1].
func FuzzCommands(f *testing.F) {
	for seed := range uint64(6) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		r := rand.New(rand.NewPCG(seed, 0))
		num := func() float32 {
			switch r.IntN(12) {
			case 0:
				return float32(math.NaN())
			case 1:
				return float32(math.Inf(1 - 2*r.IntN(2)))
			case 2:
				return math.MaxFloat32
			case 3:
				return -r.Float32() * 100
			case 4:
				return r.Float32() * 1e4
			}
			return r.Float32()
		}
		modes := []string{"stereo", "headphones", "quad", "7.1.4"}
		m, err := NewSpatial([]int{8000, 16000, 44100}[r.IntN(3)], 1+r.IntN(8), modes[r.IntN(len(modes))])
		if err != nil {
			t.Fatal(err)
		}
		clips := []*a.Clip{tone(0), tone(1000), nil, {Format: stereo, PCM: []float32{1, -1, float32(math.NaN()), 1}, LoopStart: 1, LoopEnd: 2}}
		for range 60 {
			for range r.IntN(6) {
				c := a.Command{Kind: a.Kind(r.IntN(int(a.SetReverb) + 2)), ID: uint32(r.IntN(6)), Bus: a.Bus(r.IntN(6)), Room: uint8(r.IntN(3)), From: uint8(r.IntN(3)), To: uint8(r.IntN(3)), Closed: r.IntN(2) == 0}
				if c.Kind == a.Pause {
					continue
				}
				c.Sound = a.Sound{Clip: clips[r.IntN(len(clips))], Bus: c.Bus, Spatial: r.IntN(2) == 0, Near: num(), Far: num(), Gain: num(), Speed: num(), Send: num(), FadeIn: num(), FadeOut: num()}
				c.Sound.Pose = a.Pose{Position: [3]float32{num(), num(), num()}, Yaw: num(), Room: uint8(r.IntN(3))}
				for i := range c.Gains {
					c.Gains[i] = num()
				}
				for i := range c.Chain {
					if r.IntN(2) == 0 {
						c.Chain[i] = a.Effect{Kind: a.EffectKind(r.IntN(int(a.EffectKinds))), SideChain: a.Bus(r.IntN(5)), Frequency: num() * 1000, Q: num(), Gain: num(), Threshold: -num(), Ratio: num(), Knee: num(), Attack: num(), Release: num(), Time: num(), Feedback: num(), Damping: num(), Wet: num()}
					}
				}
				c.Reverb = a.Reverb{Decay: num(), Size: num() * 10, Damping: num(), PreDelay: num(), Wet: num()}
				m.Submit(c)
			}
			b := make([]float32, r.IntN(700)*m.format.Channels)
			m.Render(b)
			for i, v := range b {
				if !(v >= -1 && v <= 1) {
					t.Fatalf("seed %d: sample %d is %g", seed, i, v)
				}
			}
			if r.IntN(20) == 0 {
				if err := m.SetRate([]int{8000, 11025, 22050}[r.IntN(3)]); err != nil {
					t.Fatal(err)
				}
			}
		}
	})
}

func TestSetRateKeepsPlaying(t *testing.T) {
	for _, mode := range []string{"stereo", "headphones", "5.1"} {
		m := spatialMixer(t, mode, 4)
		m.Submit(a.Command{Kind: a.SetChain, Bus: a.SFX, Chain: a.Chain{{Kind: a.LowPass, Frequency: 1000}, {Kind: a.Delay, Time: 2, Wet: .5}}})
		m.Submit(a.Command{Kind: a.SetChain, Bus: a.Master, Chain: a.Chain{{Kind: a.Limiter, Threshold: -1}}})
		c := play(1, a.SFX, &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: sine(1000, .25, 48000, 48000), LoopEnd: 48000})
		m.Submit(c)
		ch := m.format.Channels
		m.Render(make([]float32, ch*12000))
		// These are still queued, with buffers for the old rate.
		m.Submit(a.Command{Kind: a.SetChain, Bus: a.UI, Chain: a.Chain{{Kind: a.Delay, Time: 2, Wet: 1}}})
		m.Submit(a.Command{Kind: a.SetReverb, Reverb: a.Cave})
		phase := m.voices[0].phase
		if err := m.SetRate(96000); err != nil {
			t.Fatal(err)
		}
		if m.voices[0].phase != phase || m.format.Rate != 96000 {
			t.Fatal("lost its place")
		}
		for bus := range m.strips {
			for _, s := range m.strips[bus].slots {
				if s.line != nil && len(s.line) != (2*96000+1)*ch {
					t.Fatal("delay line of the old rate")
				}
			}
		}
		if want := len(newReverb(96000).ring); len(m.reverbs[0].ring) != want || m.reverbs[0].want != a.Cave {
			t.Fatal("reverb of the old rate")
		}
		b := make([]float32, ch*96000)
		m.Render(b)
		x := make([]float32, 48000)
		for i := range x {
			x[i] = b[(i+48000)*ch]
		}
		// -3 dB at the cutoff, at the same pitch. The echo has not come yet.
		if got := amplitude(x, 1000, 96000); math.Abs(got-.25*math.Sqrt2/2) > 1e-3 {
			t.Errorf("%s: 1 kHz at %g", mode, got)
		}
		m.Render(b)
		m.Render(b)
		for i := range x {
			x[i] = b[(i+48000)*ch]
		}
		if got := amplitude(x, 1000, 96000); math.Abs(got-1.5*.25*math.Sqrt2/2) > 1e-3 {
			t.Errorf("%s: 1 kHz with its echo at %g", mode, got)
		}
		if err := m.SetRate(1000); err == nil || m.format.Rate != 96000 {
			t.Fatal("accepted 1 kHz")
		}
		if err := m.SetRate(96000); err != nil {
			t.Fatal(err)
		}
	}
}

// A producer that read the old rate just before a change sends a shorter
// line. The delay then uses what there is.
func TestLateBufferOfTheOldRate(t *testing.T) {
	m := New(a.Format{Rate: 96000, Channels: 2}, 1)
	c := a.Command{Kind: a.SetChain, Bus: a.SFX, Chain: a.Chain{{Kind: a.Delay, Time: 2, Wet: 1}, {Kind: a.Limiter}}}
	m.setChain(&c, &kit{lines: [4][]float32{newLine(8000, 2)}, windows: [4]*window{1: newWindow(8000, 2)}})
	r := a.Command{Kind: a.SetReverb, Reverb: a.Reverb{Decay: 1, Size: 60, PreDelay: .25, Wet: 1}}
	m.setReverb(&r, &kit{reverb: newReverb(8000)})
	s := emit(1, 0, 1)
	m.Submit(s)
	b := make([]float32, 2*96000)
	m.Render(b)
	if power(b) == 0 {
		t.Fatal("silent")
	}
}

func TestOutputSetRate(t *testing.T) {
	d := &fakeDevice{}
	m := New(stereo, 2)
	out := Output{Device: d, Mixer: m}
	now := time.Now()
	out.poll(now)
	if err := out.SetRate(7999); err == nil {
		t.Fatal("accepted 7999 Hz")
	}
	m.Submit(play(1, a.Music, tone(0)))
	b := make([]float32, 960)
	d.render(b)
	if err := out.SetRate(96000); err != nil {
		t.Fatal(err)
	}
	out.poll(now.Add(10 * time.Millisecond))
	if d.starts != 2 || d.closes != 1 || !out.online || m.format.Rate != 96000 || m.frames != 480 {
		t.Fatal("no restart", d.starts, d.closes, m.format.Rate, m.frames)
	}
	d.render(b)
	if b[0] != .25 {
		t.Fatal("music did not carry on", b[0])
	}
	// Without a device the silent clock counts each interval at its own rate.
	d.lost, d.fail = true, true
	out.poll(now.Add(20 * time.Millisecond))
	frames := m.frames
	_ = out.SetRate(8000)
	out.poll(now.Add(30 * time.Millisecond))
	out.poll(now.Add(40 * time.Millisecond))
	if got := m.frames - frames; got != 960+80 {
		t.Fatal("silent clock ran", got)
	}
}

// Run with go test -race: the game submits effects and reverbs, and asks for
// other rates, while the device renders.
func TestEffectsConcurrent(t *testing.T) {
	out := &Output{Device: &threadDevice{}, Mixer: spatialMixer(t, "stereo", 8)}
	ctx := t.Context()
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			c := everything[i%len(everything)]
			if i%3 == 0 && c.Kind == a.SetChain {
				c.Chain[i%a.MaxEffects] = a.Effect{Kind: a.EffectKind(i / 3 % int(a.EffectKinds)), Time: .1, Wet: 1}
			}
			c.Room = uint8(i % 4)
			out.Mixer.Submit(c)
			out.Mixer.Submit(emit(uint32(i%8), uint8(i%4), 1))
			if i%40 == 39 {
				_ = out.SetRate([]int{48000, 44100, 96000}[i/40%3])
			}
			time.Sleep(time.Millisecond)
		}
	})
	done := make(chan error)
	run, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	go func() { done <- out.Run(run) }()
	if err := <-done; err != nil {
		t.Error(err)
	}
	close(stop)
	wg.Wait()
	if s := out.Stats(); s.Starts < 2 || s.DeviceFrames == 0 {
		t.Fatalf("never changed the rate: %+v", s)
	}
}

func BenchmarkRender32(b *testing.B) {
	for _, mode := range []string{"stereo", "7.1.4"} {
		for _, effects := range []string{"none", "chains", "reverb", "all"} {
			b.Run(fmt.Sprintf("%s/%s", mode, effects), func(b *testing.B) {
				m := spatialMixer(b, mode, 32)
				for _, c := range everything {
					if effects == "all" || effects == "chains" && c.Kind == a.SetChain || effects == "reverb" && c.Kind == a.SetReverb {
						m.Submit(c)
					}
				}
				for i := range 32 {
					c := emitter(uint32(i), float32(i%7)-3, 0, -1)
					c.Sound.Clip, c.Sound.Gain, c.Sound.Bus = tone(440), .05, a.Music+a.Bus(i%4)
					c.Sound.Send, c.Sound.Pose.Room = .5, uint8(i%2)
					m.Submit(c)
				}
				block := make([]float32, 128*m.format.Channels)
				for range 400 {
					m.Render(block)
				}
				b.ReportAllocs()
				for b.Loop() {
					m.Render(block)
				}
			})
		}
	}
}

// BenchmarkRenderMix is a busy moment of a game: music in two stems and two
// voice lines from streams, looping sounds at several rates and pitches, some
// of them virtual, and effects on every bus.
func BenchmarkRenderMix(b *testing.B) {
	for _, mode := range []string{"stereo", "headphones"} {
		b.Run(mode, func(b *testing.B) {
			m := spatialMixer(b, mode, 32)
			for _, c := range everything {
				m.Submit(c)
			}
			var streams []*Stream
			for i := range 4 {
				s, err := NewStream(a.Format{Rate: []int{48000, 44100}[i%2], Channels: 2 - i/2})
				if err != nil {
					b.Fatal(err)
				}
				for j := range s.data {
					s.data[j] = .5 * float32(math.Sin(float64(j)*.03))
				}
				s.write.Store(uint64(len(s.data) / s.format.Channels))
				streams = append(streams, s)
				c := play(uint32(i), []a.Bus{a.Music, a.Voice}[i/2], &a.Clip{Stream: s})
				c.Sound.Gain, c.Sound.Priority, c.Sound.Spatial, c.Sound.Send = .3, 9, i == 3, float32(i/2)*.3
				m.Submit(c)
			}
			noise := rand.New(rand.NewPCG(5, 6))
			for i := range 44 {
				clip := &a.Clip{Format: a.Format{Rate: []int{48000, 44100, 22050}[i%3], Channels: 1 + i%5/4}}
				clip.PCM = make([]float32, 20000*clip.Channels)
				for j := range clip.PCM {
					clip.PCM[j] = noise.Float32() - .5
				}
				clip.LoopEnd = 20000
				c := emitter(uint32(100+i), float32(i%7)-3, 0, -1-float32(i%5))
				c.Sound.Clip, c.Sound.Gain, c.Sound.Bus = clip, .05, []a.Bus{a.SFX, a.SFX, a.SFX, a.UI}[i%4]
				c.Sound.Spatial, c.Sound.Speed, c.Sound.Send = i%4 != 3, []float32{1, 1, 1.1, .9}[i/3%4], .3*float32(i%2)
				c.Sound.Pose.Room = uint8(i % 2)
				m.Submit(c)
			}
			block := make([]float32, 480*m.format.Channels)
			render := func() {
				for _, s := range streams {
					if s.write.Load()-s.read.Load() < 4096 {
						s.write.Add(uint64(len(s.data)/s.format.Channels) / 2)
					}
				}
				m.Render(block)
			}
			for range 100 {
				render()
			}
			b.ReportAllocs()
			for b.Loop() {
				render()
			}
		})
	}
}
