package mixer

import (
	"context"
	"encoding/binary"
	"hash/fnv"
	"io"
	"math"
	"math/rand/v2"
	"testing"
	"time"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

func same(x, y float32) bool { return math.Float32bits(x) == math.Float32bits(y) }

// Reading a stream in runs gives what reading it frame by frame gives, while
// it starves, recovers, wraps and ends, at changing rates.
func TestStreamRunsMatchFrames(t *testing.T) {
	r := rand.New(rand.NewPCG(21, 22))
	var gaps uint64
	for round := range 150 {
		f := a.Format{Rate: []int{8000, 11025, 44100, 48000}[r.IntN(4)], Channels: 1 + r.IntN(2)}
		var s [2]*Stream
		start := uint64(r.IntN(9 * f.Rate))
		for i := range s {
			var err error
			if s[i], err = NewStream(f); err != nil {
				t.Fatal(err)
			}
			s[i].read.Store(start)
			s[i].write.Store(start)
		}
		for i := range s[0].data {
			s[0].data[i] = r.Float32() - .5
		}
		copy(s[1].data, s[0].data)
		m := [2]*Mixer{New(stereo, 1), New(stereo, 1)}
		rate := 48000
		for step := range 200 {
			if r.IntN(3) == 0 {
				free := 3*f.Rate - int(s[0].write.Load()-s[0].read.Load())
				n := uint64(r.IntN(min(free, 1+r.IntN(4000)) + 1))
				s[0].write.Add(n)
				s[1].write.Add(n)
			}
			if r.IntN(10) == 0 {
				rate = 1000 + r.IntN(100000)
			}
			if step == 180 {
				s[0].done.Store(true)
				s[1].done.Store(true)
			}
			var left, right [blockFrames]float32
			n := 1 + r.IntN(blockFrames)
			s[0].begin()
			got := s[0].fill(left[:n], right[:n], rate, &m[0].gaps)
			s[0].commit()
			s[1].begin()
			want := 0
			for ; want < n; want++ {
				x, y, done := s[1].next(rate, &m[1].gaps)
				if done {
					break
				}
				if want < got && (!same(x, left[want]) || !same(y, right[want])) {
					t.Fatalf("round %d, step %d, frame %d: %g %g, want %g %g", round, step, want, left[want], right[want], x, y)
				}
			}
			s[1].commit()
			if got != want || s[0].read.Load() != s[1].read.Load() || s[0].phase != s[1].phase || s[0].gain != s[1].gain ||
				s[0].empty != s[1].empty || s[0].Starvations() != s[1].Starvations() || m[0].Starvations() != m[1].Starvations() {
				t.Fatalf("round %d, step %d: state differs after %d of %d frames", round, step, got, want)
			}
		}
		gaps += s[0].Starvations()
	}
	if gaps < 100 {
		t.Fatal("the streams hardly starve", gaps)
	}
}

// The same for clips, across their loops and ends and through pitch glides.
func TestClipRunsMatchFrames(t *testing.T) {
	if fused() {
		t.Skip("the compiler may contract the two loops differently")
	}
	r := rand.New(rand.NewPCG(23, 24))
	for round := range 3000 {
		frames := 1 + r.IntN(1+r.IntN(400))
		clip := &a.Clip{Format: a.Format{Rate: []int{8000, 44100, 48000, 384000}[r.IntN(4)], Channels: 1 + r.IntN(2)}}
		clip.PCM = make([]float32, frames*clip.Channels)
		for i := range clip.PCM {
			clip.PCM[i] = r.Float32() - .5
		}
		if r.IntN(3) > 0 {
			clip.LoopStart = r.IntN(frames)
			clip.LoopEnd = clip.LoopStart + 1 + r.IntN(frames-clip.LoopStart)
		}
		m := New(stereo, 1)
		v := &voice{active: r.IntN(4) > 0, envelope: 1, swell: 1, pitch: ramp{value: 1, target: 1}}
		v.Clip = clip
		v.setSpeed([]float32{1, .3, 1.7, 16}[r.IntN(4)])
		w := *v
		for step := range 8 {
			if r.IntN(3) == 0 {
				target, over := []float64{1, .8, 1.3}[r.IntN(3)], r.IntN(300)
				v.pitch.aim(target, over)
				w.pitch.aim(target, over)
				v.retune(48000)
				w.retune(48000)
			}
			var left, right [blockFrames]float32
			n := 1 + r.IntN(blockFrames)
			got, ended := v.play(left[:n], right[:n], 48000)
			want := 0
			for want < n && w.Clip != nil {
				if w.pitch.left > 0 {
					w.pitch.next()
					w.retune(48000)
				}
				x, y := m.next(&w, w.active)
				if w.active {
					if clip.Channels == 1 {
						right[want] = left[want]
					}
					if !same(x, left[want]) || !same(y, right[want]) {
						t.Fatalf("round %d, step %d, frame %d: %g %g, want %g %g", round, step, want, left[want], right[want], x, y)
					}
					w.advance(48000)
				}
				want++
			}
			if got != want || ended != (w.Clip == nil) {
				t.Fatalf("round %d, step %d: %d frames, ended %v; want %d", round, step, got, ended, want)
			}
			if ended {
				break
			}
			if v.phase != w.phase || v.ratio != w.ratio || v.looped != w.looped || v.pitch != w.pitch {
				t.Fatalf("round %d, step %d: state differs", round, step)
			}
		}
	}
}

// runScene mixes everything a voice can do: streams that starve and end,
// loops, speeds, Doppler, sends between rooms, doors, fades, steals and
// broken samples.
func runScene(m *Mixer, seed uint64) uint64 {
	r := rand.New(rand.NewPCG(seed, 25))
	f := func(lo, hi float32) float32 { return lo + (hi-lo)*r.Float32() }
	clips := make([]*a.Clip, 8)
	for i := range clips {
		c := &a.Clip{Format: a.Format{Rate: []int{48000, 44100, 22050}[i%3], Channels: 1 + i%2}}
		c.PCM = make([]float32, (300+i*900)*c.Channels)
		for j := range c.PCM {
			c.PCM[j] = f(-.8, .8)
		}
		if i%4 > 1 {
			c.LoopStart, c.LoopEnd = 20*i, 300+i*900-i
		}
		clips[i] = c
	}
	clips[3].PCM[500], clips[4].PCM[700] = float32(math.NaN()), float32(math.Inf(1))
	streams := make([]*Stream, 4)
	open := func(i int) {
		s, err := NewStream(a.Format{Rate: []int{48000, 44100, 8000}[r.IntN(3)], Channels: 1 + i%2})
		if err != nil {
			panic(err)
		}
		for j := range s.data {
			s.data[j] = f(-.5, .5)
		}
		s.write.Store(uint64(r.IntN(6000)))
		streams[i] = s
		m.Submit(a.Command{Kind: a.Play, ID: uint32(100 + i), Sound: a.Sound{Clip: &a.Clip{Stream: s}, Bus: a.Music + a.Bus(i), Gain: .5, Priority: 2, Send: f(-.5, 1), Spatial: i > 1, Speed: []float32{1, 1.3}[r.IntN(2)]}})
	}
	for i := range streams {
		open(i)
	}
	m.Submit(a.Command{Kind: a.Play, ID: 110, Sound: a.Sound{Clip: &a.Clip{Stream: &steady{.1, -.2}}, Bus: a.UI, Gain: .3, Priority: 3}})
	for _, c := range everything[4:] {
		m.Submit(c)
	}
	h := fnv.New64a()
	var word [4]byte
	for step := range 300 {
		pose := a.Pose{Position: [3]float32{f(-9, 9), f(-4, 4), f(-9, 9)}, Room: uint8(r.IntN(3))}
		for range r.IntN(4) {
			c := a.Command{Kind: a.Kind(r.IntN(3)), ID: uint32(r.IntN(14)), Tick: uint64(step)}
			c.Sound = a.Sound{Clip: clips[r.IntN(len(clips))], Bus: a.Music + a.Bus(r.IntN(4)), Gain: f(0, 1), Priority: r.IntN(3), Spatial: r.IntN(3) > 0, Near: f(0, 3), Far: f(0, 30),
				Send: f(-.5, 1), Speed: []float32{0, 1, 1.5, .7}[r.IntN(4)], FadeIn: max(0, f(-.1, .05)), FadeOut: max(0, f(-.1, .05)), Pose: pose}
			m.Submit(c)
		}
		switch step % 12 {
		case 2, 6:
			m.Submit(a.Command{Kind: a.Listener, Tick: uint64(step), Sound: a.Sound{Pose: a.Pose{Position: [3]float32{f(-1, 1), 0, f(-1, 1)}, Yaw: f(-3, 3), Room: uint8(r.IntN(3))}}})
		case 4:
			m.Submit(a.Command{Kind: a.Door, From: uint8(r.IntN(3)), To: uint8(r.IntN(3)), Closed: r.IntN(2) == 0})
		case 8:
			m.Submit(a.Command{Kind: a.Move, ID: uint32(102 + r.IntN(2)), Tick: uint64(step), Sound: a.Sound{Gain: .5, Send: f(0, 1), Speed: 1, Pose: pose}})
		}
		for i, s := range streams {
			switch {
			case s.done.Load():
				if r.IntN(10) == 0 {
					open(i)
				}
			case r.IntN(60) == 0:
				s.done.Store(true)
			case r.IntN(2) == 0:
				free := len(s.data)/s.format.Channels - int(s.write.Load()-s.read.Load())
				s.write.Add(uint64(min(free, r.IntN(2500))))
			}
		}
		buf := make([]float32, m.format.Channels*(1+r.IntN(900)))
		m.Render(buf)
		for _, x := range buf {
			binary.LittleEndian.PutUint32(word[:], math.Float32bits(x))
			h.Write(word[:])
		}
	}
	for _, n := range []uint64{m.Starvations(), m.Steals(), m.Dropped(), m.frames} {
		binary.LittleEndian.PutUint32(word[:], uint32(n))
		h.Write(word[:])
	}
	return h.Sum64()
}

// Mixing voices in runs must not change a bit. To record again, make steady
// report false first, so that every voice is mixed frame by frame.
func TestVoiceRunsHash(t *testing.T) {
	if fused() {
		t.Skip("the hashes were recorded without fused multiply-add")
	}
	for i, want := range []uint64{0x365296101a96877, 0xd99475ce93b653d9, 0x326bb3a45917a54b, 0xa4b7115cf49c385e} {
		m := New(a.Format{Rate: 48000, Channels: 1 + i%2}, 6)
		if i > 1 {
			m = spatialMixer(t, []string{"stereo", "5.1"}[i-2], 6)
		}
		if got := runScene(m, uint64(i)); got != want {
			t.Errorf("scene %d: %#x, want %#x", i, got, want)
		}
	}
}

// Run with go test -race: a decoder fills the stream while the mixer reads
// it. Every frame arrives once and in order.
func TestStreamConcurrent(t *testing.T) {
	const frames = 150000
	f := a.Format{Rate: 48000, Channels: 2}
	s, err := NewStream(f)
	if err != nil {
		t.Fatal(err)
	}
	next := 0
	done := make(chan error, 1)
	go func() {
		done <- s.Run(t.Context(), func(_ context.Context, dst []float32) (int, error) {
			n := min(len(dst)/2, frames-next)
			for i := range n {
				next++
				dst[2*i], dst[2*i+1] = float32(next)/(1<<18), -float32(next)/(1<<18)
			}
			if next == frames {
				return 2 * n, io.EOF
			}
			return 2 * n, nil
		})
	}()
	<-s.Ready()
	m := New(f, 1)
	m.Submit(play(1, a.SFX, &a.Clip{Stream: s}))
	block := make([]float32, 2*480)
	at := 0
	for deadline := time.Now().Add(20 * time.Second); at < frames; {
		if time.Now().After(deadline) {
			t.Fatal("stalled at", at)
		}
		m.Render(block)
		consumed := int(s.ConsumedFrames())
		for i := range consumed - at {
			// The 5 ms at both ends fade.
			if n := at + i; n > 480 && n < frames-480 && m.Starvations() == 0 {
				if want := float32(n+1) / (1 << 18); block[2*i] != want || block[2*i+1] != -want {
					t.Fatalf("frame %d: %g %g, want %g", n, block[2*i], block[2*i+1], want)
				}
			}
		}
		at = consumed
		time.Sleep(50 * time.Microsecond)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
