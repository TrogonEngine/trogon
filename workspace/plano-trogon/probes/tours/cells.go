// This file is added to the terrain package only in the W40 overlay.
package terrain

import (
	"fmt"
	"slices"

	"github.com/trogonengine/core/contracts/physics"
	"github.com/trogonengine/procedural"
)

// ProbeCells runs after the physics step and before the next terrain update.
// Confirm every listed patch is actually held, with no unlisted patches or
// extra colliders. The unedited SDK tour is the only ground owner here.
func (m *Map) ProbeCells(x, z float32) (procedural.Cell, float32, []procedural.Cell, []procedural.Cell, int) {
	sp, ok := physics.SpaceOf(m.w)
	if !ok || m.land == nil || m.stream.window == nil {
		panic("missing terrain or physics space")
	}
	here, ok := m.land.Cell(x, z)
	height, valid := m.land.Height(x, z)
	if !ok || !valid {
		panic("character outside the generated land")
	}
	cells := slices.Clone(m.stream.cells)
	slices.SortFunc(cells, row)
	var ground []procedural.Cell
	for i, c := range cells {
		if _, ok := m.Patch(c); !ok || i > 0 && cells[i-1] == c {
			panic(fmt.Sprintf("missing or duplicate patch %v", c))
		}
		if m.land.HasGround(sp, m.id, m.from.Layer, c) {
			ground = append(ground, c)
		}
	}
	stats := m.Streaming()
	if len(cells) != m.stream.window.Len() || len(cells) != stats.Resident ||
		len(ground) != len(sp.GroundIDs(nil)) || len(ground) != stats.Required || !slices.Contains(ground, here) {
		panic(fmt.Sprintf("incomplete ground at %v, ground %v, resident %v, stats %+v", here, ground, cells, stats))
	}
	return here, height, cells, ground, m.cfg.Workers
}
