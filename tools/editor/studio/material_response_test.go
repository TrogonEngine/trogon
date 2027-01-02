package studio

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

func TestMaterialResponseEditor(t *testing.T) {
	e, _, reopen := logicStudio(t, false)
	ct, _ := e.store().Types().ByID(gfx.MeshInstanceComponentID)
	e.addPart(ct)
	base := e.current().mesh
	rev := e.scene.Document.Revision()
	e.editResponse()
	if e.sheet == nil || base == e.current().mesh {
		t.Fatal("no preview", e.status)
	}
	e.paint(testSize)
	s := e.sheet
	if s.scrub.Empty() {
		t.Fatal("missing preview slider")
	}
	s.stroke(s.scrub.Min, true)
	if base != e.current().mesh {
		t.Fatal("preview at zero")
	}
	e.closeSheet()
	if base != e.current().mesh || rev != e.scene.Document.Revision() {
		t.Fatal("preview mutated document")
	}
	e.editResponse()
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
	row("Input")
	row("Signal channel")
	if e.sheet.enter("33") == nil {
		t.Fatal("invalid channel accepted")
	}
	logicCheck(t, e.sheet.enter("17"))
	row("Target tint")
	logicCheck(t, e.sheet.enter("#00ff00"))
	row("Save response")
	get := func() *gameplay.MaterialResponse {
		obj, _ := e.store().Lookup(e.current().id)
		v, _ := e.store().Get(obj, gameplay.MaterialResponseComponentID).(*gameplay.MaterialResponse)
		return v
	}
	if v := get(); v == nil || v.Channel != 17 || v.Tint[1] != 1 {
		t.Fatal(v, e.status)
	}
	e.execute(platform.KeyZ, true)
	if get() != nil || e.current().mesh != base {
		t.Fatal("undo")
	}
	e.execute(platform.KeyY, true)
	reopen()
	if v := get(); v == nil || v.Channel != 17 || v.Tint[1] != 1 {
		t.Fatal(v, e.status)
	}
	e.execute(keyPlay, false)
	if e.play == nil {
		t.Fatal(e.status)
	}
	logicCheck(t, gameplay.TriggerSignal(e.store(), e.current().id, 17))
	e.advance(1)
	if e.current().mesh.Color != get().Tint {
		t.Fatal("play did not apply response", e.current().mesh, get())
	}
}
