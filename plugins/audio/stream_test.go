package audio

import (
	"context"
	"io"
	"math"
	"testing"
	"testing/synctest"
	"time"

	a "github.com/trogonengine/trogon/contracts/audio"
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
