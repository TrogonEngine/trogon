package studio

import (
	"image"
	"time"

	theme "github.com/trogonengine/ui/style/studio"
)

// tipDelay is how long the pointer rests on an icon before its name shows.
const tipDelay = 550 * time.Millisecond

// tipWidest is the widest button that counts as an icon without a label.
const tipWidest = 44

// An iconTip follows the icon under the pointer. One timer asks for one
// paint, so a resting pointer costs nothing.
type iconTip struct {
	id    string // of the control the pointer is on
	due   bool
	timer *time.Timer
}

// iconAt is the icon button under pt, if a tip may cover the view.
func (e *studio) iconAt(pt image.Point) (button, bool) {
	if !e.canTip() {
		return button{}, false
	}
	for _, b := range e.buttons {
		if pt.In(b.bounds) {
			return b, isIcon(b)
		}
	}
	return button{}, false
}

func isIcon(b button) bool {
	return b.name != "" && b.bounds.Dx() <= tipWidest && b.role != "listitem" && b.role != "switch"
}

// A menu, a sheet and a dialogue lie in the top layer, where the text under
// a tip would show through it.
func (e *studio) canTip() bool {
	return e.drag == nil && e.look == nil && e.menu == nil && e.sheet == nil && e.char.draft == nil && e.closing == nil && e.game.host == nil
}

// trackTip follows the pointer.
func (e *studio) trackTip(pt image.Point) {
	id := ""
	if b, ok := e.iconAt(pt); ok {
		id = e.controlID(b)
	}
	t := &e.tip
	if id == t.id {
		return
	}
	e.dropTip()
	if t.id = id; id == "" || e.view.w == nil {
		return
	}
	app := e.view.w.App()
	t.timer = time.AfterFunc(tipDelay, func() { _ = app.Post(func() { e.showTip(id) }) })
}

func (e *studio) dropTip() {
	t := &e.tip
	if t.timer != nil {
		t.timer.Stop()
	}
	if t.due {
		e.painted = image.Point{}
	}
	*t = iconTip{}
}

func (e *studio) showTip(id string) {
	if t := &e.tip; t.id == id && !t.due {
		t.due = true
		e.painted = image.Point{}
	}
}

// paintTip names the icon under a resting pointer, or the one that the
// keyboard is on.
func (e *studio) paintTip(p painter) {
	if !e.canTip() {
		return
	}
	b, ok := button{}, false
	if e.tip.due {
		if b, ok = e.iconAt(e.mouse); ok && e.controlID(b) != e.tip.id {
			ok = false
		}
	}
	if focus := e.access.focus; !ok && focus != "" {
		for _, c := range e.buttons {
			if e.controlID(c) == focus {
				b, ok = c, isIcon(c)
				break
			}
		}
	}
	if !ok {
		return
	}
	keys := b.shortcut
	switch {
	case b.key == keyPlay:
		keys = functionKey(e.options().PlayKey)
	case keys == "" && b.key != 0 && keyNames[b.key] != "":
		keys = e.keyText(chord{key: b.key, ctrl: b.ctrl}.String())
	}
	const h = 26
	w := p.width(b.name, theme.Small, false) + 20
	if keys != "" {
		w += max(18, p.width(keys, theme.Caption, false)+10) + 8
	}
	x := max(6, min((b.bounds.Min.X+b.bounds.Max.X-w)/2, p.size.X-w-6))
	y := b.bounds.Max.Y + 6
	if y+h > p.size.Y-6 {
		y = b.bounds.Min.Y - 6 - h
	}
	if e.gpu != nil {
		e.gpu.top = len(e.gpu.ops) // over the text of the panels
	}
	r := image.Rect(x, y, x+w, y+h)
	p.box(r.Inset(-1), 6, theme.Edge, theme.Edge)
	p.box(r, 5, theme.Raised, theme.Bevel)
	p.text(image.Rect(x+10, y, x+w-8, y+h), b.name, theme.Small, theme.Bright, false)
	if keys != "" {
		p.keycap(x+w-8, y+h/2, keys, theme.Soft, theme.Quiet)
	}
}
