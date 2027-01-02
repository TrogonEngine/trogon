//go:build windows || (android && arm64) || (((linux && !android) || darwin || (freebsd && gogpu_pulse)) && (amd64 || arm64))

package arch_test

import (
	"testing"

	"github.com/trogonengine/trogon/audio/mixer/gogpu"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// Check the selected backend's lifecycle interface without opening a device.
func TestNativeMixerDevice(t *testing.T) {
	var device audio.Device = gogpu.New()
	if device == nil {
		t.Fatal("missing native backend")
	}
}
