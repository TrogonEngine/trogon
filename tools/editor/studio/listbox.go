package studio

import (
	"image"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// popupBody is what a popup shows instead of plain rows. The popup still
// holds every press and key while it is open.
type popupBody interface {
	paint(e *studio, p painter, m *popup)
	key(e *studio, key platform.Key, ctrl bool)
	text(e *studio, r rune)
	// leave runs when a press outside closes the popup.
	leave(e *studio)
}

func (e *studio) showBody(title string, at image.Point, body popupBody) {
	e.showMenu(title, at, nil)
	if l, ok := body.(*listBox); ok {
		l.say = e.say
	}
	e.menu.body = body
}

// bodyKey gives a key to the open popup, unless it has plain rows or the
// key closes it.
func (e *studio) bodyKey(key platform.Key, ctrl bool) bool {
	if e.menu == nil || e.menu.body == nil || key == platform.KeyEscape {
		return false
	}
	e.menu.body.key(e, key, ctrl)
	e.painted = image.Point{}
	return true
}

func (e *studio) bodyText(r rune) bool {
	if e.menu == nil || e.menu.body == nil {
		return false
	}
	e.menu.body.text(e, r)
	e.painted = image.Point{}
	return true
}

// sheet draws the frame of a popup with room for a body of size, and returns
// that room.
func (p painter) sheet(m *popup, size image.Point) image.Rectangle {
	const head = 34
	w, h := size.X+20, size.Y+head+12
	x := max(4, min(m.at.X, p.size.X-w-4))
	y := max(4, min(m.at.Y, p.size.Y-h-4))
	r := image.Rect(x, y, x+w, y+h)
	p.box(r.Inset(-1), 7, theme.Edge, theme.Edge)
	p.box(r, 6, theme.Rail, theme.Bevel)
	p.named(m.raw).text(image.Rect(x+12, y+4, x+w-8, y+30), m.title, theme.Small, theme.Quiet, true)
	p.hline(x+1, x+w-1, y+31, theme.Seam)
	return image.Rect(x+10, y+head+4, x+w-10, y+h-8)
}

// A listBox is a list that is searched by typing.
type listBox struct {
	search lineEdit
	hint   string // in the empty search field
	none   string // when nothing matches
	items  []listItem
	// typed optionally makes a row out of what was typed.
	typed func(string) (listItem, bool)
	last  bool // what was typed comes after the matches
	mute  bool // the text of the key that opened it is on its way
	stay  bool // a row is a switch and leaves the list open
	index int
	top   int
	say   func(string) string // the language of the rows
}

type listItem struct {
	icon, label, note string
	words             string // more to search in
	on, off           bool
	carry             bool // a drag takes it into the view
	do                func()
	file              string    // whose picture stands for the icon
	shape             uuid.UUID // or a built-in mesh
	swatch            bool      // or the colour ink
	ink               uint32
}

const listRows = 14

// noIcon keeps the room of an icon free, so that the labels of a list with
// check marks line up.
const noIcon = " "

func (l *listBox) matches() []int {
	want := strings.Fields(plainText(l.search.text))
	var out []int
	for i, it := range l.items {
		have := it.label + " " + it.note + " " + it.words
		if l.say != nil {
			have += " " + l.say(it.label) + " " + l.say(it.note)
		}
		have = plainText(have)
		if !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(have, w) }) {
			out = append(out, i)
		}
	}
	return out
}

// rows are the items to show, with the one that was typed in front, or last.
func (l *listBox) rows() []listItem {
	var out []listItem
	for _, i := range l.matches() {
		out = append(out, l.items[i])
	}
	if l.typed != nil {
		if it, ok := l.typed(strings.TrimSpace(l.search.text)); ok && l.last {
			out = append(out, it)
		} else if ok {
			out = slices.Insert(out, 0, it)
		}
	}
	return out
}

func (l *listBox) run(e *studio, it listItem) {
	if it.off || it.do == nil {
		e.sayWhyRow(it.label)
		return
	}
	if !l.stay {
		e.closeMenu()
	}
	it.do()
	e.redraw()
}

func (l *listBox) leave(*studio) {}

func (l *listBox) text(e *studio, r rune) {
	if l.mute {
		return
	}
	if err := l.search.insert(string(r), 60); err != nil {
		e.fail(err)
	}
	l.index, l.top = 0, 0
}

