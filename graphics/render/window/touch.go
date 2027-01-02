package window

import (
	"github.com/gogpu/gpucontext"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// touches turns the platform's fingers and pens into those of [core.Input],
// which are numbered from 0.
type touches struct {
	push    func(core.InputEvent)
	pad     platform.TouchPad
	noMouse bool

	fingers [core.MaxTouches]finger
	mouse   int // the finger that acts as the mouse, from 1, or 0 for none
}

// outside is above every window. The mouse goes there before its button comes
// up for a finger that the system took away, or the button under it would
// count as clicked. It keeps its X, so that a slider being dragged stays.
const outside = -1000

type finger struct {
	down   bool
	id     int
	onPad  bool
	px, py float32 // physical pixels
}

func (t *touches) find(id int) (int, *finger) {
	for i := range t.fingers {
		if f := &t.fingers[i]; f.down && f.id == id {
			return i, f
		}
	}
	return -1, nil
}

func (t *touches) event(ev gpucontext.PointerEvent, scale float64, w, h float32) {
	x, y := float32(ev.X), float32(ev.Y)
	px, py := float32(ev.X*scale), float32(ev.Y*scale)
	i, f := t.find(ev.PointerID)
	switch ev.Type {
	case gpucontext.PointerDown:
		if f != nil { // its end was lost
			t.lift(i, core.InputTouchCancel)
		}
		t.down(ev.PointerID, x, y, px, py, w, h)
	case gpucontext.PointerMove:
		if f == nil { // a pen above the screen
			return
		}
		dx, dy := px-f.px, py-f.py
		f.px, f.py = px, py
		if f.onPad {
			t.pad.Move(i, x, y)
			return
		}
		if t.mouse == i+1 {
			t.push(core.InputEvent{Kind: core.InputMotion, Device: core.DeviceMouse, X: dx, Y: dy})
			t.push(core.InputEvent{Kind: core.InputPointer, Device: core.DeviceMouse, X: px, Y: py})
		}
		t.push(core.InputEvent{Kind: core.InputTouch, Device: core.DeviceTouch, Code: uint16(i), X: px, Y: py})
	case gpucontext.PointerUp:
		if f != nil {
			f.px, f.py = px, py
			t.lift(i, core.InputRelease)
		}
	case gpucontext.PointerCancel:
		if f != nil {
			t.lift(i, core.InputTouchCancel)
		}
	}
}

func (t *touches) down(id int, x, y, px, py, w, h float32) {
	for i := range t.fingers {
		f := &t.fingers[i]
		if f.down {
			continue
		}
		*f = finger{down: true, id: id, px: px, py: py, onPad: t.pad != nil && t.pad.Down(i, x, y, w, h)}
		if f.onPad {
			return
		}
		if t.mouse == 0 && !t.noMouse {
			t.mouse = i + 1
			t.push(core.InputEvent{Kind: core.InputPointer, Device: core.DeviceMouse, X: px, Y: py})
			t.push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse, Code: platform.MouseLeft})
		}
		t.push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceTouch, Code: uint16(i), X: px, Y: py})
		return
	}
}

func (t *touches) lift(i int, kind core.InputKind) {
	f := &t.fingers[i]
	f.down = false
	if f.onPad {
		t.pad.Up(i)
		return
	}
	if t.mouse == i+1 {
		t.mouse = 0
		y := f.py
		if kind == core.InputTouchCancel {
			y = outside
		}
		t.push(core.InputEvent{Kind: core.InputPointer, Device: core.DeviceMouse, X: f.px, Y: y})
		t.push(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceMouse, Code: platform.MouseLeft})
	}
	t.push(core.InputEvent{Kind: kind, Device: core.DeviceTouch, Code: uint16(i), X: f.px, Y: f.py})
}

// release forgets all fingers. The loss of the focus that calls it releases
// them in the game too.
func (t *touches) release() {
	t.fingers, t.mouse = [core.MaxTouches]finger{}, 0
	if t.pad != nil {
		t.pad.Release()
	}
}
