package launch

import (
	"errors"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

type probeAdapter struct {
	gfx.Device
	kind     gfx.DeviceType
	budget   uint64
	closed   int
	closeErr error
}

func (p *probeAdapter) Caps() gfx.Caps {
	return gfx.Caps{DeviceType: p.kind, Adapter: "private name", Driver: "/local/driver"}
}

func (p *probeAdapter) Stats() gfx.DeviceStats {
	return gfx.DeviceStats{HeapBudget: p.budget, HeapUsage: 200 << 20}
}

func (p *probeAdapter) Close() error {
	p.closed++
	return p.closeErr
}

func TestProbeDevice(t *testing.T) {
	for _, tc := range []struct {
		kind   gfx.DeviceType
		budget uint64
		want   Device
	}{
		{gfx.DeviceDiscreteGPU, 4096<<20 + 500, Device{Kind: "discrete-gpu", VRAMMiB: 4096}},
		{gfx.DeviceDiscreteGPU, 0, Device{Kind: "discrete-gpu"}},
		{gfx.DeviceIntegratedGPU, 2048 << 20, Device{Kind: "integrated-gpu"}},
		{gfx.DeviceVirtualGPU, 8192 << 20, Device{Kind: "virtual-gpu"}},
		{gfx.DeviceCPU, 16384 << 20, Device{Kind: "cpu"}},
		{gfx.DeviceNone, 0, Device{}},
		{gfx.DeviceOther, 0, Device{}},
	} {
		t.Run(tc.kind.String(), func(t *testing.T) {
			adapter := &probeAdapter{kind: tc.kind, budget: tc.budget}
			got, err := probeDevice(func(cfg wgpu.Config) (gfx.Device, error) {
				if !cfg.NoFallback || cfg.LowPower || cfg.IgnoreBlocklist || cfg.Backend != "" {
					t.Fatalf("unexpected probe settings: %+v", cfg)
				}
				return adapter, nil
			})
			if got != tc.want || (err != nil) != (tc.want.Kind == "") || adapter.closed != 1 {
				t.Fatalf("got %+v err=%v close count=%d", got, err, adapter.closed)
			}
		})
	}
}

func TestProbeFailure(t *testing.T) {
	private := errors.New("/local/driver")
	got, err := probeDevice(func(wgpu.Config) (gfx.Device, error) { return nil, private })
	if got != (Device{}) || err != gfx.ErrNoAdapter {
		t.Fatal(got, err)
	}
	adapter := &probeAdapter{kind: gfx.DeviceDiscreteGPU, closeErr: private}
	got, err = probeDevice(func(wgpu.Config) (gfx.Device, error) { return adapter, nil })
	if got != (Device{}) || err == nil || err.Error() == private.Error() || adapter.closed != 1 {
		t.Fatal(got, err)
	}
}
