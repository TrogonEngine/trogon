package studio

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/placement"
)

func TestPlacementFields(t *testing.T) {
	e := partStudio(t)
	_, err := placement.Create(e.root, "row", placement.Example)
	logicCheck(t, err)
	n := e.store().Len()
	logicCheck(t, e.previewPlacements("row"))
	waitPlacement(t, e)
	click := func(label string) {
		t.Helper()
		for _, r := range e.sheet.rows("") {
			if r.label == label {
				e.runRow(r)
				return
			}
		}
		t.Fatal("missing", label)
	}
	click("count")
	logicCheck(t, e.sheet.enter("2.5"))
	until(t, e, e.view.w.App(), "input error", func() bool { return e.sheet != nil && e.sheet.name == "placement-input" })
	if e.sheet.problem == "" {
		t.Fatal("fractional count")
	}
	logicCheck(t, e.sheet.enter("2"))
	waitPlacement(t, e)
	click("label")
	logicCheck(t, e.sheet.enter("Lamp"))
	waitPlacement(t, e)
	click("reverse")
	waitPlacement(t, e)
	rows := e.sheet.rows("")
	last := rows[len(rows)-1]
	if last.label != "Lamp 2" || !strings.Contains(last.note, "-2") || e.store().Len() != n {
		t.Fatal(last.label, last.note)
	}
	click("Reset inputs")
	waitPlacement(t, e)
	rows = e.sheet.rows("")
	if rows[len(rows)-1].label != "Marker 4" {
		t.Fatal("reset")
	}
	click("count")
	logicCheck(t, e.sheet.enter("3"))
	waitPlacement(t, e)
	e.sheet.foot[0].do()
	if e.store().Len() != n+3 {
		t.Fatal("apply", e.status)
	}
	logicCheck(t, e.scene.Document.Undo())
	if e.store().Len() != n {
		t.Fatal("undo")
	}
}
