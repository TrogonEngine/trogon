//go:build freebsd && gogpu_pulse && (amd64 || arm64)

package gogpu

import "github.com/gogpu/audio"

// New selects the native Pulse driver without opening a device.
func New() *Device {
	return &Device{newDriver: func() driver { return audio.NewPulseDriver() }}
}
