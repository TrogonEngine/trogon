package studio

import (
	"fmt"
	"path/filepath"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/navpreview"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/graphics/render/scene/debugdraw"
	"github.com/trogonengine/trogon/simulation/navigation/colliders"
)

type navigationView struct {
	scene    *project.Scene
	revision uint64
	result   navpreview.Result
	ignore   uuid.UUID
	radius   float64
}

func (e *studio) openNavigation() {
	s := &sheet{name: "navigation", title: "Navigation mesh", note: "Pick two points on the ground. Preview includes a 10 m margin."}
	s.rows = func(string) []sheetRow {
		var rows []sheetRow
		for _, size := range []float64{.2, .4, .8} {
			rows = append(rows, sheetRow{label: fmt.Sprintf("Probe path · %.1f m radius", size), icon: "ruler", do: func() {
				e.closeSheet()
				e.ruler = ruler{on: true, probe: &navigationView{scene: e.scene, radius: size}}
				e.status = "Navigation   /   Click the start and destination"
				e.redraw()
			}})
		}
		// The sheet temporarily hides viewport overlays while it owns input.
		ready := e.ruler.probe != nil && e.ruler.probe.scene == e.scene && e.ruler.points == 2
		if ready && e.ruler.probe.result.Status != "" {
			rows = append(rows, sheetRow{label: "Save preview mesh beside the scene", note: "Includes the active obstacle override", do: func() {
				e.probePath()
				v := e.ruler.probe
				if v.result.Status == "" {
					s.problem = e.status
					return
				}
				data, err := v.result.Mesh.MarshalBinary()
				name := e.scene.Path + ".navmesh"
				if err == nil {
					err = core.WriteFileAtomic(filepath.Join(e.root, name), data)
				}
				if err != nil {
					s.problem = err.Error()
					return
				}
				e.closeSheet()
				e.status = "Saved " + name
			}})
		}
		if !e.none() && ready {
			rows = append(rows, sheetRow{label: "Toggle selected obstacle in preview", icon: "selection", do: func() {
				e.closeSheet()
				v := e.ruler.probe
				id := e.current().id
				if v.ignore == id {
					v.ignore = uuid.UUID{}
				} else {
					v.ignore = id
				}
				e.probePath()
			}})
		}
		rows = append(rows, sheetRow{label: "Hide preview", do: func() { e.closeSheet(); e.ruler = ruler{}; e.redraw() }})
		return rows
	}
	e.showSheet(s)
}

func (e *studio) probePath() {
	u := &e.ruler
	v := u.probe
	point := func(p vec) navpreview.Point {
		return navpreview.Point{X: float64(p[0]), Y: float64(p[1]), Z: float64(p[2])}
	}
	v.revision = e.scene.Document.Revision()
	cache := map[uuid.UUID]*colliders.Triangles{}
	var err error
	v.result, err = navpreview.Probe(e.store(), navpreview.Options{Start: point(u.a), Goal: point(u.b), Radius: v.radius, Ignore: v.ignore}, func(id uuid.UUID) *colliders.Triangles {
		if tr := cache[id]; tr != nil {
			return tr
		}
		state := e.view.meshes.get(id)
		if !state.ok {
			return nil
		}
		m, _ := e.view.meshes.reg.Mesh(state.h)
		if m == nil || m.IndexCount() > 300000 {
			return nil
		}
		tr := &colliders.Triangles{Vertices: make([]vec, m.VertexCount), Indices: make([]uint32, m.IndexCount())}
		for i := range tr.Vertices {
			tr.Vertices[i] = m.Position(i)
		}
		for i := range tr.Indices {
			tr.Indices[i] = m.Index(i)
		}
		cache[id] = tr
		return tr
	})
	if err != nil {
		e.fail(err)
	} else {
		e.status = fmt.Sprintf("Navigation   /   %s   /   %.2f m   /   %d polygons", v.result.Status, v.result.Metres, v.result.Polygons)
	}
	e.view.generation++
}

func (e *studio) navVisible() bool {
	return e.ruler.probe != nil && e.ruler.points == 2 && e.rulerShown() && e.ruler.probe.scene == e.scene
}

func (e *studio) drawNavigation() {
	if !e.navVisible() {
		return
	}
	v := e.ruler.probe
	if v.revision != e.scene.Document.Revision() {
		e.probePath()
	}
	pass := e.colliders.pass
	pos := func(p navpreview.Point) vec { return vec{float32(p.X), float32(p.Y) + .04, float32(p.Z)} }
	for _, s := range v.result.Edges {
		pass.Line(pos(s[0]), pos(s[1]), debugdraw.Style{Color: mgl32.Vec4{.05, .7, .3, .7}, Width: 1, Hidden: .1})
	}
	for i := 1; i < len(v.result.Path); i++ {
		pass.Line(pos(v.result.Path[i-1]), pos(v.result.Path[i]), debugdraw.Style{Color: mgl32.Vec4{.05, .7, 1, 1}, Width: 4, Hidden: .6})
	}
	if v.result.Status != "" && v.result.Status != "complete" {
		pass.Line(e.ruler.a, e.ruler.b, debugdraw.Style{Color: mgl32.Vec4{1, .1, .03, 1}, Width: 3, Hidden: .45})
	}
}
