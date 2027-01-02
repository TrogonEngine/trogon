package window

import (
	"runtime"
	"sync"
	"time"

	"github.com/gogpu/gpucontext"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// bindInput pushes gogpu's keyboard, mouse, scroll and focus events into
// the App's input queue, which the App drains once per tick (§3). gogpu
// calls these on the main thread; [core.Input.Push] may be called from
// any goroutine.
//
// Keys are physical positions: gogpu maps them from scan codes, and
// hidKey maps gogpu's codes to the HID usage IDs of [platform.Key].
// Pointer positions are converted from gogpu's logical units to physical
// pixels. Relative motion is the difference of two positions, which stops
// at the window's edge; while the pointer is locked
// ([Plugin.SetPointerLocked]) it is the platform's relative motion
// instead (see lockedMotion). Both carry the OS's pointer acceleration:
// gogpu does not read raw motion yet (§15.14).
//
// gogpu keeps one callback per event, so the plugin owns these slots; a
// UI library that needs the same events gets them from core.Input.
func (p *Plugin) bindInput(in *core.Input) *windowInput {
	return p.bindEvents(p.gp.EventSource(), in)
}

func (p *Plugin) bindEvents(es gpucontext.EventSource, in *core.Input) *windowInput {
	w := &windowInput{in: in}
	push := w.push
	p.touch = touches{pad: p.cfg.TouchPad, noMouse: p.cfg.NoTouchMouse, push: push}
	es.OnResize(func(int, int) { p.eventThread() })
	key := func(kind core.InputKind) func(gpucontext.KeyEvent) {
		return func(ev gpucontext.KeyEvent) {
			p.eventThread()
			if code, ok := hidKey(ev.Key); ok {
				push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: code})
			} else {
				p.count(func(s *Stats) { s.UnknownKeys++ })
			}
		}
	}
	es.OnKeyPress(key(core.InputPress))
	es.OnKeyRelease(key(core.InputRelease))

	if p.cfg.TextInput {
		es.OnTextInput(func(s string) {
			for _, r := range s {
				push(core.InputEvent{Kind: core.InputText, Device: core.DeviceKeyboard, X: float32(r)})
			}
		})
		bindIME(es, func(ev core.InputEvent) { p.eventThread(); push(ev) })
	}
	var tracker pointerTracker
	pointer := func(x, y float64) {
		p.eventThread()
		scale := p.gp.ScaleFactor()
		px, py := float32(x*scale), float32(y*scale)
		if dx, dy := tracker.motion(float32(x), float32(y), float32(scale), p.pointerMode.Load()); dx != 0 || dy != 0 {
			push(core.InputEvent{Kind: core.InputMotion, Device: core.DeviceMouse, X: dx, Y: dy})
		}
		push(core.InputEvent{Kind: core.InputPointer, Device: core.DeviceMouse, X: px, Y: py})
	}
	es.OnMouseMove(pointer)
	if pes, ok := es.(gpucontext.PointerEventSource); ok {
		pes.OnPointer(func(ev gpucontext.PointerEvent) {
			if ev.PointerType != gpucontext.PointerTypeMouse {
				p.eventThread()
				w, h := p.gp.Size()
				if ev.PointerType == gpucontext.PointerTypePen {
					p.pen.push(ev)
				}
				p.touch.event(ev, p.gp.ScaleFactor(), float32(w), float32(h))
				return
			}
			if ev.Type == gpucontext.PointerMove && p.pointerMode.Load() == cursorLocked {
				if dx, dy := lockedMotion(ev); dx != 0 || dy != 0 {
					push(core.InputEvent{Kind: core.InputMotion, Device: core.DeviceMouse, X: dx, Y: dy})
				}
			}
		})
	}
	button := func(kind core.InputKind) func(gpucontext.MouseButton, float64, float64) {
		return func(b gpucontext.MouseButton, x, y float64) {
			p.eventThread()
			if tracker.swallow(kind, uint16(b)) {
				return
			}
			pointer(x, y)
			push(core.InputEvent{Kind: kind, Device: core.DeviceMouse, Code: uint16(b)})
		}
	}
	es.OnMousePress(button(core.InputPress))
	es.OnMouseRelease(button(core.InputRelease))
	scroll := func(ev gpucontext.ScrollEvent) {
		p.eventThread()
		k := scrollLines(ev.DeltaMode)
		push(core.InputEvent{Kind: core.InputScroll, Device: core.DeviceMouse, X: float32(ev.DeltaX * k), Y: float32(ev.DeltaY * k)})
	}
	if ses, ok := es.(gpucontext.ScrollEventSource); ok {
		ses.OnScrollEvent(scroll)
	} else {
		es.OnScroll(func(dx, dy float64) {
			scroll(gpucontext.ScrollEvent{DeltaX: dx, DeltaY: dy, DeltaMode: gpucontext.ScrollDeltaLine})
		})
	}
	w.focus = func(focused bool) {
		if !focused {
			p.pen.push(gpucontext.PointerEvent{Type: gpucontext.PointerCancel})
		}
		w.heard = true
		tracker.focus(focused)
		var x float32
		if focused {
			x = 1
		}
		push(core.InputEvent{Kind: core.InputFocus, X: x})
		if !focused {
			// The game releases everything itself when the focus goes, but not
			// when it comes: the touch that brought it is still down then.
			p.touch.release()
		}
		p.pads.setFocus(focused)
	}
	es.OnFocus(func(focused bool) { p.eventThread(); w.focus(focused) })
	return w
}

