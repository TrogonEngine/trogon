//go:build windows || (android && arm64) || (((linux && !android) || darwin || (freebsd && gogpu_pulse)) && (amd64 || arm64)) || (js && wasm)

package gogpu

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/trogonengine/trogon/audio/drivers"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

type fake struct {
	audio.NullDriver
	src                          audio.ReadFloat32er
	openErr, startErr, streamErr error
	rate, channels, ms, closes   int
	underruns                    atomic.Uint64
	callbacks                    sync.WaitGroup
}

func (f *fake) Open(rate, channels, ms int) error {
	f.rate, f.channels, f.ms = rate, channels, ms
	return f.openErr
}
func (f *fake) SetSource(src audio.ReadFloat32er) { f.src = src }
func (f *fake) Start() error {
	if f.src == nil {
		return errors.New("start without a source")
	}
	return f.startErr
}
func (f *fake) Err() error        { return f.streamErr }
func (f *fake) Underruns() uint64 { return f.underruns.Load() }
func (f *fake) Close() error {
	f.callbacks.Wait()
	f.closes++
	f.src = nil
	return nil
}

func TestDirectMixer(t *testing.T) {
	f := new(fake)
	d := &Device{newDriver: func() driver { return f }}
	format := a.Format{Rate: 48000, Channels: 2}
	if d.Start(format, nil) == nil {
		t.Fatal("accepted nil callback")
	}
	var dst [960]float32
	render := func(buf []float32) {
		if &buf[0] != &dst[0] {
			t.Fatal("copied mixer buffer")
		}
		for i := 0; i < len(buf); i += 2 {
			buf[i], buf[i+1] = .25, -.5
		}
	}
	if err := d.Start(format, render); err != nil {
		t.Fatal(err)
	}
	if d.Start(format, render) == nil || d.Lost() || f.rate != 48000 || f.channels != 2 || f.ms != 100 {
		t.Fatal("invalid start")
	}
	n, err := f.src.ReadFloat32s(dst[:])
	if n != len(dst) || err != nil || dst[n-2] != .25 || dst[n-1] != -.5 {
		t.Fatal(n, err)
	}
	if got := testing.AllocsPerRun(1000, func() { _, _ = f.src.ReadFloat32s(dst[:]) }); got != 0 {
		t.Fatal("callback allocations", got)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestServerUnderruns(t *testing.T) {
	failure := errors.New("disconnected")
	drivers := []*fake{{openErr: failure}, {startErr: failure}, {}, {}, {openErr: failure}, {}}
	next := 0
	d := &Device{newDriver: func() driver { next++; return drivers[next-1] }}
	check := func(want uint64, measured bool) {
		t.Helper()
		if n, ok := d.Underruns(); n != want || ok != measured {
			t.Fatalf("driver %d: got (%d,%t), want (%d,%t)", next, n, ok, want, measured)
		}
	}
	format := a.Format{Rate: 48000, Channels: 2}
	render := func(b []float32) { b[0] = 1 }
	check(0, false)
	for i := range 2 {
		if err := d.Start(format, render); !errors.Is(err, failure) || drivers[i].closes != 1 {
			t.Fatal("failed probe", i, err)
		}
		check(0, false)
	}
	if err := d.Start(format, render); err != nil {
		t.Fatal(err)
	}
	check(0, true)
	drivers[2].underruns.Store(2)
	check(2, true)
	if err := d.Reconfigure(a.Format{Rate: 44100, Channels: 1}); err != nil {
		t.Fatal(err)
	}
	f := drivers[3]
	b := []float32{0}
	if _, err := f.src.ReadFloat32s(b); err != nil || b[0] != 1 || f.rate != 44100 || f.channels != 1 || drivers[2].closes != 1 {
		t.Fatal("reconfigure", err)
	}
	f.streamErr = failure
	f.underruns.Store(3)
	if !d.Lost() {
		t.Fatal("missed server loss")
	}
	check(5, true)
	if d.Close() != nil || d.Close() != nil || f.closes != 1 {
		t.Fatal("double close")
	}
	check(5, true)
	if !errors.Is(d.Start(format, render), failure) {
		t.Fatal("probe should fail")
	}
	check(5, true)
	if err := d.Start(format, render); err != nil || d.Lost() {
		t.Fatal("reconnect", err)
	}
	drivers[5].underruns.Store(1)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	check(6, true)
}

func TestCloseWaitsForMixer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := new(fake)
		d := &Device{newDriver: func() driver { return f }}
		entered, release, closed := make(chan struct{}), make(chan struct{}), make(chan struct{})
		if err := d.Start(a.Format{Rate: 48000, Channels: 2}, func([]float32) { close(entered); <-release; f.underruns.Add(1) }); err != nil {
			t.Fatal(err)
		}
		f.callbacks.Go(func() { _, _ = f.src.ReadFloat32s(make([]float32, 2)) })
		<-entered
		go func() { _ = d.Close(); close(closed) }()
		synctest.Wait()
		select {
		case <-closed:
			t.Fatal("closed while the mixer was active")
		default:
		}
		if n, ok := d.Underruns(); !ok || n != 0 {
			t.Fatal(n, ok)
		}
		close(release)
		<-closed
		if n, ok := d.Underruns(); !ok || n != 1 {
			t.Fatal("lost final underflow", n, ok)
		}
	})
}