func (l *listBox) key(e *studio, key platform.Key, ctrl bool) {
	l.mute = false
	rows := l.rows()
	step := 0
	switch key {
	case platform.KeyUp:
		step = -1
	case platform.KeyDown, platform.KeyTab:
		step = 1
	case platform.KeyPageUp:
		step = -listRows
	case platform.KeyPageDown:
		step = listRows
	case platform.KeyEnter, platform.KeyNumpadEnter:
		if l.index < len(rows) {
			l.run(e, rows[l.index])
		}
		return
	default:
		was := l.search.text
		if _, err := e.lineKey(&l.search, key, ctrl, 60); err != nil {
			e.fail(err)
		}
		if l.search.text != was {
			l.index, l.top = 0, 0
		}
		return
	}
	l.index = max(0, min(len(rows)-1, l.index+step))
	l.top = max(l.index-listRows+1, min(l.top, l.index))
}

func (l *listBox) scroll(by int) { l.top += by }

func (l *listBox) paint(e *studio, p painter, m *popup) {
	const w = 270
	rows := l.rows()
	fits := min(listRows, (p.size.Y-120)/popupRow)
	// Keep one height while typing, so that the list does not jump.
	r := p.sheet(m, image.Pt(w, ctlH+8+popupRow*min(fits, max(1, len(l.items)))))
	l.top = max(0, min(l.top, len(rows)-fits))
	field := image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+ctlH)
	in := p.well(field, true)
	p.icon("search", in.Min.X+5, (field.Min.Y+field.Max.Y)/2, 13, theme.Quiet)
	in.Min.X += 18
	if l.search.text == "" {
		p.text(in, "|", theme.Small, theme.Bright, false)
		p.text(image.Rect(in.Min.X+6, in.Min.Y, in.Max.X, in.Max.Y), l.hint, theme.Small, theme.Quiet, false)
	} else {
		p.line(in, &l.search)
	}
	p.register(field, button{name: l.hint, role: "searchbox", field: "menu/search", editing: true, do: func() {}})
	y := field.Max.Y + 8
	if len(rows) == 0 {
		p.text(image.Rect(r.Min.X+4, y, r.Max.X, y+popupRow), l.none, theme.Small, theme.Quiet, false)
		return
	}
	for i := l.top; i < min(len(rows), l.top+fits); i++ {
		it := rows[i]
		row := image.Rect(r.Min.X, y, r.Max.X-6, y+popupRow)
		icon := it.icon
		if it.on {
			icon = "check"
		} else if icon == "" {
			icon = noIcon
		}
		if it.swatch {
			icon = noIcon
		}
		tint := uint32(0)
		if it.on {
			tint = theme.Jade
		}
		p.row(row, entryRow{icon: icon, label: it.label, note: it.note, tint: tint, selected: i == l.index},
			button{field: "menu/item/" + it.label, disabled: it.off, do: func() { l.index = i; l.run(e, it) }})
		b := &e.buttons[len(e.buttons)-1]
		if pic := image.Rect(row.Min.X+4, row.Min.Y+2, row.Min.X+28, row.Max.Y-2); e.paintListPicture(p, pic, it) && it.on {
			at := image.Rect(pic.Max.X-10, pic.Max.Y-10, pic.Max.X+2, pic.Max.Y+2)
			p.box(at, 6, theme.Jade, theme.Edge)
			p.icon("check", (at.Min.X+at.Max.X)/2, (at.Min.Y+at.Max.Y)/2, 8, theme.Coal)
		}
		if it.swatch {
			mid := (row.Min.Y + row.Max.Y) / 2
			p.box(image.Rect(row.Min.X+7, mid-8, row.Min.X+23, mid+8), 3, it.ink, theme.Bevel)
		}
		b.role, b.selected = "menuitem", it.on
		if it.carry && !it.off {
			b.begin = func(pt image.Point) {
				l.index = i
				e.drag = &drag{id: e.current().id, add: &addDrag{label: it.label, from: pt, at: pt, click: func() { l.run(e, it) }}}
			}
		}
		y += popupRow
	}
	p.scroll(r.Max.X+6, field.Max.Y+8, r.Max.Y, l.top, fits, len(rows))
}