// A long pause can fill the tick queue. A lost release or blur would
// leave a button down indefinitely. Retain at most one release per button
// and a blur/focus pair until the next drain, preserving hardware filtering.
type windowInput struct {
	in      *core.Input
	mu      sync.Mutex // window callbacks and the update thread
	pending []core.InputEvent

	// Main thread only.
	focus func(on bool)
	heard bool // the window has spoken about the focus
}

// focusWait is how long after its first image a window may still get the
// focus: a compositor gives it only to a window that shows something.
const focusWait = 500 * time.Millisecond

// opened tells the game when a window that has been open for a while never had
// the focus. No event says so, and a new [core.Input] counts as focused.
func (w *windowInput) opened(focused bool, open time.Duration) {
	if !w.heard && !focused && open >= focusWait {
		w.focus(false)
	}
}

func (w *windowInput) push(ev core.InputEvent) {
	switch ev.Kind {
	case core.InputPress, core.InputRelease, core.InputTouchCancel, core.InputFocus:
	default:
		w.in.PushAt(ev, time.Now())
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flush()
	if len(w.pending) == 0 && w.in.PushAt(ev, time.Now()) {
		return
	}
	switch ev.Kind {
	case core.InputFocus:
		if ev.X == 0 {
			// Blur itself releases every button.
			w.pending = w.pending[:0]
		} else {
			for _, old := range w.pending {
				if old.Kind == core.InputFocus && old.X != 0 {
					return
				}
			}
		}
	case core.InputRelease, core.InputTouchCancel:
		// Invalid events would block the retry queue forever.
		if ev.Code >= core.InputCodes || ev.Device == core.DeviceTouch && (ev.Code >= core.MaxTouches || ev.X-ev.X != 0 || ev.Y-ev.Y != 0) {
			return
		}
		for _, old := range w.pending {
			if old.Kind != core.InputFocus && old.Device == ev.Device && old.Code == ev.Code {
				// Later presses in this slot were dropped. Keep the first lift.
				return
			}
		}
	default:
		return
	}
	w.pending = append(w.pending, ev)
}

func (w *windowInput) retry() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flush()
}

func (w *windowInput) flush() {
	for i, ev := range w.pending {
		if !w.in.PushAt(ev, time.Now()) {
			w.pending = w.pending[i:]
			return
		}
	}
	w.pending = w.pending[:0]
}

