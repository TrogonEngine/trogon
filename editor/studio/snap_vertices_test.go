package studio

import (
	"image"
	"math"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

func TestNearestVertex(t *testing.T) {
	e := &studio{}
	previewObjects(e)
	n := &e.nodes[0]
	e.view.meshes.get(n.mesh.Mesh)
	n.pose.Scale = vec{2, 1, 3}
	n.pose.Rotation = mgl32.QuatRotate(math.Pi/2, vec{0, 0, 1})
	g := gizmoFrame{viewport: image.Rect(0, 0, 700, 500), eye: vec{0, 0, 10}, focal: 500, inverse: mgl32.QuatIdent()}
	edit := &transformEdit{byID: map[uuid.UUID]int{n.id: 0}}
	want := vec{1, -2, 0}
	at := g.project(want)
	v, ok := e.nearestVertex(edit, true, g, g.viewport, at.Add(image.Pt(6, 2)))
	if !ok || v.object != n.id || v.index != 0 || v.position.Sub(want).Len() > .00001 || !v.current(e) {
		t.Fatalf("vertex %+v", v)
	}
	if _, ok := e.nearestVertex(edit, false, g, g.viewport, at); ok {
		t.Fatal("can snap to self or hidden object")
	}
	if _, ok := e.nearestVertex(edit, true, g, g.viewport, at.Add(image.Pt(0, cornerReach+1))); ok {
		t.Fatal("snap beyond reach")
	}
	dest := g.project(vec{3, -1, 0})
	if v, ok := e.nearestVertex(edit, false, g, g.viewport, dest); !ok || v.object != e.nodes[1].id {
		t.Fatal("missed second object")
	}
	e.view.meshes.loaded[n.mesh.Mesh].revision++
	if v.current(e) {
		t.Fatal("accepted changed geometry")
	}
}
