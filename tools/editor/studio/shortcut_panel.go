package studio

import (
	"fmt"
	"image"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Keep the search, filter and selection while a command is being edited.
type shortcutCapture struct {
	command *command
	wanted  chord
	holders []*command
}

func (e *studio) captureShortcut(s *sheet, list []command, c *command) {
	d := &shortcutCapture{command: c}
	s.capture, s.problem = d, ""
	e.buttons = nil
	stop := func() {
		s.capture, s.listen, s.problem, s.stale = nil, nil, "", true
		e.buttons = nil
		e.painted = image.Point{}
	}
	s.listen = func(key chord) {
		// Only two consecutive presses with the same owners can reassign a key.
		previous, holders := d.wanted, d.holders
		d.wanted, d.holders, s.problem = chord{}, nil, ""
		e.buttons = nil
		if key.key == platform.KeyEscape {
			stop()
			return
		}
		if key == (chord{key: platform.KeyBackspace}) {
			if s.problem = e.setShortcut(c, chord{}); s.problem == "" {
				stop()
			}
			return
		}
		if err := key.free(); err != nil {
			s.problem = sentence(err)
			return
		}
		others := e.keyHolders(list, c, key)
		if len(others) > 0 && (previous != key || !slices.Equal(holders, others)) {
			if slices.ContainsFunc(others, func(o *command) bool { return o.id == "play.toggle" }) {
				s.problem = "Play has " + key.String() + ". Give Play another key first"
				return
			}
			d.holders, d.wanted = others, key
			s.problem = fmt.Sprintf("“%s” has %s. Press it again to take it", others[0].label, key)
			if n := len(others) - 1; n > 0 {
				s.problem = fmt.Sprintf("“%s” and %d more have %s. Press it again to take it", others[0].label, n, key)
			}
			return
		}
		if s.problem = e.setShortcut(c, key, others...); s.problem == "" {
			stop()
		}
	}
}

func (e *studio) shortcutViews(v views4) string {
	if v == everywhere {
		return ""
	}
	var names []string
	for i, label := range []string{"3D", "2D", "UI Design", "Character"} {
		if v&(1<<i) != 0 {
			names = append(names, e.say(label))
		}
	}
	return strings.Join(names, " · ")
}

// Draw modifiers separately and keep a literal plus key intact.
func (p painter) shortcutCaps(right, mid int, keys string, ink uint32) int {
	if keys == "" {
		p.put(image.Rect(right-110, mid-14, right, mid+14), "No key", theme.Small, theme.Quiet, false, alignRight)
		return right - p.width("No key", theme.Small, false)
	}
	for _, key := range slices.Backward(strings.Split(keys, "  ")) {
		var parts []string
		for _, mod := range []string{"Ctrl", "Alt", "Shift"} {
			if rest, ok := strings.CutPrefix(key, mod+"+"); ok {
				parts = append(parts, mod)
				key = rest
			}
		}
		for _, part := range slices.Backward(append(parts, key)) {
			right = p.keycap(right, mid, part, ink, theme.Bevel) - 4
		}
		right -= 6
	}
	return right + 10
}

func paintShortcutRow(p painter, r image.Rectangle, it sheetRow, fg uint32) {
	x, y, mid := r.Min.X, r.Min.Y, (r.Min.Y+r.Max.Y)/2
	tint, ink := uint32(theme.Quiet), uint32(theme.Soft)
	if it.mark {
		tint, ink = theme.Jade, theme.Jade
	}
	if it.dim {
		ink = theme.Quiet
	}
	if it.icon != "" {
		p.icon(it.icon, x+8, mid, 15, tint)
	}
	end := p.shortcutCaps(r.Max.X, mid, it.key, ink) - 12
	labelEnd := p.text(image.Rect(x+25, y, end, r.Max.Y), it.label, theme.Body, fg, it.mark)
	if labelEnd+14+p.own().width(it.note, theme.Small, false) <= end {
		p.own().text(image.Rect(labelEnd+14, y, end, r.Max.Y), it.note, theme.Small, theme.Quiet, false)
	}
}

func (p painter) paintEmptyShortcuts(r image.Rectangle) {
	x, y := (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2
	p.icon("search", x, y-29, 24, theme.Quiet)
	p.put(image.Rect(r.Min.X, y-8, r.Max.X, y+16), "No matching shortcuts", theme.Body, theme.Bright, true, alignMid)
	p.put(image.Rect(r.Min.X, y+16, r.Max.X, y+40), "Try another search or clear the filters.", theme.Small, theme.Quiet, false, alignMid)
}

func (e *studio) paintShortcutCapture(p painter, d *shortcutCapture) {
	s := e.sheet
	title := "Change shortcut"
	height := 226
	conflict := len(d.holders) > 0
	if conflict {
		title = "Shortcut already in use"
		height += 36 + 34*len(d.holders)
	}
	w := min(550, p.size.X-40)
	left, top := (p.size.X-w)/2, (p.size.Y-height)/2
	r := image.Rect(left, top, left+w, top+height)
	s.area = r
	p.box(r.Inset(-1), 9, theme.Edge, theme.Edge)
	p.box(r, 8, theme.Rail, theme.Bevel)
	x, right := left+20, r.Max.X-20
	p.text(image.Rect(x, top+9, right, top+44), title, theme.Title, theme.Bright, true)
	y := top + 52
	p.box(image.Rect(x, y, right, y+52), 6, theme.Selected, theme.Selected)
	p.icon(commandIcon(d.command), x+22, y+26, 17, theme.Jade)
	key := e.keyLabel(d.command)
	shown := key
	if conflict {
		shown = d.wanted.String()
	}
	end := p.shortcutCaps(right-14, y+26, shown, theme.Jade)
	p.text(image.Rect(x+44, y, end-8, y+52), d.command.label, theme.Body, theme.Bright, true)
	y += 64
	switch {
	case conflict:
		warning := "These commands will lose this shortcut."
		if len(d.holders) == 1 {
			warning = "This command will lose its shortcut."
		}
		p.text(image.Rect(x, y, right, y+23), warning, theme.Body, theme.Warn, true)
		y += 30
		for _, owner := range d.holders {
			p.icon(commandIcon(owner), x+9, y+17, 15, theme.Quiet)
			end := p.text(image.Rect(x+28, y, right, y+34), owner.label, theme.Body, theme.Soft, false)
			if end+18 < right {
				p.own().put(image.Rect(end+18, y, right, y+34), e.shortcutViews(owner.where), theme.Small, theme.Quiet, false, alignRight)
			}
			y += 34
		}
		p.text(image.Rect(x, y+6, right, y+34), "Press the same shortcut again to reassign it.", theme.Small, theme.Quiet, false)
	case s.problem != "":
		p.paragraph(x, right, y+4, s.problem, theme.Warn, 2)
	default:
		p.text(image.Rect(x, y, right, y+36), "Press the new shortcut.", theme.Body, theme.Soft, false)
	}
	y = r.Max.Y - 62
	p.hline(r.Min.X+1, r.Max.X-1, y, theme.Seam)
	buttonAt := func(x int, a action, id string, key chord) {
		p.button(image.Rect(x, y+14, x+p.actionWidth(a), y+48), a, button{field: "sheet/shortcuts/" + id, do: func() { s.listen(key) }})
	}
	if conflict {
		a := action{label: "Reassign", primary: true}
		right -= p.actionWidth(a)
		buttonAt(right, a, "reassign", d.wanted)
		right -= 8
	} else if key != "" && d.command.id != "play.toggle" {
		buttonAt(x, action{label: "Remove shortcut", key: "Backspace"}, "remove", chord{key: platform.KeyBackspace})
	}
	cancel := action{label: "Cancel", key: "Esc"}
	buttonAt(right-p.actionWidth(cancel), cancel, "cancel", chord{key: platform.KeyEscape})
}

func paintKeyPreset(p painter, r image.Rectangle, it sheetRow, fg uint32) {
	x, y := r.Min.X, r.Min.Y
	tint := uint32(theme.Quiet)
	if it.mark {
		tint = theme.Jade
		p.put(image.Rect(x, y, r.Max.X, y+29), "Current", theme.Small, tint, true, alignRight)
	}
	p.icon(it.icon, x+10, y+28, 17, tint)
	p.text(image.Rect(x+34, y+3, r.Max.X, y+29), it.label, theme.Body, fg, true)
	note := it.note
	if it.off != "" {
		note = sentence(errorText(it.off))
	}
	p.text(image.Rect(x+34, y+28, r.Max.X, y+52), note, theme.Small, theme.Quiet, false)
}
