package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// MeshRetirement follows the generational handle of the last index buffer
// through deferred deletion. No readback or queue wait is required.
type MeshRetirement struct {
	dev   gfx.Device
	index gfx.BufferID
}

// Pending reports whether the previous allocation still occupies memory.
func (t MeshRetirement) Pending() bool { return t.index != 0 && t.dev.Bytes(t.index.Resource()) != 0 }

// RetireMesh is DestroyMesh with a token for a stream's residency ledger.
func (r *Renderer) RetireMesh(id gfx.MeshID) (MeshRetirement, error) {
	var t MeshRetirement
	if m, ok := r.meshes.Get(meshHandle(id)); ok {
		t = MeshRetirement{r.dev, m.ibuf}
	}
	return t, r.DestroyMesh(id)
}

// PageRayBytes reserves one triangle record and at most two nodes per
// triangle. Driver-specific build scratch can be reserved separately.
func (r *Renderer) PageRayBytes(triangles uint64) uint64 {
	if !r.builtins || r.cfg.DisableRayTracing {
		return 0
	}
	return triangles * (rayTriangleSize + 2*gpuBvhNodeSize)
}
