package studio

import (
	"errors"
	"fmt"
	"image"

	"github.com/go-gl/mathgl/mgl32"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func (e *studio) canSnapVertices() error {
	if !e.editable3D() {
		return errors.New("select objects in the 3D scene")
	}
	return e.canEditObjects()
}

func (e *studio) snapVertices() {
	if err := e.canSnapVertices(); err != nil {
		e.fail(err)
		return
	}
	edit, err := e.transformSelection()
	if err != nil {
		e.fail(err)
		return
	}
	focus := e.current().id
	s := &sheet{name: "vertex-snap", title: "Snap mesh vertices", side: true}
	s.leavePreview = func() { e.refresh(focus); e.redraw() }
	var g gizmoFrame
	var from, to snapVertex
	reset := func() {
		if edit.revision != e.scene.Document.Revision() || e.conflict != nil || e.play != nil {
			s.problem = "Scene changed. Reopen vertex snapping."
			return
		}
		for i := range edit.roots {
			edit.roots[i].to = edit.roots[i].from
		}
		edit.show(e.nodes)
		from, to = snapVertex{}, snapVertex{}
		s.problem = ""
		s.note = "Click an orange vertex on the selection."
		s.stale = true
		e.redraw()
	}
	reset()
	s.paintChart = func(p painter, _ image.Rectangle) {
		vp := e.viewRect(p.size)
		g = e.viewFrame(vp)
		s.canvas = vp
		s.canvas.Max.X = min(s.canvas.Max.X, s.area.Min.X)
		if s.canvas.Empty() {
			return
		}
		if to.state == nil {
			color := uint32(theme.Orange)
			if from.state != nil {
				color = theme.Jade
			}
			dots := 0
			e.walkVertices(edit, from.state == nil, g, s.canvas.Inset(2), true, func(_ snapVertex, pt image.Point) {
				p.fill(image.Rect(pt.X-2, pt.Y-2, pt.X+2, pt.Y+2), color)
				dots++
			})
			const noDots = "Frame two loaded rigid meshes in the view first."
			if dots == 0 && s.problem == "" {
				s.problem = noDots
			} else if dots > 0 && s.problem == noDots {
				s.problem = ""
			}
		}
		for _, v := range []snapVertex{from, to} {
			if v.state == nil {
				continue
			}
			pt := g.project(v.position)
			if !pt.In(s.canvas.Inset(7)) {
				continue
			}
			color := uint32(theme.Orange)
			if v.object == to.object {
				color = theme.Jade
			}
			outline(p.fill, image.Rect(pt.X-6, pt.Y-6, pt.X+7, pt.Y+7), color, 2)
		}
	}
	valid := func() bool {
		if edit.revision != e.scene.Document.Revision() || e.play != nil || e.conflict != nil {
			s.problem = "Scene changed. Reopen vertex snapping."
			return false
		}
		if from.state != nil && !from.current(e) || to.state != nil && !to.current(e) {
			s.problem = "Mesh changed. Pick the vertices again."
			return false
		}
		return true
	}
	s.stroke = func(pt image.Point, first bool) {
		if !first || !valid() || to.state != nil {
			return
		}
		v, ok := e.nearestVertex(edit, from.state == nil, g, s.canvas, pt)
		if !ok {
			s.problem = "Click closer to a mesh vertex."
			return
		}
		s.problem = ""
		if from.state == nil {
			from = v
			s.note = "Click a green vertex on another object."
		} else {
			if err := edit.preview(e.nodes, vec{}, v.position.Sub(from.position), mgl32.QuatIdent(), 1); err != nil {
				s.problem = sentence(err)
				return
			}
			to = v
			s.note = "Preview the move before applying it."
			e.redraw()
		}
		s.stale = true
	}
	s.rows = func(string) []sheetRow {
		var rows []sheetRow
		for _, v := range []snapVertex{from, to} {
			if v.state != nil {
				rows = append(rows, sheetRow{label: v.name, note: fmt.Sprintf("Vertex %d", v.index), heading: true, raw: true})
			}
		}
		if to.state != nil {
			delta := to.position.Sub(from.position)
			rows = append(rows, sheetRow{label: "Move by", note: fmt.Sprintf("%.3f, %.3f, %.3f m", delta[0], delta[1], delta[2]), heading: true},
				sheetRow{label: "Apply in one undo step", do: func() {
					if !valid() {
						return
					}
					if err := edit.commit(e, "Snap mesh vertices"); err != nil {
						s.problem = sentence(err)
						return
					}
					e.closeSheet()
				}})
		}
		if from.state != nil {
			rows = append(rows, sheetRow{label: "Pick again", do: reset})
		}
		return append(rows, sheetRow{label: "Cancel", key: "Esc", do: e.closeSheet})
	}
	e.showSheet(s)
}
