package studio

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/editor/placement"
)

func TestPlacementFields(t *testing.T) {
	e := partStudio(t)
	_, err := placement.Create(e.root, "row", placement.Example)
	logicCheck(t, err)
	n := e.store().Len()
	logicCheck(t, e.previewPlacements("row"))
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
	if e.sheet.enter("2.5") == nil {
		t.Fatal("fractional count")
	}
	logicCheck(t, e.sheet.enter("2"))
	click("label")
	logicCheck(t, e.sheet.enter("Lamp"))
	click("reverse")
	rows := e.sheet.rows("")
	last := rows[len(rows)-1]
	if last.label != "Lamp 2" || !strings.Contains(last.note, "-2") || e.store().Len() != n {
		t.Fatal(last.label, last.note)
	}
	click("Reset inputs")
	rows = e.sheet.rows("")
	if rows[len(rows)-1].label != "Marker 4" {
		t.Fatal("reset")
	}
	click("count")
	logicCheck(t, e.sheet.enter("3"))
	e.sheet.foot[0].do()
	if e.store().Len() != n+3 {
		t.Fatal("apply", e.status)
	}
	logicCheck(t, e.scene.Document.Undo())
	if e.store().Len() != n {
		t.Fatal("undo")
	}
}
