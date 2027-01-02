package render

import (
	"errors"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// RayPipelineActive reports whether the last rendered frame has a live
// scene for dedicated TraceRays or DispatchRays batches.
func (r *Renderer) RayPipelineActive() bool {
	if r.closed || !r.HardwareRayQueriesActive() || r.rt.native.group == 0 {
		return false
	}
	d, ok := r.dev.(gfx.RayPipelineDevice)
	return ok && d.SupportsRayPipeline()
}

// TraceRays traces the opaque triangle scene from the latest frame. Instance
// in each hit indexes that frame's Instances, even if traversal skipped other
// objects. CustomData retains the internal ray placement index. Call on the
// render thread between frames. The call waits for the GPU, so batch picks
// together. Returns gfx.ErrUnsupported without an active native pipeline.
func (r *Renderer) TraceRays(rays []gfx.TraceRay) ([]gfx.RayHit, error) {
	if r.closed {
		return nil, gfx.ErrClosed
	}
	if !r.RayPipelineActive() {
		return nil, gfx.ErrUnsupported
	}
	hits, err := r.dev.(gfx.RayPipelineDevice).TraceRays(r.rt.native.group, rays)
	if err != nil {
		return nil, err
	}
	if len(hits) != len(rays) {
		return nil, errors.New("render: incomplete ray batch")
	}
	for i := range hits {
		h := &hits[i]
		if !h.Hit {
			continue
		}
		if uint64(h.Instance) >= uint64(len(r.rt.tlas.order)) {
			return nil, errors.New("render: unknown ray placement")
		}
		k := r.rt.tlas.order[h.Instance]
		if uint64(k) >= uint64(len(r.rt.instOrder)) {
			return nil, errors.New("render: unknown ray instance")
		}
		h.Instance = r.rt.instOrder[k]
	}
	return hits, nil
}
