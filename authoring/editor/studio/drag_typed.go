package studio

import (
	"errors"
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/panels/inspector"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// typeAxis starts a change along an axis that is typed: G, X, 2, Enter. In
// the middle of a drag it keeps the drag to that axis.
func (e *studio) typeAxis(axis int) {
	kind := [...]handleKind{moveHandles: axisHandle, turnHandles: ringHandle, scaleHandle: stretchHandle}[e.handles]
	h := transformHandle{kind, axis}
	d, at := (*transformDrag)(nil), e.mouse
	if e.drag != nil {
		if d = e.drag.transform; d == nil {
			return
		}
		at = d.start
		if d.keys {
			at = e.mouse
		}
	}
	g, ok := e.gizmoFrame(e.size)
	if d != nil {
		g, ok = d.frame, true
	}
	if !ok {
		e.fail(errors.New("the object is not in sight: press F first"))
		return
	}
	// Keep the original gizmo axes across previews. Only a free drag
	// starts with world axes even when the constraint needs local ones.
	if d != nil && d.handle.kind == planeHandle && (e.localPivot || kind == stretchHandle) {
		for i := range g.axes {
			unit := vec{}
			unit[i] = 1
			g.axes[i] = e.current().pose.Rotation.Rotate(unit)
		}
	}
	if d == nil {
		edit, err := e.transformSelection()
		if err != nil {
			e.fail(err)
			return
		}
		d = &transformDrag{edit: edit, start: at, keys: true}
		e.drag = &drag{id: e.current().id, transform: d}
	}
	d.frame, d.handle, d.normal, d.edgeOn = g, h, g.axes[axis], false
	if !d.keys {
		e.aim(d)
		if d.anchor, ok = d.intersect(&e.view, d.start); !ok {
			d.keys = true
		}
		e.dragTransform(d, e.mouse, e.size)
		return
	}
	e.typedDrag(d)
}

// typing reports whether keys, not the pointer, say how far.
func (d *transformDrag) typing() bool { return d.keys || d.text != "" }

func (e *studio) typedTransform() *transformDrag {
	if e.drag == nil {
		return nil
	}
	return e.drag.transform
}

// dragRune takes a character of the number for the drag in hand.
func (e *studio) dragRune(r rune) bool {
	d := e.typedTransform()
	if d == nil {
		return false
	}
	if strings.ContainsRune("0123456789.,-+*/()", r) && len(d.text) < 24 && d.handle.kind != planeHandle {
		if r == ',' {
			r = '.'
		}
		d.text += string(r)
		e.typedDrag(d)
	}
	return true
}

// dragKey takes the keys that belong to a typed change. Any other key ends a
// drag as before.
func (e *studio) dragKey(key platform.Key) bool {
	d := e.typedTransform()
	if d == nil {
		return false
	}
	switch {
	case key == platform.KeyX, key == platform.KeyY, key == platform.KeyZ:
		e.typeAxis(int(key - platform.KeyX))
		return true
	case key == platform.KeyEnter || key == platform.KeyNumpadEnter:
		if d.typing() {
			e.finishTyped(d)
			return true
		}
	case key == platform.KeyBackspace:
		if d.text != "" {
			d.text = d.text[:len(d.text)-1]
		}
		e.typedDrag(d)
		return true
	case key >= platform.Key1 && key <= platform.Key0, key == platform.KeyPeriod, key == platform.KeyComma, key == platform.KeyMinus, key == platform.KeyEqual, key == platform.KeySlash,
		key >= platform.KeyNumpad1 && key <= platform.KeyNumpad0, key == platform.KeyNumpadDecimal, key == platform.KeyNumpadSubtract, key == platform.KeyNumpadAdd,
		key == platform.KeyNumpadMultiply, key == platform.KeyNumpadDivide:
		return true // dragRune has the character
	}
	return false
}

// finishTyped makes the edit, or says what is wrong with the number.
func (e *studio) finishTyped(d *transformDrag) {
	if d.err != nil {
		e.painted = image.Point{}
		return
	}
	e.press.down = false
	e.release()
}

// typedDrag shows the change that the typed number makes.
func (e *studio) typedDrag(d *transformDrag) {
	if d.text == "" && !d.keys {
		e.dragTransform(d, e.mouse, e.size) // back to the pointer
		return
	}
	e.dragTransform(d, d.start, e.size)
}

// typedValue reads the number: metres, degrees or times.
func (d *transformDrag) typedValue() (float32, error) {
	rest := float64(0)
	if d.handle.kind == stretchHandle || d.handle.kind == uniformHandle {
		rest = 1
	}
	if d.text == "" || d.text == "-" {
		return float32(rest), nil
	}
	v, err := inspector.Float(d.text)
	switch {
	case err != nil:
		return float32(rest), errors.New("Type a number or a sum such as 1.5*2")
	case rest == 1 && v == 0:
		return 1, errors.New("Scale cannot be 0")
	case math.Abs(v) > 1e6:
		return float32(rest), errors.New("This number is too big")
	}
	return float32(v), nil
}

// typedNote is what stands beside the object while a number is typed.
func (d *transformDrag) typedNote() string {
	unit := " m"
	switch d.handle.kind {
	case ringHandle:
		unit = "°"
	case stretchHandle, uniformHandle:
		unit = "×"
	}
	s := fmt.Sprintf("%s   %s|%s", d.handle, d.text, unit)
	if d.err != nil {
		s += "   " + d.err.Error()
	}
	return s
}
