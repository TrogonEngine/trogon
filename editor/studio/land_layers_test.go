package studio

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/editor/document"
	"github.com/trogonengine/trogon/editor/project"
	"github.com/trogonengine/trogon/worlds/terrain"
)

func TestLandscapeEdit(t *testing.T) {
	e, a := terrainStudio(t)
	addObject(t, e, "Terrain")
	id := e.current().id
	before := docBytes(t, e)
	m, _ := e.view.terrain()
	y, _ := m.Height(0, 0)
	d, err := e.newLandscapeEdit()
	logicCheck(t, err)
	e.showSheet(&sheet{name: "preview", leavePreview: d.revert})
	road := terrain.Layer{Mode: "road", Radius: 3, Points: []terrain.ControlPoint{{X: -5, HeightCM: 325}, {X: 5, HeightCM: 325}}}
	logicCheck(t, d.change([]terrain.Layer{road}))
	if got, _ := m.Height(0, 0); got != 3.25 || !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("preview leaked or incorrect", got)
	}
	logicCheck(t, d.restore(false))
	if got, _ := m.Height(0, 0); got != y {
		t.Fatal("draft undo", got)
	}
	logicCheck(t, d.restore(true))
	logicCheck(t, d.apply())
	if got, _ := m.Height(0, 0); got != 3.25 {
		t.Fatal("apply", got)
	}
	e.execute(platform.KeyZ, true)
	if !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("scene undo")
	}
	if d.apply() == nil {
		t.Fatal("accepted stale draft")
	}
	e.execute(platform.KeyY, true)
	e.execute(platform.KeyS, true)
	logicCheck(t, e.scene.Document.Close())
	scene, err := project.Open(a, e.root, e.path, document.Recovery{})
	logicCheck(t, err)
	defer scene.Document.Close()
	e.scene = scene
	e.refresh(id)
	e.redraw()
	if got, _ := m.Height(0, 0); got != 3.25 {
		t.Fatal("reopened", got)
	}
	d, err = e.newLandscapeEdit()
	logicCheck(t, err)
	e.showSheet(&sheet{name: "preview", leavePreview: d.revert})
	logicCheck(t, d.change(nil))
	e.leaveSheet()
	if got, _ := m.Height(0, 0); got != 3.25 {
		t.Fatal("cancel", got)
	}
}
