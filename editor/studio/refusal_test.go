package studio

import (
	"errors"
	"image"
	"testing"
	"time"
)

func TestRefusalNearThePointer(t *testing.T) {
	s := hierarchyStudio(t)
	s.mouse = image.Pt(1270, 790) // in the corner: it has to stay inside
	s.fail(errors.New("a save in the background failed"))
	if s.refusal.text != "" {
		t.Fatal("nobody pressed anything")
	}
	s.act()
	s.fail(errors.New("nothing to undo    /    make a change first"))
	if s.refusal.text != "Nothing to undo: make a change first" && s.refusal.text != "Nothing to undo: make a change first." {
		t.Fatalf("%q", s.refusal.text)
	}
	s.paint(testSize)
	s.stepRefusal(time.Now().Add(refusalTime / 2))
	if s.refusal.text == "" {
		t.Fatal("gone too soon")
	}
	s.stepRefusal(time.Now().Add(refusalTime + time.Second))
	if s.refusal.text != "" || s.painted != (image.Point{}) {
		t.Fatal("still there")
	}
	s.fail(errors.New("again"))
	s.hit(image.Pt(600, 500), testSize, false)
	if s.refusal.text != "" {
		t.Fatal("the next press takes it away")
	}
}
