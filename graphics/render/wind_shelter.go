package render

import (
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// Resolve the selected buildings once, before GI, shadow caching and
// camera histories read the field. Restore the packet on every exit.
func (r *Renderer) resolveShelters(p *gfx.FramePacket) func() {
	boxes := &p.Environment.Wind.Shelters
	var restore func()
	for i, q := range boxes {
		if q.Instance == 0 {
			continue
		}
		if restore == nil {
			given := *boxes
			restore = func() { *boxes = given }
		}
		boxes[i] = weather.WindShelter{}
		if uint64(q.Instance) > uint64(len(p.Instances)) {
			continue
		}
		instance := &p.Instances[q.Instance-1]
		mesh, ok := r.meshes.Get(meshHandle(instance.Mesh))
		if !ok {
			continue
		}
		b := casterBox(&instance.Transform, mesh)
		if b.valid() {
			boxes[i] = weather.WindShelter{Center: b.center, Half: b.half, Strength: q.Strength}
		}
	}
	return restore
}