// hidKey returns the HID usage ID of gogpu's key k.
func hidKey(k gpucontext.Key) (platform.Key, bool) {
	switch {
	case k >= gpucontext.KeyA && k <= gpucontext.KeyZ:
		return platform.KeyA + platform.Key(k-gpucontext.KeyA), true
	case k == gpucontext.Key0:
		return platform.Key0, true
	case k >= gpucontext.Key1 && k <= gpucontext.Key9:
		return platform.Key1 + platform.Key(k-gpucontext.Key1), true
	case k >= gpucontext.KeyF1 && k <= gpucontext.KeyF12:
		return platform.KeyF1 + platform.Key(k-gpucontext.KeyF1), true
	case k >= gpucontext.KeyF13 && k <= gpucontext.KeyF24:
		return platform.KeyF13 + platform.Key(k-gpucontext.KeyF13), true
	case k >= gpucontext.KeyNumpad1 && k <= gpucontext.KeyNumpad9:
		return platform.KeyNumpad1 + platform.Key(k-gpucontext.KeyNumpad1), true
	}
	return hidKeyNamed(k)
}

// hidKeyNamed maps the gogpu keys outside the ranges hidKey computes.
func hidKeyNamed(k gpucontext.Key) (platform.Key, bool) {
	switch k {
	case gpucontext.KeyEscape:
		return platform.KeyEscape, true
	case gpucontext.KeyTab:
		return platform.KeyTab, true
	case gpucontext.KeyBackspace:
		return platform.KeyBackspace, true
	case gpucontext.KeyEnter:
		return platform.KeyEnter, true
	case gpucontext.KeySpace:
		return platform.KeySpace, true
	case gpucontext.KeyInsert:
		return platform.KeyInsert, true
	case gpucontext.KeyDelete:
		return platform.KeyDelete, true
	case gpucontext.KeyHome:
		return platform.KeyHome, true
	case gpucontext.KeyEnd:
		return platform.KeyEnd, true
	case gpucontext.KeyPageUp:
		return platform.KeyPageUp, true
	case gpucontext.KeyPageDown:
		return platform.KeyPageDown, true
	case gpucontext.KeyLeft:
		return platform.KeyLeft, true
	case gpucontext.KeyRight:
		return platform.KeyRight, true
	case gpucontext.KeyUp:
		return platform.KeyUp, true
	case gpucontext.KeyDown:
		return platform.KeyDown, true
	case gpucontext.KeyLeftShift:
		return platform.KeyLeftShift, true
	case gpucontext.KeyRightShift:
		return platform.KeyRightShift, true
	case gpucontext.KeyLeftControl:
		return platform.KeyLeftControl, true
	case gpucontext.KeyRightControl:
		return platform.KeyRightControl, true
	case gpucontext.KeyLeftAlt:
		return platform.KeyLeftAlt, true
	case gpucontext.KeyRightAlt:
		return platform.KeyRightAlt, true
	case gpucontext.KeyLeftSuper:
		return platform.KeyLeftSuper, true
	case gpucontext.KeyRightSuper:
		return platform.KeyRightSuper, true
	case gpucontext.KeyMinus:
		return platform.KeyMinus, true
	case gpucontext.KeyEqual:
		return platform.KeyEqual, true
	case gpucontext.KeyLeftBracket:
		return platform.KeyLeftBracket, true
	case gpucontext.KeyRightBracket:
		return platform.KeyRightBracket, true
	case gpucontext.KeyBackslash:
		return platform.KeyBackslash, true
	case gpucontext.KeySemicolon:
		return platform.KeySemicolon, true
	case gpucontext.KeyApostrophe:
		return platform.KeyApostrophe, true
	case gpucontext.KeyGrave:
		return platform.KeyGrave, true
	case gpucontext.KeyComma:
		return platform.KeyComma, true
	case gpucontext.KeyPeriod:
		return platform.KeyPeriod, true
	case gpucontext.KeySlash:
		return platform.KeySlash, true
	case gpucontext.KeyIntlBackslash:
		return platform.KeyIntlBackslash, true
	case gpucontext.KeyIntlYen:
		return platform.KeyIntlYen, true
	case gpucontext.KeyNumpad0:
		return platform.KeyNumpad0, true
	case gpucontext.KeyNumpadDecimal:
		return platform.KeyNumpadDecimal, true
	case gpucontext.KeyNumpadDivide:
		return platform.KeyNumpadDivide, true
	case gpucontext.KeyNumpadMultiply:
		return platform.KeyNumpadMultiply, true
	case gpucontext.KeyNumpadSubtract:
		return platform.KeyNumpadSubtract, true
	case gpucontext.KeyNumpadAdd:
		return platform.KeyNumpadAdd, true
	case gpucontext.KeyNumpadEnter:
		return platform.KeyNumpadEnter, true
	case gpucontext.KeyNumpadEqual:
		return platform.KeyNumpadEqual, true
	case gpucontext.KeyNumpadComma:
		return platform.KeyNumpadComma, true
	case gpucontext.KeyCapsLock:
		return platform.KeyCapsLock, true
	case gpucontext.KeyScrollLock:
		return platform.KeyScrollLock, true
	case gpucontext.KeyNumLock:
		return platform.KeyNumLock, true
	case gpucontext.KeyPrintScreen:
		return platform.KeyPrintScreen, true
	case gpucontext.KeyPause:
		return platform.KeyPause, true
	case gpucontext.KeyContextMenu:
		return platform.KeyContextMenu, true
	}
	return 0, false
}

