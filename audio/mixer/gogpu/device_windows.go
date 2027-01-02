//go:build windows

package gogpu

import "github.com/trogonengine/trogon/audio/drivers"

// New selects the native WASAPI driver without opening a device.
func New() *Device {
	return &Device{newDriver: func() driver { return audio.NewWASAPIDriver() }}
}
