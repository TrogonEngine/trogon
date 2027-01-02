package window

import (
	"slices"
	"testing"
	"time"

	"github.com/gogpu/gpucontext"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestTouchEvents(t *testing.T) {
	var log []core.InputEvent
	in := &core.Input{}
	f := touches{push: func(ev core.InputEvent) {
		if !in.Push(ev) {
			t.Errorf("core refuses %+v", ev)
		}
		log = append(log, ev)
	}}
	send := func(kind gpucontext.PointerEventType, id int, x, y float64) {
		f.event(gpucontext.PointerEvent{Type: kind, PointerID: id, X: x, Y: y, PointerType: gpucontext.PointerTypeTouch}, 2, 800, 400)
	}
	count := func(d core.InputDevice, k core.InputKind) (n int) {
		for _, ev := range log {
			if ev.Device == d && ev.Kind == k {
				n++
			}
		}
		return n
	}
	send(gpucontext.PointerDown, 71, 10, 20)
	send(gpucontext.PointerDown, 90, 100, 20)
	send(gpucontext.PointerMove, 71, 15, 20)
	send(gpucontext.PointerMove, 33, 1, 1) // was never down
	send(gpucontext.PointerUp, 71, 15, 20)
	send(gpucontext.PointerDown, 72, 5, 5)
	send(gpucontext.PointerCancel, 90, 0, 0)
	if count(core.DeviceMouse, core.InputPress) != 2 || count(core.DeviceMouse, core.InputRelease) != 1 {
		t.Errorf("only the first finger may be the mouse: %+v", log)
	}
	if n := count(core.DeviceTouch, core.InputPress); n != 3 || count(core.DeviceTouch, core.InputTouchCancel) != 1 {
		t.Errorf("%d presses: %+v", n, log)
	}
	i := slices.IndexFunc(log, func(ev core.InputEvent) bool { return ev.Kind == core.InputTouch })
	if ev := log[i]; ev.Code != 0 || ev.X != 30 || ev.Y != 40 {
		t.Errorf("the move is %+v, not in physical pixels", ev)
	}
	if last := log[len(log)-2]; last.Kind != core.InputPress || last.Code != 0 {
		t.Errorf("a new finger is %+v, and not number 0 again", last)
	}

	log = nil
	f.release()
	f.noMouse = true
	send(gpucontext.PointerDown, 5, 1, 1)
	if count(core.DeviceMouse, core.InputPress) != 0 {
		t.Error("NoTouchMouse still presses the mouse")
	}
}

// events is a window whose focus and fingers a test moves.
type events struct {
	gpucontext.NullEventSource
	focus   func(bool)
	pointer func(gpucontext.PointerEvent)
}

func (e *events) OnFocus(fn func(bool))                      { e.focus = fn }
func (e *events) OnPointer(fn func(gpucontext.PointerEvent)) { e.pointer = fn }

// The touch that brings the window to the front can come before the focus. The
// game must still hear when that finger goes.
func TestTouchBeforeFocus(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Shutdown() }()
	w := &events{}
	NewPlugin(Config{}).bindEvents(w, app.Input())
	touch := func(kind gpucontext.PointerEventType, id int) {
		w.pointer(gpucontext.PointerEvent{Type: kind, PointerID: id, X: 10, Y: 20, PointerType: gpucontext.PointerTypeTouch})
	}
	check := func(when string, want bool) {
		t.Helper()
		if err := app.FrameUpdate(20 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		s := app.Input().Snapshot()
		if finger, mouse := s.Down(core.DeviceTouch, 0), s.Down(core.DeviceMouse, platform.MouseLeft); finger != want || mouse != want {
			t.Fatalf("%s: finger down %v, mouse down %v, want %v", when, finger, mouse, want)
		}
	}
	w.focus(false)
	touch(gpucontext.PointerDown, 71)
	w.focus(true)
	check("touched", true)
	touch(gpucontext.PointerUp, 71)
	check("lifted", false)

	touch(gpucontext.PointerDown, 72)
	check("touched again", true)
	w.focus(false)
	check("without the focus", false)
	w.focus(true)
	touch(gpucontext.PointerUp, 72)
	touch(gpucontext.PointerDown, 73)
	check("another finger", true)
}

// A touch that the system takes away must not click what is under the finger.
func TestCancelledTouchDoesNotClick(t *testing.T) {
	var log []core.InputEvent
	f := touches{push: func(ev core.InputEvent) { log = append(log, ev) }}
	for _, kind := range []gpucontext.PointerEventType{gpucontext.PointerDown, gpucontext.PointerCancel} {
		f.event(gpucontext.PointerEvent{Type: kind, PointerID: 3, X: 30, Y: 20, PointerType: gpucontext.PointerTypeTouch}, 2, 800, 400)
	}
	up := slices.IndexFunc(log, func(ev core.InputEvent) bool { return ev.Kind == core.InputRelease && ev.Device == core.DeviceMouse })
	if up < 1 {
		t.Fatalf("the mouse button stays down: %+v", log)
	}
	if at := log[up-1]; at.Kind != core.InputPointer || at.X != 60 || at.Y >= 0 {
		t.Errorf("the button comes up at %+v, inside the window", at)
	}
	if last := log[len(log)-1]; last.Kind != core.InputTouchCancel || last.X != 60 || last.Y != 40 {
		t.Errorf("the finger ends with %+v", last)
	}
}

// testPad has a stick on the left of the window and a button on the right.
type testPad struct {
	stick   int // the finger on it, or -1
	push    float32
	buttons uint32
	held    [core.MaxTouches]bool
}

func (p *testPad) Down(finger int, x, y, w, h float32) bool {
	switch {
	case x < w/4:
		p.stick = finger
	case x > w*3/4:
		p.buttons = 1 << platform.PadSouth
	default:
		return false
	}
	p.held[finger] = true
	return true
}

func (p *testPad) Move(finger int, x, y float32) bool {
	if finger == p.stick {
		p.push = 1
	}
	return p.held[finger]
}

func (p *testPad) Up(finger int) bool {
	had := p.held[finger]
	p.held[finger] = false
	return had
}

// State gives a button once, as after a tap between two frames.
func (p *testPad) State() (uint32, [4]float32) {
	b := p.buttons
	p.buttons = 0
	return b, [4]float32{p.push}
}

func (p *testPad) Release() { *p = testPad{stick: -1} }

// Fingers on the screen's controller reach the game as a controller only.
func TestTouchPad(t *testing.T) {
	b := newPadBench(t)
	pad := &testPad{stick: -1}
	touched := 0
	f := touches{pad: pad, push: func(core.InputEvent) { touched++ }}
	send := func(kind gpucontext.PointerEventType, id int, x, y float64) {
		f.event(gpucontext.PointerEvent{Type: kind, PointerID: id, X: x, Y: y, PointerType: gpucontext.PointerTypeTouch}, 1, 800, 400)
	}
	frame := func(want ...string) {
		t.Helper()
		b.log = nil
		b.show(pad)
		b.flush()
		for _, w := range want {
			if !slices.Contains(b.log, w) {
				t.Errorf("the controller sent %q, without %q", b.log, w)
			}
		}
		if len(want) == 0 && len(b.log) != 0 {
			t.Errorf("the controller sent %q", b.log)
		}
	}
	frame()
	send(gpucontext.PointerDown, 1, 700, 350) // the bottom button, and up at once
	send(gpucontext.PointerUp, 1, 700, 350)
	frame("1+0")
	frame("1-0")
	send(gpucontext.PointerDown, 2, 110, 290)
	send(gpucontext.PointerMove, 2, 170, 290)
	frame("1+23") // the left stick pushed right
	f.release()   // the focus went away
	frame("1-23")
	if touched != 0 {
		t.Errorf("%d events of the touch screen too", touched)
	}
	send(gpucontext.PointerDown, 3, 400, 50)
	if touched == 0 {
		t.Error("a finger beside the controls does nothing")
	}
}
