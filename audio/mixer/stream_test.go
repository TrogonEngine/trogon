package mixer

import (
	"context"
	"encoding/binary"
	"hash/fnv"
	"io"
	"math"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

func TestStreamStarvationFades(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const source = 8000
		s, err := NewStream(a.Format{Rate: source, Channels: 1})
		if err != nil {
			t.Fatal(err)
		}
		resume := make(chan struct{})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		remaining := 2 * source
		go func() {
			done <- s.Run(ctx, func(ctx context.Context, dst []float32) (int, error) {
				if remaining == 0 {
					select {
					case <-resume:
					case <-ctx.Done():
						return 0, ctx.Err()
					}
					for i := range dst {
						dst[i] = -.5
					}
					return len(dst), io.EOF
				}
				n := min(remaining, len(dst))
				for i := range n {
					dst[i] = .5
				}
				remaining -= n
				return n, nil
			})
		}()
		<-s.Ready()
		if n := s.write.Load(); n != 2*source {
			t.Fatal("premature playback", n)
		}
		m := New(a.Format{Rate: 16000, Channels: 2}, 2)
		clip := &a.Clip{Stream: s}
		m.Submit(play(1, a.Music, clip))
		m.Submit(play(2, a.Music, clip))
		m.Submit(play(3, a.Music, &a.Clip{Stream: s}))
		m.Submit(play(4, a.Music, &a.Clip{Stream: (*Stream)(nil)}))
		b := make([]float32, 2*(32000+400))
		m.Render(b)
		if m.Dropped() != 3 || s.Starvations() != 1 || m.Starvations() != 1 {
			t.Fatal("duplicate consumer or gap counter", m.Dropped(), s.Starvations(), m.Starvations())
		}
		if s.ConsumedFrames() != 2*source {
			t.Fatalf("consumed %d source frames after resampling and a gap", s.ConsumedFrames())
		}
		if b[2*31900] != .5 || b[2*31999] > .01 {
			t.Fatal("missing fade out")
		}
		for _, v := range b[64000:] {
			if v != 0 {
				t.Fatal("repeated stale data")
			}
		}
		close(resume)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		m.Render(b[:10000])
		if b[0] >= 0 || b[0] < -.01 || b[200] != -.5 {
			t.Fatal("missing fade in", b[0], b[200])
		}
		if s.Starvations() != 1 || m.Starvations() != 1 || m.voices[0].Clip != nil {
			t.Fatal("EOF counted as starvation")
		}
	})
}

func TestStreamFillStarvedTail(t *testing.T) {
	s, err := NewStream(a.Format{Rate: 44100, Channels: 2})
	if err != nil {
		t.Fatal(err)
	}
	var gaps atomic.Uint64
	var l, r [8]float32
	for i := range l {
		l[i], r[i] = 1, -1
	}
	s.data[0], s.data[1] = 1, -1
	s.write.Store(1)
	s.begin()
	// Both the second frame and EOF arrive too late for this block.
	s.data[2], s.data[3] = -1, 1
	s.write.Store(2)
	s.done.Store(true)
	n := s.fill(l[:], r[:], 48000, &gaps)
	s.commit()
	if n != len(l) || s.ConsumedFrames() != 1 || s.Starvations() != 1 || gaps.Load() != 1 {
		t.Fatal(n, s.ConsumedFrames(), s.Starvations(), gaps.Load())
	}
	for i := range l {
		if i < 2 {
			if l[i] <= 0 || r[i] != -l[i] {
				t.Fatal("lost final sample", i, l[i], r[i])
			}
		} else if l[i] != 0 || r[i] != 0 {
			t.Fatal("stale sample", i, l[i], r[i])
		}
	}
	s.begin()
	n = s.fill(l[:], r[:], 48000, &gaps)
	s.commit()
	if n != 2 || l[0] >= 0 || r[0] != -l[0] || s.ConsumedFrames() != 2 || s.Starvations() != 1 || gaps.Load() != 1 {
		t.Fatal("resume and EOF", n, l, r, s.ConsumedFrames(), s.Starvations(), gaps.Load())
	}
}

func TestStreamWrapAndCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, err := NewStream(a.Format{Rate: 8000, Channels: 2})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		next := 0
		go func() {
			done <- s.Run(ctx, func(_ context.Context, b []float32) (int, error) {
				for i := range len(b) / 2 {
					v := float32(next%101) / 101
					b[i*2], b[i*2+1] = v, -v
					next++
				}
				return len(b), nil
			})
		}()
		<-s.Ready()
		for i := range 50000 {
			if i%800 == 0 {
				time.Sleep(10 * time.Millisecond)
				synctest.Wait()
			}
			l, r, end := s.Next(8000)
			if end || l != -r || i > 40 && math.Abs(float64(l-float32(i%101)/101)) > 1e-6 {
				t.Fatal(i, l, r, end)
			}
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if n := testing.AllocsPerRun(100, func() { s.Next(8000) }); n != 0 {
			t.Fatal("callback allocations", n)
		}
	})
}

