package studio

import (
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"testing"
)

func TestGeometryPanel(t *testing.T) {
	e := partStudio(t)
	e.sceneRenderer = scenerender.NewPlugin(scenerender.Config{})
	e.geometryPanel()
	e.sheet.note = "old geometry stats"
	e.sheet.rows("")
	if e.sheet.note == "old geometry stats" {
		t.Fatal("empty scene retained previous geometry stats")
	}
	row := func(label string) {
		t.Helper()
		for _, r := range e.sheet.rows("") {
			if r.label == label {
				r.do()
				return
			}
		}
		t.Fatal(label)
	}
	row("Freeze detail")
	if !e.geometryView.Debug.Freeze {
		t.Fatal("freeze")
	}
	row("Compare original")
	if !e.geometryView.Original || e.geometryView.Debug.Freeze {
		t.Fatal("compare")
	}
	row("Folder rule")
	if e.sheet.enter("../assets") == nil {
		t.Fatal("unsafe path")
	}
	logicCheck(t, e.sheet.enter("props"))
	row("Pixel error")
	if e.sheet.enter("NaN") == nil {
		t.Fatal("invalid error")
	}
	logicCheck(t, e.sheet.enter("0.5"))
	row("Save rule")
	f, err := project.ReadSettings(e.root)
	logicCheck(t, err)
	if len(f.Values.Geometry) != 1 || f.Values.Geometry[0].PixelError != .5 {
		t.Fatal("save", e.sheet.problem)
	}
	row("assets/props")
	row("Remove rule")
	if len(e.shared.Values.Geometry) != 0 {
		t.Fatal("remove")
	}
}
