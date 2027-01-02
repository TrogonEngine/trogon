package studio

import (
	"image"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// A vertex is tied to one version of a loaded mesh. Never commit a point
// selected on the previous geometry after an import finishes.
type snapVertex struct {
	object, mesh uuid.UUID
	name         string
	index        int
	position     vec
	state        *meshState
	revision     uint32
}

func (v snapVertex) current(e *studio) bool {
	st := e.view.meshes.loaded[v.mesh]
	if st == nil || st != v.state || !st.ok || st.revision != v.revision {
		return false
	}
	status := e.view.meshes.reg.Status(st.h)
	return status.State == assets.StateReady && status.Revision == v.revision
}

func meshVertex(n *node, m *assets.Mesh, index int) vec {
	position := vec(m.Position(index))
	for axis := range 3 {
		position[axis] *= n.pose.Scale[axis]
	}
	return n.pose.Position.Add(n.pose.Rotation.Rotate(position))
}

// Markers get a limited drawing budget. A click checks the full mesh,
// including vertices between the markers on dense geometry.
func (e *studio) walkVertices(edit *transformEdit, source bool, g gizmoFrame, area image.Rectangle, markers bool, visit func(snapVertex, image.Point)) {
	remaining := 4096
	for i := range e.nodes {
		n := &e.nodes[i]
		j, ok := edit.byID[n.id]
		if (ok && j >= 0) != source || n.hidden || n.land != nil || n.key != "" {
			continue
		}
		st := e.view.meshes.loaded[n.mesh.Mesh]
		if st == nil || !st.ok {
			continue
		}
		m, ok := e.view.meshes.reg.Mesh(st.h)
		if !ok || m.Baked != nil || len(m.Morphs) != 0 {
			continue
		}
		stride := 1
		if markers {
			stride = max(1, (int(m.VertexCount)+511)/512)
		}
		for k := 0; k < int(m.VertexCount); k += stride {
			pos := meshVertex(n, m, k)
			projected, ok := projectKey(g, pos)
			if !ok {
				continue
			}
			pt := axisPixel(projected)
			if !pt.In(area) {
				continue
			}
			visit(snapVertex{n.id, n.mesh.Mesh, n.name, k, pos, st, st.revision}, pt)
			if markers {
				remaining--
				if remaining == 0 {
					return
				}
			}
		}
	}
}

func (e *studio) nearestVertex(edit *transformEdit, source bool, g gizmoFrame, area image.Rectangle, pt image.Point) (snapVertex, bool) {
	best := cornerReach*cornerReach + 1
	var nearest snapVertex
	var depth float32
	e.walkVertices(edit, source, g, area, false, func(v snapVertex, at image.Point) {
		delta := at.Sub(pt)
		distance := delta.X*delta.X + delta.Y*delta.Y
		if distance > best {
			return
		}
		z := -g.inverse.Rotate(v.position.Sub(g.eye))[2]
		if distance < best || z < depth {
			nearest, best, depth = v, distance, z
		}
	})
	return nearest, nearest.state != nil
}