func TestMixerCountStreamStarvations(t *testing.T) {
	f := a.Format{Rate: 8000, Channels: 1}
	m := New(f, 2)
	s, err := NewStream(f)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Submit(play(1, a.Music, &a.Clip{Stream: s})) {
		t.Fatal("play")
	}
	var dst [128]float32
	m.Render(dst[:])
	if m.Starvations() != 1 {
		t.Fatal("missed initial gap")
	}
	if n := testing.AllocsPerRun(100, func() { m.Render(dst[:]) }); n != 0 {
		t.Fatal(n)
	}
	if m.Starvations() != 1 {
		t.Fatal("counted silent samples separately")
	}
	s.write.Store(64)
	m.Render(dst[:])
	if m.Starvations() != 2 || s.Starvations() != 2 {
		t.Fatal("missed second gap")
	}
	s.done.Store(true)
	m.Render(dst[:])
	if m.Starvations() != 2 || m.voices[0].Clip != nil {
		t.Fatal("count changed after EOF")
	}
}

// steady is a Stream outside the mixer package's own type.
type steady struct{ left, right float32 }

func (c *steady) Next(int) (float32, float32, bool) { return c.left, c.right, false }

// streamScene plays native streams at several rates, one of them starving
// halfway, beside foreign streams.
func streamScene(tb testing.TB, voices int) (*Mixer, []*Stream) {
	tb.Helper()
	m := New(a.Format{Rate: 48000, Channels: 2}, voices)
	streams := make([]*Stream, 0, voices)
	for i := range voices {
		if i%4 == 3 {
			m.Submit(play(uint32(i), a.Music, &a.Clip{Stream: &steady{.01 * float32(i%5), -.01}}))
			continue
		}
		s, err := NewStream(a.Format{Rate: []int{48000, 44100, 32000}[i%3], Channels: 1 + i%2})
		if err != nil {
			tb.Fatal(err)
		}
		for j := range s.data {
			s.data[j] = float32(math.Sin(float64(j*(i+1)) * .001))
		}
		s.write.Store(uint64(len(s.data) / s.format.Channels))
		streams = append(streams, s)
		c := play(uint32(i), a.Music, &a.Clip{Stream: s})
		c.Sound.Gain, c.Sound.Speed = .05, []float32{1, 1.5, .75}[i%3]
		m.Submit(c)
	}
	return m, streams
}

func BenchmarkStreamFillStarved(b *testing.B) {
	for _, tc := range []struct {
		name   string
		frames uint64
	}{{"empty", 0}, {"partial", 16}} {
		b.Run(tc.name, func(b *testing.B) {
			s, err := NewStream(a.Format{Rate: 44100, Channels: 2})
			if err != nil {
				b.Fatal(err)
			}
			var l, r [blockFrames]float32
			var gaps atomic.Uint64
			b.ReportAllocs()
			for b.Loop() {
				s.write.Add(tc.frames)
				s.begin()
				s.fill(l[:], r[:], 48000, &gaps)
				s.commit()
			}
		})
	}
}

func BenchmarkRenderStreams(b *testing.B) {
	m, streams := streamScene(b, 32)
	block := make([]float32, 2*128)
	b.ReportAllocs()
	for b.Loop() {
		for _, s := range streams {
			if s.write.Load()-s.read.Load() < 4096 {
				s.write.Add(uint64(len(s.data)/s.format.Channels) / 2)
			}
		}
		m.Render(block)
	}
}

// TestStreamOutputHash pins the output of native and foreign streams,
// including a starvation, a fade back in and the end of a stream.
func TestStreamOutputHash(t *testing.T) {
	m, streams := streamScene(t, 12)
	short := streams[1]
	short.write.Store(short.read.Load() + 3000)
	h := fnv.New64a()
	var word [4]byte
	block := make([]float32, 2*480)
	for i := range 300 {
		if i == 100 {
			short.write.Add(20000)
		}
		if i == 200 {
			short.done.Store(true)
		}
		m.Render(block[:2*(97+i%7*61)])
		for _, v := range block[:2*(97+i%7*61)] {
			binary.LittleEndian.PutUint32(word[:], math.Float32bits(v))
			h.Write(word[:])
		}
	}
	if fused() {
		t.Skip("the hash was recorded without fused multiply-add")
	}
	if got, want := h.Sum64(), uint64(0x9f6d83fee5ad7573); got != want {
		t.Fatalf("stream output hash %#x, want %#x (gaps %d)", got, want, m.Starvations())
	}
}