// eventThread counts a window event by the OS thread gogpu delivered it on,
// compared with the update callback's.
func (p *Plugin) eventThread() {
	upd := p.updateThread.Load()
	if upd == 0 {
		return
	}
	on := threadID() == upd
	p.count(func(s *Stats) {
		if on {
			s.EventsOnUpdateThread++
		} else {
			s.EventsOffUpdateThread++
		}
	})
}

// scrollLines returns how many lines one unit of a scroll event is. Pixels
// count by what one notch of a wheel, a line, moves on the same platform: a
// browser reports the wheel in pixels too, about 100 for a notch.
func scrollLines(mode gpucontext.ScrollDeltaMode) float64 {
	switch {
	case mode == gpucontext.ScrollDeltaLine:
		return 1
	case mode == gpucontext.ScrollDeltaPage:
		return 20
	case runtime.GOOS == "js":
		return 1. / 100
	}
	return 1. / 15
}

// lockedMotion is the relative motion of a pointer event while the pointer
// is locked. gogpu reports it as the platform gives it: Wayland's
// relative-pointer deltas, or the distance from the centre the cursor is
// warped back to on Windows and X11. Both are after pointer acceleration;
// raw (unaccelerated) motion needs gogpu to read it (WM_INPUT, XInput2,
// the unaccelerated Wayland deltas).
func lockedMotion(ev gpucontext.PointerEvent) (dx, dy float32) {
	return float32(ev.DeltaX), float32(ev.DeltaY)
}

// All callbacks for a single tracker are delivered on the event thread.
type pointerTracker struct {
	x, y                           float32
	have, lost, refocused, blocked bool
	button                         uint16
	mode                           uint32
	focused                        time.Time // when refocused was set
}

// refocusClick is how soon after the focus a press counts as the click that
// brought it. The OS sends the two together; a later press, such as after a
// return by keyboard, is the player's.
const refocusClick = 100 * time.Millisecond

func (t *pointerTracker) focus(on bool) {
	t.have = false
	if !on {
		t.lost = true
		t.blocked = false
	}
	if on && t.lost {
		t.refocused = true
		t.focused = time.Now()
		t.lost = false
	}
}

func (t *pointerTracker) swallow(kind core.InputKind, button uint16) bool {
	if kind == core.InputPress && t.refocused {
		t.refocused = false
		if time.Since(t.focused) <= refocusClick {
			t.blocked = true
			t.button = button
			return true
		}
	}
	if t.blocked && button == t.button {
		if kind == core.InputRelease {
			t.blocked = false
		}
		return true
	}
	return false
}

// Position events are logical. Match gogpu's relative look units when
// falling back, but retain physical deltas for ordinary UI input.
func (t *pointerTracker) motion(x, y, scale float32, mode uint32) (float32, float32) {
	var dx, dy float32
	if t.have && t.mode == mode && mode != cursorLocked {
		dx, dy = x-t.x, y-t.y
		if mode == cursorFree {
			dx *= scale
			dy *= scale
		}
	}
	t.x, t.y, t.have, t.mode = x, y, true, mode
	return dx, dy
}
