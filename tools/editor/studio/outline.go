package studio

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render"
)

// Lines around the selection, in linear light. The part behind other
// objects stays faintly visible, to find an object in a full room.
var (
	selectedLine = render.Outline{Color: mgl32.Vec4{.05, .9, .55, 1}, Width: 2, Hidden: .35}
	groupLine    = render.Outline{Color: mgl32.Vec4{.03, .45, .28, 1}, Width: 2, Hidden: .35}
)

// outlineSelection lists the proxies the viewport draws a line around: the
// current object, then each other object of the group on its own. An entity
// without a mesh is outlined together with the parts under it.
func (v *viewport) outlineSelection(s *session, st world.Store, marked map[uuid.UUID]bool) {
	v.outlines = v.outlines[:0]
	if v.hideHighlight {
		return
	}
	var parts map[uuid.UUID][]int // node indexes by parent
	add := func(i int, line render.Outline) {
		if s.nodes[i].holds && parts == nil {
			parts = map[uuid.UUID][]int{}
			for j, n := range s.nodes {
				if n.parent != (uuid.UUID{}) {
					parts[n.parent] = append(parts[n.parent], j)
				}
			}
		}
		seen := []int{i}
		for k := 0; s.nodes[i].holds && k < len(seen); k++ {
			for _, j := range parts[s.nodes[seen[k]].id] {
				if j != i && len(seen) < len(s.nodes) {
					seen = append(seen, j)
				}
			}
		}
		for _, j := range seen {
			if s.nodes[j].land == nil && !s.nodes[j].hidden {
				line.Entities = append(line.Entities, st.ID(v.cubes[j]))
			}
		}
		if len(line.Entities) > 0 {
			v.outlines = append(v.outlines, line)
		}
	}
	for i := range s.nodes {
		if v.hover == s.nodes[i].id && v.hover != (uuid.UUID{}) && s.play == nil && i != s.selected && !marked[v.hover] {
			add(i, hoverLine)
		}
	}
	if s.selected < 0 || s.selected >= len(s.nodes) {
		return
	}
	// Later outlines win where a part is selected along with its parent.
	for i, n := range s.nodes {
		if i != s.selected && marked[n.id] {
			add(i, groupLine)
		}
	}
	add(s.selected, selectedLine)
}

// drawOutlines hands the lines to the renderer before it draws the
// viewport. A renderer made after a device loss gets them again.
func (e *studio) drawOutlines(renderer gfx.Renderer, preview bool) {
	r, ok := renderer.(*render.Renderer)
	if !ok || r == nil {
		return
	}
	var list []render.Outline
	if !preview {
		list = e.view.outlines
	}
	if err := r.SetOutlines(list); err != nil && e.outlineErr == nil {
		e.outlineErr = err
		e.log.Warn("studio: the selection has no outline", "err", err)
	}
}
