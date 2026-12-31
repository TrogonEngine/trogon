package studio

import "testing"

func TestEntityClipVariations(t *testing.T) {
	e := partStudio(t)
	selectObjects(t, e, 1)
	d, err := e.newEntityClip()
	logicCheck(t, err)
	d.seek(30)
	logicCheck(t, d.setKey([]byte("[3,0,0]"), false))
	clipChoice(t, e, "Keep variation")
	logicCheck(t, e.sheet.enter("high"))
	if d.keepVariation("high") == nil {
		t.Fatal("overwrote variation")
	}
	logicCheck(t, d.setKey([]byte("[7,0,0]"), false))
	d.chooseField()
	clipChoice(t, e, "gfx.light.intensity")
	clipChoice(t, e, "Next track")
	e.paint(testSize)
	clipChoice(t, e, "Restore this track")
	if len(d.clip.Tracks) != 2 || d.transform(30).Position[0] != 3 {
		t.Fatal("restore one", d.clip)
	}
	d.restore(false)
	if d.transform(30).Position[0] != 7 {
		t.Fatal("undo")
	}
	clipChoice(t, e, "Restore entire variation")
	if len(d.clip.Tracks) != 1 || d.transform(30).Position[0] != 3 {
		t.Fatal("restore all")
	}
	d.restore(false)
	if len(d.clip.Tracks) != 2 {
		t.Fatal("undo variation")
	}
	clipChoice(t, e, "Discard variation")
	if len(d.variations) != 0 || d.comparing != nil {
		t.Fatal("discard")
	}
}
