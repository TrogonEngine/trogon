//go:build android && arm64

package gogpu

import "github.com/gogpu/audio"

// New selects the native AAudio driver without opening a device.
func New() *Device {
	return &Device{newDriver: func() driver { return audio.NewAAudioDriver() }}
}
