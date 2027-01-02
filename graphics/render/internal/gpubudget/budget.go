// Package gpubudget plans renderer memory without loading a device backend.
package gpubudget

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// Headroom reports the remaining space under both the application's limit
// and the device heap budget. Zero limits impose no restriction.
func Headroom(stats gfx.DeviceStats, limit uint64) uint64 {
	free := ^uint64(0)
	if limit != 0 {
		free = limit - min(limit, stats.Memory.Total())
	}
	if heap := stats.HeapBudget; heap != 0 {
		free = min(free, heap-min(heap, max(stats.Memory.Total(), stats.HeapUsage)))
	}
	return free
}

// PoseBudget budgets node and triangle buffers for animated meshes.
// Each binding has a separate storage limit. Account for both new buffers
// together because a replaced buffer may still be in flight. Resident
// capacity consumes no extra headroom on a reuse frame.
type PoseBudget struct {
	Limit, Free       uint64
	Resident, Planned [2]uint64
}

// Plan chooses buffer capacities for the frame. It returns false when
// even exact allocation cannot fit the available memory.
func (b *PoseBudget) Plan(nodes, triangles uint64, vertices int, gpu bool) bool {
	// The host pathway reuses one vertex scratch slice across all poses.
	// GPU tasks directly gather referenced corners from the original mesh.
	if !gpu && uint64(vertices) > b.Limit/16 {
		return false
	}
	sizes := [2]uint64{max(nodes, 256), max(triangles, 256)}
	var exact, rounded uint64
	for i, n := range sizes {
		if n > b.Limit {
			return false
		}
		if n <= b.Resident[i] {
			b.Planned[i] = b.Resident[i]
			continue
		}
		exact += n
		capacity := max(b.Resident[i], 256)
		for capacity < n {
			capacity = min(capacity*2, b.Limit)
		}
		rounded += capacity
		b.Planned[i] = capacity
	}
	if exact > b.Free {
		return false
	}
	if rounded > b.Free {
		for i, n := range sizes {
			b.Planned[i] = max(n, b.Resident[i])
		}
	}
	return true
}
