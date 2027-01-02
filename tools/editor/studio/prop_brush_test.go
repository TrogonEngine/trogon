package studio

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestBrushUndo(t *testing.T) {
	e, _ := fieldStudio(t)
	n := e.current()
	count := len(e.nodes)
	e.hit(fieldPoint(t, e, "component/brush"), testSize, false)
	if e.propBrush != n.id {
		t.Fatal("brush inactive")
	}
	for i := range len(brushModes) {
		e.paint(testSize)
		e.hit(fieldPoint(t, e, "component/brush-mode"), testSize, false)
		if e.brushMode != (i+1)%len(brushModes) {
			t.Fatal("brush mode not applied")
		}
	}
	view := e.viewRect(testSize)
	e.hit(view.Min.Add(view.Max).Div(2), testSize, false)
	if len(e.nodes) != count+6 || e.current().id != n.id {
		t.Fatalf("got %d nodes after %d: %s", len(e.nodes), count, e.status)
	}
	e.execute(platform.KeyZ, true)
	if len(e.nodes) != count {
		t.Fatal("undo", len(e.nodes))
	}
}
