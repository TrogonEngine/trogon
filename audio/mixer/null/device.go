// Package null supplies an offline device. Its clock advances explicitly
// for replay, benchmarks and deterministic tests.
package null

import (
	"errors"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

type Device struct {
	format audio.Format
	render func([]float32)
	Frames uint64
	buffer []float32
}

var _ audio.Device = (*Device)(nil)

func (d *Device) Start(f audio.Format, render func([]float32)) error {
	if render == nil || d.render != nil {
		return errors.New("invalid null device callback")
	}
	if err := d.Reconfigure(f); err != nil {
		return err
	}
	d.render = render
	return nil
}
func (d *Device) Reconfigure(f audio.Format) error {
	if f.Rate <= 0 || f.Channels < 1 || f.Channels > 32 {
		return errors.New("invalid audio format")
	}
	d.format = f
	d.buffer = make([]float32, 256*f.Channels)
	return nil
}
func (d *Device) Lost() bool   { return false }
func (d *Device) Close() error { d.render = nil; return nil }
func (d *Device) Advance(frames int) {
	for d.render != nil && frames > 0 {
		n := min(256, frames)
		d.render(d.buffer[:n*d.format.Channels])
		frames -= n
		d.Frames += uint64(n)
	}
}
