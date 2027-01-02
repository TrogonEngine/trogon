package studio

import "testing"

func TestEntityClipCurve(t *testing.T) {
	e := partStudio(t)
	selectObjects(t, e, 3)
	d, err := e.newEntityClip()
	logicCheck(t, err)
	d.seek(60)
	logicCheck(t, d.setKey([]byte("[2,1,0]"), false))
	d.seek(0)
	clipChoice(t, e, "Edit easing curve")
	e.paint(testSize)
	if e.sheet.canvas.Empty() {
		t.Fatal("no graph")
	}
	r := e.sheet.canvas.Inset(12)
	e.sheet.stroke(r.Min, true)
	e.sheet.stroke(r.Max, false)
	e.leaveSheet()
	if d.track().Keys[0].Curve != nil {
		t.Fatal("cancel")
	}
	clipChoice(t, e, "Edit easing curve")
	e.paint(testSize)
	clipChoice(t, e, "Ease in")
	e.sheet.stroke(r.Max, true)
	e.sheet.foot[0].do()
	if d.transform(30).Position[0] >= 0 {
		t.Fatal("no easing")
	}
	d.restore(false)
	if d.transform(30).Position[0] != 0 {
		t.Fatal("undo")
	}
	d.restore(true)
	logicCheck(t, d.setKey([]byte("[-3,1,0]"), false))
	if d.track().Keys[0].Curve == nil {
		t.Fatal("lost curve after changing value")
	}
}
