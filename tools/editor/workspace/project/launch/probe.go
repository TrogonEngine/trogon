package launch

import (
	"errors"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

// DeviceFromCaps derives the profile class for an adapter already selected
// by a host. Caps has no dedicated memory size. Unknown and null adapters
// provide no class, so they can use the catalog's fallback.
func DeviceFromCaps(c gfx.Caps) Device {
	switch c.DeviceType {
	case gfx.DeviceDiscreteGPU, gfx.DeviceIntegratedGPU, gfx.DeviceVirtualGPU, gfx.DeviceCPU:
		return Device{Kind: c.DeviceType.String()}
	}
	return Device{}
}

// ProbeDevice opens and closes the renderer's preferred headless device
// with the normal driver and limit checks. It never opens a window or
// substitutes the engine's software renderer for a missing adapter.
// On discrete GPUs VRAMMiB is the driver's current device-local budget
// for this process, rounded down to MiB. Zero means no reliable report.
func ProbeDevice() (Device, error) {
	if wgpu.PrimaryBackend() == gfx.BackendSoftware {
		return Device{}, gfx.ErrNoAdapter
	}
	return probeDevice(func(cfg wgpu.Config) (gfx.Device, error) {
		return wgpu.Open(cfg)
	})
}

func probeDevice(open func(wgpu.Config) (gfx.Device, error)) (Device, error) {
	dev, err := open(wgpu.Config{NoFallback: true})
	if err != nil {
		// Native errors may contain driver strings and local paths.
		return Device{}, gfx.ErrNoAdapter
	}
	caps := dev.Caps()
	facts := DeviceFromCaps(caps)
	if caps.DeviceType == gfx.DeviceDiscreteGPU {
		facts.VRAMMiB = dev.Stats().HeapBudget >> 20
	}
	if err := dev.Close(); err != nil {
		return Device{}, errors.New("could not close the device used for probing")
	}
	if facts.Kind == "" {
		return Device{}, gfx.ErrNoAdapter
	}
	return facts, nil
}
