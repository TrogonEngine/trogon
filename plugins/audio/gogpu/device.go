//go:build windows || (android && arm64) || (((linux && !android) || darwin || (freebsd && gogpu_pulse)) && (amd64 || arm64))

// Package gogpu connects the God3 mixer to native GoGPU playback.
package gogpu

import (
	"errors"
	"sync/atomic"

	"github.com/gogpu/audio"

	a "github.com/trogonengine/trogon/contracts/audio"
)

type driver interface {
	audio.Driver
	Err() error
}

// The God3 mixer already produces interleaved float32. Hand it the driver's
// buffer directly, without creating a second mixer, player or PCM byte stream.
type source func([]float32)

func (s source) ReadFloat32s(buf []float32) (int, error) {
	s(buf)
	return len(buf), nil
}

// Device has one owner for lifecycle calls (audio.Output's service task).
// The app thread can sample Underruns without waiting for a server probe.
type Device struct {
	newDriver func() driver
	current   atomic.Pointer[stream]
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
	p := d.newDriver()
	// Start at 100 ms until the hardware latency sweep (§13).
	if err := p.Open(f.Rate, f.Channels, 100); err != nil {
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