// Invalid formats are rejected before the driver can connect to a server.
func TestInvalidFormat(t *testing.T) {
	d := New()
	if err := d.Start(a.Format{}, func([]float32) { t.Fatal("unexpected callback") }); err == nil {
		t.Fatal("accepted empty format")
	}
	if n, ok := d.Underruns(); ok || n != 0 {
		t.Fatal(n, ok)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
}

type unmetered struct{ driver }

func TestNoFabricatedUnderruns(t *testing.T) {
	d := &Device{newDriver: func() driver { return unmetered{new(fake)} }}
	for range 2 {
		if err := d.Start(a.Format{Rate: 48000, Channels: 2}, func([]float32) {}); err != nil {
			t.Fatal(err)
		}
		if n, measured := d.Underruns(); measured || n != 0 {
			t.Fatal("unmetered during playback", n, measured)
		}
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
		if n, measured := d.Underruns(); measured || n != 0 {
			t.Fatal("unmetered after close", n, measured)
		}
	}
}

func TestLatency(t *testing.T) {
	f := new(fake)
	d := &Device{newDriver: func() driver { return f }}
	format := a.Format{Rate: 48000, Channels: 2}
	for _, ms := range []int{-1, 1001} {
		if d.SetLatency(ms) == nil {
			t.Fatal("accepted latency", ms)
		}
	}
	for _, tc := range []struct{ set, want int }{{0, DefaultLatency}, {20, 20}, {0, DefaultLatency}} {
		if err := d.SetLatency(tc.set); err != nil {
			t.Fatal(err)
		}
		if err := d.Start(format, func([]float32) {}); err != nil {
			t.Fatal(err)
		}
		if f.ms != tc.want || d.Latency() != tc.want {
			t.Fatalf("asked for %d ms, want %d", f.ms, tc.want)
		}
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
	}
	web := &Device{newDriver: func() driver { return f }, fallback: WebLatency}
	if err := web.Start(format, func([]float32) {}); err != nil || f.ms != WebLatency {
		t.Fatal("web default", f.ms, err)
	}
}

// suspended is a driver the browser holds until a gesture.
type suspended struct {
	fake
	held   bool
	starts int
}

func (s *suspended) Start() error    { s.starts++; s.held = s.starts == 1; return s.fake.Start() }
func (s *suspended) Suspended() bool { return s.held }

func TestWaitForGesture(t *testing.T) {
	s := new(suspended)
	opened := 0
	gesture := false
	d := &Device{newDriver: func() driver { opened++; return s }, allowed: func() bool { return gesture }}
	format := a.Format{Rate: 48000, Channels: 2}
	d.Resume() // before any stream
	if err := d.Start(format, func([]float32) {}); !errors.Is(err, ErrGesture) || opened != 0 || !d.Lost() {
		t.Fatal("opened a context before a gesture", err, opened)
	}
	if n, measured := d.Underruns(); n != 0 || measured {
		t.Fatal(n, measured)
	}
	gesture = true
	if err := d.Start(format, func([]float32) {}); err != nil || opened != 1 || d.Lost() {
		t.Fatal(err, opened)
	}
	d.Resume()
	if s.starts != 2 || s.held {
		t.Fatal("resume", s.starts)
	}
	d.Resume() // playing: nothing to do
	if s.starts != 2 {
		t.Fatal("restarted a playing stream", s.starts)
	}
	native := &Device{newDriver: func() driver { return new(fake) }}
	if err := native.Start(format, func([]float32) {}); err != nil {
		t.Fatal(err)
	}
	native.Resume()
	if err := errors.Join(d.Close(), native.Close()); err != nil {
		t.Fatal(err)
	}
}
