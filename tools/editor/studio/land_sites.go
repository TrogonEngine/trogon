package studio

import (
	"image"

	"github.com/trogonengine/trogon/environment/procedural"
)

// Visit the focused patch first. Bound both projection work and the number
// of markers so dense forests still leave the ground readable.
func (e *studio) visitVisibleSites(g gizmoFrame, canvas image.Rectangle, draw func(axisPoint, bool)) {
	m, ok := e.view.terrain()
	if !ok {
		return
	}
	f := e.view.focus
	center, ok := m.PatchCell(f[0], f[2])
	if !ok {
		return
	}
	samples, markers := 16384, 512
	visit := func(site procedural.Instance) bool {
		samples--
		pos := vec{float32(site.X), float32(site.Y) / 100, float32(site.Z)}
		if pt, ok := projectKey(g, pos); ok && axisPixel(pt).In(canvas) {
			draw(pt, m.HasProp(site.Asset))
			markers--
		}
		return markers > 0 && samples > 0
	}
	for r := int32(0); r <= 2; r++ {
		for dz := -r; dz <= r; dz++ {
			for dx := -r; dx <= r; dx++ {
				if max(dx, -dx, dz, -dz) != r {
					continue
				}
				if !m.VisitPropSites(procedural.Cell{X: center.X + dx, Z: center.Z + dz}, visit) {
					return
				}
			}
		}
	}
}
