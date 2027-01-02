package offscreen_test

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// A tooltip in a window follows the pointer and the focus, stands beside its
// trigger wherever that is, and is never in the way.
func TestTooltip(t *testing.T) {
	now := time.Now()
	clicked := 0
	save := button.New(button.Text("Save"), button.OnClick(func() { clicked++ }))
	other := button.New(button.Text("Other"))
	tip := popover.NewTooltip(popover.TriggerWidget(save), popover.TooltipText("Saves it"), popover.Delay(500*time.Millisecond))
	w := offscreen.NewWindow(primitives.VBox(primitives.Box().Height(100), tip, other), app.WithClock(func() time.Time { return now }))
	defer w.Close()
	w.Resize(300, 300, 1)
	w.Draw()
	pass := func(d time.Duration) {
		w.Draw()
		now = now.Add(d)
		w.RequestRedraw()
		w.Draw()
	}
	mouse := func(kind event.MouseEventType, p geometry.Point) {
		b, s := event.ButtonNone, event.ButtonState(0)
		if kind != event.MouseMove {
			b = event.ButtonLeft
		}
		if kind == event.MousePress {
			s = event.ButtonStateLeft
		}
		w.HandleEvent(event.NewMouseEvent(kind, b, s, p, p, 0))
	}
	at, below := save.ScreenBounds().Center(), other.ScreenBounds().Center()
	open := func(want bool, when string) {
		t.Helper()
		if tip.IsOpen() != want || w.App.Window().HasOverlays() != want {
			t.Errorf("%s: open is %v, want %v", when, tip.IsOpen(), want)
		}
	}

	mouse(event.MouseMove, at)
	pass(300 * time.Millisecond)
	open(false, "after a short rest")
	pass(300 * time.Millisecond)
	open(true, "after a rest")
	if b := w.App.Window().OverlayContentWidgets()[0].(interface{ Bounds() geometry.Rect }).Bounds(); b.Min.Y < save.ScreenBounds().Max.Y || b.Min.Y > save.ScreenBounds().Max.Y+20 {
		t.Errorf("it is at %v, not below %v", b, save.ScreenBounds())
	}
	mouse(event.MouseMove, at.Add(geometry.Pt(2, 0)))
	open(true, "after a move inside")
	mouse(event.MousePress, at)
	open(false, "after a press")
	mouse(event.MouseRelease, at)
	if clicked != 1 {
		t.Errorf("the button got %d clicks through the tooltip", clicked)
	}
	pass(time.Second)
	open(false, "after a click")

	mouse(event.MouseMove, below)
	mouse(event.MouseMove, at)
	pass(time.Second)
	open(true, "after a new visit")
	mouse(event.MouseMove, below)
	open(false, "after leaving")
	if w.App.Window().HoveredWidget() != widget.Widget(other) {
		t.Error("the next button is not hovered")
	}

	w.App.Window().Context().RequestFocus(other)
	pass(time.Second)
	w.App.Window().Context().RequestFocus(save)
	pass(0)
	pass(time.Second)
	open(true, "with the focus")
	w.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeySpace, ' ', 0))
	w.HandleEvent(event.NewKeyEvent(event.KeyRelease, event.KeySpace, ' ', 0))
	open(false, "after a key")
	if clicked != 2 {
		t.Errorf("the key has not reached the button: %d", clicked)
	}
}
