//go:build windows || (android && arm64) || (((linux && !android) || darwin || (freebsd && gogpu_pulse)) && (amd64 || arm64))

package trogon_test

import (
	"testing"

	"github.com/trogonengine/trogon/core/contracts/audio"
	"github.com/trogonengine/trogon/mixer/gogpu"
)

// Check the selected backend's lifecycle interface without opening a device.
func TestNativeMixerDevice(t *testing.T) {
	var device audio.Device = gogpu.New()
	if device == nil {
		t.Fatal("missing native backend")
	}
}
