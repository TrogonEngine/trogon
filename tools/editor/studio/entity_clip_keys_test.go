package studio

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestEntityClipClipboard(t *testing.T) {
	e := partStudio(t)
	selectObjects(t, e, 3)
	d, err := e.newEntityClip()
	logicCheck(t, err)
	clipChoice(t, e, "Easing")
	d.seek(30)
	logicCheck(t, d.setKey([]byte("[2,1,0]"), false))
	clipChoice(t, e, "Copy track keys")
	e.closeSheet()
	selectObjects(t, e, 1)
	d, err = e.newEntityClip()
	logicCheck(t, err)
	d.clip.FPS = 60
	d.seek(5)
	logicCheck(t, d.setKey([]byte("[1,0,0]"), false))
	d.seek(3)
	if !d.s.key(platform.KeyV, true) {
		t.Fatal("paste shortcut")
	}
	k := d.track().Keys
	if len(k) != 4 || k[1].Frame != 3 || k[1].Ease != "smooth" || k[2].Frame != 5 || k[3].Frame != 63 || d.clip.Frames != 64 {
		t.Fatal(k, d.clip.Frames, d.s.problem)
	}
	d.restore(false)
	if len(d.track().Keys) != 2 || d.clip.Frames != 61 {
		t.Fatal("paste undo")
	}
	d.chooseField()
	clipChoice(t, e, "gfx.light.intensity")
	if d.pasteKeys() == nil || len(d.track().Keys) != 1 || d.clip.Frames != 61 {
		t.Fatal("pasted vector into a scalar")
	}
	d.s.key(platform.KeyC, true)
	d.seek(6)
	logicCheck(t, d.pasteKeys())
	if len(d.track().Keys) != 2 {
		t.Fatal("copy one key")
	}
}
