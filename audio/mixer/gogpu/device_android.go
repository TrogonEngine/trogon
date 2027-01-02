//go:build android && arm64

package gogpu

import "github.com/trogonengine/trogon/audio/drivers"

// New selects the native AAudio driver without opening a device.
func New() *Device {
	return &Device{newDriver: func() driver { return audio.NewAAudioDriver() }}
}
