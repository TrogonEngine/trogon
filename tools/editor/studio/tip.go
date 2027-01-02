package studio

import (
	"image"
	"slices"
	"strings"
	"time"

	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A tip says what a control does. Give a button its text in button.tip, or
// call painter.tip for a place that is no button, such as the name of a
// field. A first line that ends in a line break is the tip's title. The tip
// shows when the pointer or the keyboard focus has rested there for tipDelay.
type tips struct {
	areas []tipArea // of the last paint
	at    tipArea   // what the pointer or the focus is on
	since time.Time
	shown bool
	muted bool            // a press closed it
	quiet image.Rectangle // what was pressed: no tip until the pointer leaves
}

type tipArea struct {
	r    image.Rectangle
	text string
	keys string // the shortcut, after a tip of one line
	raw  bool
	side bool // about a row of a menu: the tip stands beside it
}

const (
	tipDelay = 500 * time.Millisecond
	tipWidth = 270
)

func (p painter) tip(r image.Rectangle, text string) {
	if text != "" {
		p.e.tips.areas = append(p.e.tips.areas, tipArea{r: r, text: text})
	}
}

// tipTarget is what a tip could be about now. Focus goes before the pointer.
func (e *studio) tipTarget() tipArea {
	if e.menu != nil {
		return e.menuTip()
	}
	if e.sheet != nil || e.closing != nil || e.game.host != nil || e.char.draft != nil || e.drag != nil || e.numbers.edit != nil || e.look != nil || e.access.inactive || e.painted.X == 0 {
		return tipArea{}
	}
	if e.access.focus != "" {
		if at := e.focusedControl(); at >= 0 {
			b := e.buttons[e.access.order[at]]
			return e.buttonTip(b)
		}
		return tipArea{}
	}
	for _, b := range e.buttons {
		if e.mouse.In(b.bounds) {
			if a := e.buttonTip(b); a.text != "" {
				return a
			}
			break // the place around it may have one
		}
	}
	for _, a := range slices.Backward(e.tips.areas) {
		if e.mouse.In(a.r) {
			return a
		}
	}
	return tipArea{}
}

// stepTip runs between frames. Only showing a tip and taking it away paint.
func (e *studio) stepTip(now time.Time, pressed bool) {
	t := &e.tips
	if e.painted.X == 0 { // the controls are out of date until the next paint
		t.muted = t.muted || pressed
		t.shown = t.shown && !pressed
		return
	}
	if !e.mouse.In(t.quiet) {
		t.quiet = image.Rectangle{}
	}
	if at := e.tipTarget(); at != t.at {
		// A repaint may change the text of the same control.
		if at.r != t.at.r {
			t.hide(e)
			t.since, t.muted = now, !at.r.Empty() && at.r == t.quiet
		}
		t.at = at
	}
	switch {
	case pressed:
		t.hide(e)
		t.muted = true
		if e.mouse.In(t.at.r) {
			t.quiet = t.at.r
		}
	case !t.shown && !t.muted && t.at.text != "" && now.Sub(t.since) >= tipDelay:
		t.shown = true
		e.painted = image.Point{}
	}
}

func (t *tips) hide(e *studio) {
	if t.shown {
		t.shown = false
		e.painted = image.Point{}
	}
}

// wrap breaks s into lines of at most width points.
func (p painter) wrap(s string, width int) []string {
	var lines []string
	s = p.say(s)
	p = p.own()
	for _, part := range strings.Split(s, "\n") {
		line := ""
		for _, w := range strings.Fields(part) {
			next := strings.TrimSpace(line + " " + w)
			if line != "" && p.width(next, theme.Small, false) > width {
				lines = append(lines, line)
				next = w
			}
			line = next
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// paintTip draws the tip in the top layer, under its control or above it.
func (e *studio) paintTip(p painter) {
	t := &e.tips
	if !t.shown || (e.menu != nil) != t.at.side || e.sheet != nil || e.char.draft != nil {
		return
	}
	p = p.named(t.at.raw)
	const step, margin = 17, 10
	title, body, ok := strings.Cut(t.at.text, "\n")
	if !ok {
		title, body = "", t.at.text
	}
	lines := p.wrap(body, tipWidth-2*margin)
	w, h := p.width(title, theme.Small, true), step*len(lines)+2*margin-4
	for _, l := range lines {
		w = max(w, p.own().width(l, theme.Small, false))
	}
	if title != "" {
		h += step + 2
	}
	if t.at.keys != "" {
		w += max(18, p.width(t.at.keys, theme.Caption, false)+10) + 10
	}
	w = min(tipWidth, w+2*margin+2)
	r := image.Rect(0, 0, w, h).Add(image.Pt(t.at.r.Min.X, t.at.r.Max.Y+6))
	if r.Max.Y > p.size.Y-4 {
		r = r.Add(image.Pt(0, t.at.r.Min.Y-6-h-r.Min.Y))
	}
	if t.at.side {
		r = image.Rect(0, 0, w, h).Add(image.Pt(t.at.r.Max.X+10, min(t.at.r.Min.Y, p.size.Y-4-h)))
		if r.Max.X > p.size.X-4 {
			r = r.Add(image.Pt(t.at.r.Min.X-10-r.Max.X, 0))
		}
	}
	r = r.Add(image.Pt(max(4, min(r.Min.X, p.size.X-4-w))-r.Min.X, max(4, r.Min.Y)-r.Min.Y))
	p.box(r.Inset(-1), 6, theme.Edge, theme.Edge)
	p.box(r, 5, theme.Raised, theme.Bevel)
	x, y, end := r.Min.X+margin, r.Min.Y+margin-2, r.Max.X-margin+2
	if t.at.keys != "" {
		p.keycap(end, y+step/2, t.at.keys, theme.Soft, theme.Quiet)
	}
	if title != "" {
		p.text(image.Rect(x, y, end, y+step), title, theme.Small, theme.Bright, true)
		y += step + 2
	}
	p = p.own()
	for _, l := range lines {
		p.text(image.Rect(x, y, end, y+step), l, theme.Small, theme.Soft, false)
		y += step
	}
}
