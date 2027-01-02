package studio

import (
	"crypto/sha256"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestClipPicker(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	s := a.s
	c := &s.char
	play := func() [32]byte {
		a.key(keyPlay, false, 1)
		if c.aud == nil {
			t.Fatal("audition", s.status)
		}
		s.advance(24)
		s.paint(a.size)
		hash := sha256.Sum256(c.mesh.img.Pix)
		a.key(keyPlay, false, 1)
		return hash
	}
	normal := play()
	a.key(platform.KeyI, false, 1)
	if c.clips == nil || len(c.clips.items) != 3 {
		t.Fatal("no imported gestures", s.status)
	}
	preview := play()
	if preview == normal || c.ed.Dirty() {
		t.Fatal("preview failed to isolate clip")
	}
	a.key(platform.KeyEscape, false, 1)
	if c.clips != nil || play() != normal {
		t.Fatal("cancel")
	}
	a.key(platform.KeyI, false, 1)
	a.key(platform.KeyDown, false, 1)
	if c.clips.current().Name != "Little hop" {
		t.Fatal(c.clips.current())
	}
	a.key(platform.KeyUp, false, 1)
	a.key(platform.KeyEnter, false, 1)
	if c.clips != nil || !c.ed.Dirty() || play() != preview {
		t.Fatal("apply", s.status)
	}
	a.key(platform.KeyZ, true, 1)
	if c.ed.Dirty() || play() != normal {
		t.Fatal("undo")
	}
	a.key(platform.KeyY, true, 1)
	if play() != preview {
		t.Fatal("redo")
	}
	for _, b := range s.buttons {
		if b.field == "clip/remove" {
			s.hit(center(b.bounds), a.size, false)
			if c.ed.Preset().Lines[0].Clip != nil {
				t.Fatal("remove")
			}
			return
		}
	}
	t.Fatal("missing remove action")
}
