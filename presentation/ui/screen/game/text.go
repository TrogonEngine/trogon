package game

import (
	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Paste puts text into the text field that has the focus in the screen on
// top, in place of its selection, as Ctrl+V does with the clipboard of the
// platform, which this package does not know. Control characters such as
// line breaks are dropped, and what goes beyond the field's maxLength is
// cut off. It reports whether the text of the field changed.
func (u *UI) Paste(text string) bool {
	l := u.top()
	if l == nil || u.edit != nil {
		return false
	}
	f, ok := l.window.Window().FocusManager().Focused().(interface{ Paste(string) bool })
	if !ok || !f.Paste(text) {
		return false
	}
	l.window.RequestRedraw()
	return true
}

// IME gives an event of the input method of the platform to the text field
// that has the focus in the screen on top: what it composes is shown at the
// caret until the input method commits it or cancels. It reports whether the
// field took it. See [Options.IME].
func (u *UI) IME(e *event.IMEEvent) bool {
	l := u.top()
	if l == nil || u.edit != nil {
		return false
	}
	return l.window.Window().HandleIMEEvent(e)
}

// TextInput reports whether the player types into a text field that has the
// focus in the screen on top, and what an input method needs to know about
// it. While it does, a game gives the keys of characters to [UI.Type]
// instead of acting on them. The CursorArea, for the window of the
// candidates, is in the points of the window: pixels divided by the scale of
// [Options.Display] or [UI.ResizeDPI], and pixels after [UI.Resize].
// [Options.IME] gets the same.
func (u *UI) TextInput() (widget.IMEInput, bool) {
	l := u.top()
	if l == nil || u.edit != nil {
		return widget.IMEInput{}, false
	}
	c, ok := l.window.Window().FocusManager().Focused().(widget.IMEClient)
	if !ok {
		return widget.IMEInput{}, false
	}
	in, ok := c.IMEInput()
	if ok && in.HasCursorArea {
		zoom := float64(l.window.Zoom())
		a := in.CursorArea
		in.CursorArea = u.points(gpucontext.IMECursorArea{X: a.X * zoom, Y: a.Y * zoom, Width: a.Width * zoom, Height: a.Height * zoom})
	}
	return in, ok
}

// syncIME gives the input method to the screen on top, and takes it from
// the others.
func (u *UI) syncIME() {
	if u.o.IME == nil {
		return
	}
	top := u.top()
	for _, l := range u.menus {
		if l != top {
			l.window.Window().SetIMEController(nil)
		}
	}
	if top != nil {
		top.window.Window().SetIMEController(ime{u})
	}
}

// moveCaret tells the input method where the caret is after the window or
// the scale changed. The screen tells it only when the caret moves in the
// screen.
func (u *UI) moveCaret() {
	if u.o.IME == nil {
		return
	}
	if in, ok := u.TextInput(); ok && in.HasCursorArea {
		u.o.IME.SetIMECursorArea(in.CursorArea)
	}
}

// points turns an area in the points of a menu into the points of the
// window.
func (u *UI) points(a gpucontext.IMECursorArea) gpucontext.IMECursorArea {
	k := u.scale()
	if u.dpi != 0 {
		k /= u.dpi
	}
	return gpucontext.IMECursorArea{X: a.X * k, Y: a.Y * k, Width: a.Width * k, Height: a.Height * k}
}

// ime is Options.IME for the window of the screen on top, whose points are
// not those of the platform. It is comparable, so that giving it again
// changes nothing.
type ime struct{ u *UI }

func (c ime) SetIMEEnabled(enabled bool) { c.u.o.IME.SetIMEEnabled(enabled) }

func (c ime) SetIMECursorArea(a gpucontext.IMECursorArea) {
	c.u.o.IME.SetIMECursorArea(c.u.points(a))
}

func (c ime) SetIMEContentType(purpose gpucontext.ContentPurpose, hints gpucontext.ContentHint) {
	c.u.o.IME.SetIMEContentType(purpose, hints)
}

func (c ime) SetIMESurroundingText(text gpucontext.IMESurroundingText) {
	c.u.o.IME.SetIMESurroundingText(text)
}

func (c ime) CancelIME() { c.u.o.IME.CancelIME() }

func (c ime) IMECapabilities() gpucontext.IMECapabilities { return c.u.o.IME.IMECapabilities() }
