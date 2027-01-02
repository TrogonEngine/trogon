//go:build windows || (android && arm64) || (((linux && !android) || darwin || (freebsd && gogpu_pulse)) && (amd64 || arm64)) || (js && wasm)

// Package gogpu connects the Trogon mixer to GoGPU playback: the native
// driver of each desktop and mobile system, and Web Audio in a browser.
package gogpu

import (
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/trogonengine/trogon/audio/drivers"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

type driver interface {
	audio.Driver
	Err() error
}

// The Trogon mixer already produces interleaved float32. Hand it the driver's
// buffer directly, without creating a second mixer, player or PCM byte stream.
type source func([]float32)

func (s source) ReadFloat32s(buf []float32) (int, error) {
	s(buf)
	return len(buf), nil
}

// Device has one owner for lifecycle calls (mixer.Output's service task).
// The app thread can sample Underruns without waiting for a server probe,
// and call Resume from a user gesture.
type Device struct {
	newDriver func() driver
	// allowed reports whether the system lets the page make sound yet.
	// Nil means always.
	allowed  func() bool
	latency  atomic.Int32 // requested buffer in milliseconds, zero for the default
	fallback int32        // the default buffer of this system
	current  atomic.Pointer[stream]
}

// DefaultLatency is the buffer a native device asks for, in milliseconds.
// A browser asks for WebLatency, since a slow frame holds its only thread for
// longer than a native buffer lasts.
const (
	DefaultLatency = 100
	WebLatency     = 250
)

// ErrGesture is returned by Start in a browser before the page has had a user
// gesture. mixer.Output keeps the mixer running silently and tries again.
var ErrGesture = errors.New("audio: waiting for a user gesture")

// SetLatency asks for a buffer of ms milliseconds, from 1 to 1000, at the
// next Start; zero restores the default. The driver rounds it to its own
// periods. Smaller buffers lower the delay between a game event and its
// sound, and raise the risk of underruns. Any goroutine may call it.
func (d *Device) SetLatency(ms int) error {
	if ms < 0 || ms > 1000 {
		return fmt.Errorf("audio: invalid latency %d ms", ms)
	}
	d.latency.Store(int32(ms))
	return nil
}

// Latency is the buffer the next Start asks for, in milliseconds.
func (d *Device) Latency() int {
	if ms := d.latency.Load(); ms != 0 {
		return int(ms)
	}
	if d.fallback != 0 {
		return int(d.fallback)
	}
	return DefaultLatency
}

// Resume asks a stream the browser suspended to play again: a page that was
// opened without a gesture, or one the browser interrupted. Call it from a
// user gesture handler (a click, a key or a touch). Native drivers are never
// suspended, and there it does nothing. A refusal shows up as Lost.
func (d *Device) Resume() {
	s := d.current.Load()
	if s == nil || s.driver == nil {
		return
	}
	if p, ok := s.driver.(interface{ Suspended() bool }); ok && p.Suspended() {
		_ = s.driver.Start()
	}
}

type stream struct {
	driver   driver
	render   source
	prior    uint64
	measured bool
}

var _ a.Device = (*Device)(nil)

func (d *Device) Start(f a.Format, render func([]float32)) error {
	if render == nil {
		return errors.New("audio: missing mixer callback")
	}
	var prior uint64
	var measured bool
	if prev := d.current.Load(); prev != nil {
		if prev.driver != nil {
			return errors.New("audio: device already started")
		}
		prior, measured = prev.prior, prev.measured
	}
	// A context made before the first gesture would stay suspended, and the
	// mixer would stop with it. Wait, and let Output's silent clock run.
	if d.allowed != nil && !d.allowed() {
		return ErrGesture
	}
	p := d.newDriver()
	if err := p.Open(f.Rate, f.Channels, d.Latency()); err != nil {
		_ = p.Close()
		return err
	}
	p.SetSource(source(render))
	if err := p.Start(); err != nil {
		_ = p.Close()
		return err
	}
	d.current.Store(&stream{driver: p, render: render, prior: prior, measured: measured})
	return nil
}

func (d *Device) Reconfigure(f a.Format) error {
	s := d.current.Load()
	if s == nil || s.driver == nil {
		return errors.New("audio: device not running")
	}
	if err := d.Close(); err != nil {
		return err
	}
	return d.Start(f, s.render)
}

func (d *Device) Lost() bool {
	s := d.current.Load()
	return s == nil || s.driver == nil || s.driver.Err() != nil
}

func (d *Device) Close() error {
	s := d.current.Load()
	if s == nil || s.driver == nil {
		return nil
	}
	// Drivers fence callbacks in Close, including on device loss.
	err := s.driver.Close()
	count, measured := s.underruns()
	d.current.Store(&stream{prior: count, measured: measured})
	return err
}

// Underruns returns cumulative server-reported underflows across restarts.
// Silent fallback before the first successful start is not a measured zero.
func (d *Device) Underruns() (count uint64, measured bool) {
	s := d.current.Load()
	if s == nil {
		return 0, false
	}
	return s.underruns()
}

func (s *stream) underruns() (uint64, bool) {
	// Audio Queue Services does not report the Pulse server's metric.
	if c, ok := s.driver.(interface{ Underruns() uint64 }); ok {
		return s.prior + c.Underruns(), true
	}
	return s.prior, s.measured
}
