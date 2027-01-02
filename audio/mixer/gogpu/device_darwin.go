//go:build darwin && (amd64 || arm64)

package gogpu

import "github.com/trogonengine/trogon/audio/drivers"

// New selects the native CoreAudio driver without opening a device.
func New() *Device {
	return &Device{newDriver: func() driver { return audio.NewCoreAudioDriver() }}
}
