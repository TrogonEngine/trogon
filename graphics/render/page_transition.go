package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// PageTransitionReady starts compilation without blocking the render
// thread. Keep the entire parent visible until the child can write both
// depth and colour. A failed permutation falls back to an immediate swap.
func (r *Renderer) PageTransitionReady(in gfx.Instance) (ready, supported bool) {
	m, ok := r.meshes.Get(meshHandle(in.Mesh))
	if !ok || m.morphs == nil {
		return true, false
	}
	mat, ok := r.material(in.Material)
	if !ok || mat.lit.Shader != LitShader && r.morphs.custom[mat.lit.Shader] == 0 {
		return true, false
	}
	b := batch{morphed: true}
	keys := [...]gfx.PipelineKey{
		r.meshKey(m, mat.depthKey(in.Fade != 0), b),
		r.sceneKey(r.materialShape(m, mat.lit, b), !mat.blend),
	}
	ready = true
	for _, key := range keys {
		if mirroredTransform(&in.Transform) {
			key = mirrorKey(key)
		}
		_, state := r.cache.state(key)
		if state == pipeFailed {
			return true, false
		}
		if state == pipeMissing {
			r.cache.Request(key)
		}
		ready = ready && state == pipeReady
	}
	return ready, true
}
