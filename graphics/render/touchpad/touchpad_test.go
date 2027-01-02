package touchpad

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

const w, h = 800, 400

func TestSticksAndButtons(t *testing.T) {
	p := New(Default())
	if p.Down(9, 400, 60, w, h) {
		t.Fatal("a finger in the middle of the screen is on the pad")
	}
	if !p.Down(0, 120, 300, w, h) || !p.Down(1, 700, 350, w, h) {
		t.Fatal("the stick or the button was missed")
	}
	if b, axes := p.State(); b != 1<<platform.PadSouth || axes != [4]float32{} {
		t.Errorf("the state is %b, %v", b, axes)
	}
	p.Move(0, 150, 300) // half of its 60
	if _, axes := p.State(); axes != [4]float32{.5} {
		t.Errorf("half a push right is %v", axes)
	}
	p.Move(0, 120, -500)
	if _, axes := p.State(); axes != [4]float32{0, -1} {
		t.Errorf("a push past the edge is %v", axes)
	}
	if !p.Up(1) || p.Up(1) || p.Move(1, 0, 0) {
		t.Error("the button did not end with its finger")
	}
	p.SetVisible(false)
	if b, axes := p.State(); b != 0 || axes != [4]float32{} || p.Down(2, 700, 350, w, h) || p.Image(w, h, 1) != nil {
		t.Error("a hidden pad still acts")
	}
}

// A tap between two frames is not lost.
func TestShortTap(t *testing.T) {
	p := New(Default())
	p.Down(0, 700, 350, w, h)
	p.Up(0)
	if b, _ := p.State(); b == 0 {
		t.Error("the tap was lost")
	}
	if b, _ := p.State(); b != 0 {
		t.Error("the tap stays")
	}
}

func TestImage(t *testing.T) {
	p := New(Default())
	img := p.Image(2*w, 2*h, 2)
	at := img.RGBAAt(2*700, 2*350) // the bottom button
	if at.G <= at.R || at.A == 0 || img.RGBAAt(w, 60).A != 0 {
		t.Errorf("the button is %v and the empty middle %v", at, img.RGBAAt(w, 60))
	}
	if at.R > at.A || at.G > at.A || at.B > at.A {
		t.Errorf("%v is not premultiplied", at)
	}
	if p.Image(2*w, 2*h, 2) != img {
		t.Error("the same pad was drawn again")
	}
	p.Down(0, 700, 350, w, h)
	if next := p.Image(2*w, 2*h, 2); next == img || next.RGBAAt(2*700, 2*350).A <= at.A {
		t.Error("a pressed button looks the same")
	}
}
