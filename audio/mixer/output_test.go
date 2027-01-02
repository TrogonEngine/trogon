package mixer

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

type fakeDevice struct {
	lost, fail     bool
	starts, closes int
	render         func([]float32)
}

func (d *fakeDevice) Start(f a.Format, render func([]float32)) error {
	d.starts++
	if d.fail {
		return errors.New("no device")
	}
	d.render = render
	d.lost = false
	return nil
}
func (d *fakeDevice) Reconfigure(a.Format) error { return nil }
func (d *fakeDevice) Lost() bool                 { return d.lost }
func (d *fakeDevice) Close() error               { d.closes++; d.render = nil; return nil }

func TestDeviceLost(t *testing.T) {
	d := &fakeDevice{}
	m := New(stereo, 2)
	out := Output{Device: d, Mixer: m}
	now := time.Now()
	out.poll(now)
	m.Submit(play(1, a.Music, tone(0)))
	var b [960]float32
	d.render(b[:])
	d.lost, d.fail = true, true
	for i := 1; i <= 100; i++ {
		out.poll(now.Add(time.Duration(i) * 10 * time.Millisecond))
	}
	if m.frames != 48480 || d.starts != 3 || d.closes != 1 || out.online {
		t.Fatal(m.frames, d.starts, d.closes)
	}
	d.fail = false
	out.poll(now.Add(1010 * time.Millisecond))
	if !out.online {
		t.Fatal("no reconnect")
	}
	d.render(b[:])
	if b[0] == 0 {
		t.Fatal("lost music")
	}
	out.close()
	want := OutputStats{DeviceFrames: 960, SilentFrames: 48480, Starts: 2, StartFailures: 2, Losses: 1}
	if got := out.Stats(); got != want {
		t.Fatalf("device stats %+v, want %+v", got, want)
	}
}

func TestSilentClock(t *testing.T) {
	for _, rate := range []int{11025, 44100, 48000, 96000} {
		m := New(a.Format{Rate: rate, Channels: 2}, 2)
		out := Output{Mixer: m}
		start := time.Now()
		out.poll(start)
		// The service ticker skips notifications while a long probe runs.
		for _, ms := range []int{10, 20, 109, 315, 351, 812, 999, 1000} {
			out.poll(start.Add(time.Duration(ms) * time.Millisecond))
			if want := uint64(rate * ms / 1000); m.frames != want {
				t.Fatalf("%d Hz at %d ms: rendered %d frames, want %d", rate, ms, m.frames, want)
			}
		}
		out.SetSuspended(true)
		out.poll(start.Add(2 * time.Second))
		out.SetSuspended(false)
		out.poll(start.Add(time.Hour))
		out.poll(start.Add(time.Hour + time.Second))
		if m.frames != uint64(rate*2) || out.Stats() != (OutputStats{SilentFrames: m.frames}) {
			t.Fatalf("%d Hz: %d frames after resume", rate, m.frames)
		}
	}
}

// threadDevice calls render on its own goroutine like a real backend.
// Close waits for the callback to stop, the fence Output relies on.
type threadDevice struct {
	stop chan struct{}
	done chan struct{}
	lost atomic.Bool
}

func (d *threadDevice) Start(f a.Format, render func([]float32)) error {
	d.stop, d.done = make(chan struct{}), make(chan struct{})
	d.lost.Store(false)
	go func(stop, done chan struct{}) {
		defer close(done)
		b := make([]float32, f.Rate/100*f.Channels)
		for {
			select {
			case <-stop:
				return
			default:
				render(b)
				time.Sleep(time.Millisecond)
			}
		}
	}(d.stop, d.done)
	return nil
}
func (d *threadDevice) Reconfigure(a.Format) error { return nil }
func (d *threadDevice) Lost() bool                 { return d.lost.Load() }
func (d *threadDevice) Close() error {
	close(d.stop)
	<-d.done
	return nil
}

// Run with go test -race: the service task, the device callback and the
// app thread (Stats, SetSuspended) never share non-atomic state.
func TestOutputConcurrent(t *testing.T) {
	d := &threadDevice{}
	out := &Output{Device: d, Mixer: New(stereo, 2)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- out.Run(ctx) }()
	deadline := time.Now().Add(300 * time.Millisecond)
	for i := 0; time.Now().Before(deadline); i++ {
		_ = out.Stats()
		_ = out.Mixer.Dropped()
		if i%50 == 25 {
			out.SetSuspended(true)
		}
		if i%50 == 40 {
			out.SetSuspended(false)
		}
		if i%120 == 60 {
			d.lost.Store(true)
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if s := out.Stats(); s.Starts == 0 || s.DeviceFrames == 0 {
		t.Fatalf("device never ran: %+v", s)
	}
}
