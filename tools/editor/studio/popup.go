package studio

import (
	"image"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A popup is the menu under the pointer. While it is open every other
// control is out of reach: a press outside only closes it.
type popup struct {
	raw   bool // the title is a name that the user gave
	title string
	at    image.Point
	size  image.Point // of the window; a resize closes the menu
	items []popupItem
	index int       // the row the keyboard is on, or -1
	body  popupBody // shown instead of items, if there is one
	// values marks a list of the inspector, which also opens during Play.
	values bool
}

type popupItem struct {
	action
	do func()
}

const popupRow = 28

// canMenu reports whether a click may lead to an edit of the scene in front.
func (e *studio) canMenu() bool {
	return e.play == nil && e.conflict == nil && e.recording == nil && e.program == nil && e.scene != nil
}

func (e *studio) closeMenu() {
	if e.menu != nil {
		e.menu = nil
		e.painted = image.Point{}
	}
}

func (e *studio) showMenu(title string, at image.Point, items []popupItem) {
	e.leaveControls()
	e.menu = &popup{title: title, at: at, size: e.size, items: items, index: -1}
	e.painted = image.Point{}
}

func (e *studio) runMenu(i int) {
	m := e.menu
	if m == nil || i < 0 || i >= len(m.items) || m.items[i].off {
		return
	}
	e.closeMenu()
	m.items[i].do()
	e.remember()
	e.redraw()
}

func (e *studio) menuKey(key platform.Key) {
	m := e.menu
	step := 0
	switch key {
	case platform.KeyEscape:
		e.closeMenu()
		return
	case platform.KeyUp:
		step = -1
		if m.index < 0 {
			m.index = 0
		}
	case platform.KeyDown, platform.KeyTab:
		step = 1
	case platform.KeyEnter, platform.KeyNumpadEnter:
		e.runMenu(m.index)
		return
	}
	for range m.items {
		if step == 0 {
			break
		}
		m.index = (m.index + step + len(m.items)) % len(m.items)
		if !m.items[m.index].off {
			break
		}
	}
	e.painted = image.Point{}
}

// hitMenu gives a press to the menu, if one is open.
func (e *studio) hitMenu(pt image.Point) bool {
	if e.menu == nil {
		return false
	}
	for _, b := range e.buttons {
		if pt.In(b.bounds) && strings.HasPrefix(b.field, "menu/") {
			if b.begin != nil {
				b.begin(pt)
			} else if !b.disabled {
				b.do()
			} else {
				e.sayWhy(b)
			}
			e.painted = image.Point{}
			return true
		}
	}
	if m := e.menu; m.body != nil {
		m.body.leave(e)
	}
	e.closeMenu()
	return true
}

func (e *studio) paintMenu(p painter) {
	m := e.menu
	if m == nil {
		return
	}
	if m.size != p.size || !e.deskMenu() && !e.isAssetMenu(m) && (!e.canLook() || !e.canMenu() && !e.staysInPlay(m)) {
		e.menu = nil
		return
	}
	e.buttons = e.buttons[:0]
	if m.body != nil {
		m.body.paint(e, p, m)
		return
	}
	w := p.named(m.raw).width(m.title, theme.Small, true) + 20
	for _, it := range m.items {
		row := p.width(it.label, theme.Body, false) + 56
		if it.key != "" {
			row += p.width(it.key, theme.Caption, false) + 28
		}
		w = max(w, row)
	}
	w = max(190, w)
	// Keep long menus inside compact windows without shrinking shorter menus.
	pitch := min(popupRow, max(24, (p.size.Y-48)/max(1, len(m.items))))
	h := 34 + pitch*len(m.items) + 6
	x := max(4, min(m.at.X, p.size.X-w-4))
	y := max(4, min(m.at.Y, p.size.Y-h-4))
	r := image.Rect(x, y, x+w, y+h)
	p.box(r.Inset(-1), 7, theme.Edge, theme.Edge)
	p.box(r, 6, theme.Rail, theme.Bevel)
	p.named(m.raw).text(image.Rect(x+12, y+4, x+w-8, y+30), m.title, theme.Small, theme.Quiet, true)
	p.hline(x+1, x+w-1, y+31, theme.Seam)
	y += 35
	for i, it := range m.items {
		row := image.Rect(x+4, y, x+w-4, y+pitch)
		if it.rule {
			p.hline(x+1, x+w-1, y-1, theme.Seam)
		}
		if it.off {
			p.content(row, it.action, 0x5f666d, false)
			p.register(row, button{name: it.label, role: "menuitem", field: "menu/" + it.label, disabled: true})
		} else {
			if i == m.index {
				p.box(row, 4, theme.Selected, theme.Selected)
			}
			p.item(row, it.action, button{role: "menuitem", field: "menu/" + it.label, selected: it.mark, do: func() { e.runMenu(i) }})
		}
		y += pitch
	}
}
