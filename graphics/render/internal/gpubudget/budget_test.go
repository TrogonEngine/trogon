package gpubudget

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestRayPoseAdaptiveBudget(t *testing.T) {
	const mib = 1 << 20
	b := PoseBudget{Limit: 256 * mib, Free: 192 * mib}
	if !b.Plan(30*mib, 140*mib, 2*mib, false) || b.Planned != [2]uint64{30 * mib, 140 * mib} {
		t.Fatal(b)
	}
	b.Resident = b.Planned
	b.Free = Headroom(gfx.DeviceStats{HeapBudget: 512 * mib, HeapUsage: 511 * mib}, 0)
	if !b.Plan(30*mib, 140*mib, 2*mib, false) || b.Plan(31*mib, 140*mib, 2*mib, false) {
		t.Fatal(b)
	}
	b.Free = Headroom(gfx.DeviceStats{}, 32*mib)
	if !b.Plan(31*mib, 140*mib, 2*mib, false) || b.Plan(33*mib, 140*mib, 2*mib, false) {
		t.Fatal(b)
	}
	if b.Plan(256, 257*mib, 1, true) || b.Plan(256, 256, 17*mib, false) || !b.Plan(256, 256, 17*mib, true) {
		t.Fatal("device and host limits", b)
	}
}
