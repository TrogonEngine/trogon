package studio

import (
	"bytes"
	"image"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func TestEntityClipHandles(t *testing.T) {
	e := partStudio(t)
	selectObjects(t, e, 3)
	e.view.focus = e.current().pose.Position
	e.size = testSize
	old, err := e.scene.Document.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.newEntityClip()
	if err != nil {
		t.Fatal(err)
	}
	d.seek(60)
	if err := d.setKey([]byte("[2,1,0]"), false); err != nil {
		t.Fatal(err)
	}
	d.seek(30)
	if e.current().local != (vec{0, 1, 0}) {
		t.Fatal("intermediate pose", e.current().local)
	}
	e.paint(testSize)
	if d.s.canvas.Empty() || d.s.scrub.Empty() {
		t.Fatal("missing path or timeline")
	}
	pos := d.projection(e.viewRect(testSize)).project(d.pose(0).Position)
	if !pos.In(d.s.canvas) {
		t.Fatal(pos, d.s.canvas)
	}
	d.s.stroke(pos, true)
	d.s.stroke(pos.Add(image.Pt(15, 12)), false)
	d.s.stroke(pos.Add(image.Pt(29, 20)), false)
	moved := e.current().local
	if d.frame != 0 || moved == (vec{-2, 1, 0}) {
		t.Fatal("handle did not move", moved, d.frame, d.s.problem)
	}
	d.restore(false)
	if e.current().local != (vec{-2, 1, 0}) || len(d.track().Keys) != 2 {
		t.Fatal("drag should be one undo")
	}
	d.restore(true)
	if e.current().local != moved {
		t.Fatal("redo")
	}
	d.restore(false)
	if next, err := e.scene.Document.Snapshot(); err != nil || !bytes.Equal(next, old) {
		t.Fatal("preview changed scene", err)
	}
	d.toggle()
	if !d.advance(d.start.Add(time.Second)) || d.frame != 30 {
		t.Fatal("clock")
	}
	d.save()
	if e.sheet.name != "save-clip" {
		t.Fatal(e.sheet.name)
	}
	if err := e.sheet.enter("travel"); err != nil || e.sheet != nil {
		t.Fatal("save", err)
	}
	selectObjects(t, e, 2)
	d, err = e.newEntityClip()
	if err != nil {
		t.Fatal(err)
	}
	if err := d.load("travel"); err != nil {
		t.Fatal(err)
	}
	d.seek(30)
	if err := d.apply(); err != nil {
		t.Fatal(err)
	}
	e.closeSheet()
	ent, _ := e.store().Lookup(worldtest.ID(2))
	if got := e.store().Get(ent, world.TransformComponentID).(*world.Transform).Position; got != (vec{0, 1, 0}) {
		t.Fatal("retarget", got)
	}
	if err := e.scene.Document.Undo(); err != nil {
		t.Fatal(err)
	}
	if next, err := e.scene.Document.Snapshot(); err != nil || !bytes.Equal(next, old) {
		t.Fatal("undo frame", err)
	}
}

func TestEntityClipFieldPicker(t *testing.T) {
	e := partStudio(t)
	selectObjects(t, e, 1)
	d, err := e.newEntityClip()
	if err != nil {
		t.Fatal(err)
	}
	d.chooseField()
	rows := e.sheet.rows("gfx.light.intensity")
	if len(rows) != 1 {
		t.Fatal("missing light", rows)
	}
	e.runRow(rows[0])
	if d.track().Field != "intensity" || e.sheet != d.s {
		t.Fatal("pick", d.clip)
	}
	d.seek(10)
	if err := d.setKey([]byte("-8"), false); err == nil || len(d.track().Keys) != 1 {
		t.Fatal("invalid field kept")
	}
	if err := d.setKey([]byte("12"), false); err != nil {
		t.Fatal(err)
	}
	d.seek(5)
	if got := d.fields(5)[d.active].Value.Float32(); got != 10 {
		t.Fatal("midpoint", got)
	}
	if err := d.apply(); err != nil {
		t.Fatal(err)
	}
	e.closeSheet()
	if e.current().light.Intensity != 10 {
		t.Fatal(e.current().light)
	}
}
