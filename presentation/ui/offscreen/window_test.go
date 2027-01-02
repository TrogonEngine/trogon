package offscreen_test

import (
	"bytes"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestWindow(t *testing.T) {
	text, clicks := state.NewSignal("Go"), 0
	w := offscreen.NewWindow(primitives.Stack(
		primitives.Sized(primitives.Box().Background(widget.ColorRed), primitives.Fixed(20), primitives.Fixed(10)),
		button.New(button.TextReadonlySignal(text), button.OnClick(func() { clicks++ })),
	))
	defer w.Close()
	w.Resize(200, 100, 1.5)
	img, changed := w.Draw()
	if !changed || img.Rect.Max != image.Pt(300, 150) {
		t.Fatalf("drew %v, %v", changed, img.Rect)
	}
	if c := img.RGBAAt(299, 149); c != (color.RGBA{}) {
		t.Errorf("the background is %v", c)
	}
	for range 5 { // what a first frame starts, such as a pump, comes to rest
		w.Draw()
	}
	if _, changed := w.Draw(); changed {
		t.Error("it draws although nothing has changed")
	}
	text.Set("Stop")
	if again, changed := w.Draw(); !changed || again != img {
		t.Error("a changed value is not drawn into the same image")
	}
	// Nothing of the last frame is left behind.
	text.Set("Go")
	again, _ := w.Draw()
	fresh := offscreen.NewWindow(primitives.Stack(
		primitives.Sized(primitives.Box().Background(widget.ColorRed), primitives.Fixed(20), primitives.Fixed(10)),
		button.New(button.Text("Go")),
	))
	defer fresh.Close()
	fresh.Resize(200, 100, 1.5)
	if want, _ := fresh.Draw(); !bytes.Equal(again.Pix, want.Pix) {
		t.Error("a second frame differs from a first one")
	}
	p := geometry.Pt(10, 10)
	w.HandleEvent(event.NewMouseEvent(event.MousePress, event.ButtonLeft, event.ButtonStateLeft, p, p, 0))
	w.HandleEvent(event.NewMouseEvent(event.MouseRelease, event.ButtonLeft, 0, p, p, 0))
	if clicks != 1 {
		t.Errorf("%d clicks", clicks)
	}
	w.Resize(0, -1, 0)
	if img, _ := w.Draw(); img.Rect.Max != image.Pt(1, 1) {
		t.Errorf("the smallest window is %v", img.Rect)
	}
}

// One draw shows a changed signal, also one that changes the layout, and no
// timer asks for more.
func TestWindowDrawsChangeOnce(t *testing.T) {
	text := state.NewSignal("Go")
	w := offscreen.NewWindow(primitives.VBox(primitives.Text("").ContentSignal(text), primitives.Text("below")))
	defer w.Close()
	for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		w.Draw()
	}
	for _, s := range []string{"Stop", "Two\nlines", ""} {
		text.Set(s)
		if _, changed := w.Draw(); !changed {
			t.Fatalf("%q is not drawn", s)
		}
		time.Sleep(100 * time.Millisecond)
		if w.Changed() {
			t.Errorf("%q needs more than one frame", s)
		}
	}
}

// Every change of an open menu shows, not only the first one.
func TestWindow_OverlayChanges(t *testing.T) {
	dd := dropdown.New(dropdown.Items("a", "b", "c", "d"))
	w := offscreen.NewWindow(primitives.VBox(dd).CrossAlign(primitives.CrossAxisStart))
	defer w.Close()
	w.Resize(300, 300, 1)
	w.Draw()
	dd.Open(w.App.Window().Context())
	w.Draw()
	for i := range 4 {
		at := geometry.Pt(50, 50+float32(i)*40+20)
		w.App.Window().HandleEvent(event.NewMouseEvent(event.MouseMove, event.ButtonNone, 0, at, at, 0))
		if !w.Changed() {
			t.Errorf("item %d is not highlighted", i)
		}
		w.Draw()
	}
}
