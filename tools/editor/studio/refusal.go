package studio

import (
	"image"
	"strings"
	"time"

	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A refusalNote says near the pointer why an action did not work. The status line
// says it too, but it is far from where the person looks.
type refusalNote struct {
	acted time.Time // the last press of a key or a button
	at    image.Point
	text  string
	since time.Time
}

const (
	refusalSoon = time.Second // after a press: later failures are not about it
	refusalTime = 4 * time.Second
	refusalWide = 300
)

func (e *studio) refuse(err error) {
	r := &e.refusal
	if time.Since(r.acted) > refusalSoon || e.sheet != nil || e.panelOpen || e.closing != nil || e.conflict != nil || e.game.host != nil {
		return
	}
	r.at, r.since = e.mouse, time.Now()
	r.text = sentence(errorText(strings.ReplaceAll(err.Error(), "    /    ", ": ")))
}

// stepRefusal runs between frames.
func (e *studio) stepRefusal(now time.Time) {
	if r := &e.refusal; r.text != "" && now.Sub(r.since) > refusalTime {
		r.text = ""
		e.painted = image.Point{}
	}
}

// act notes a press. It takes the last refusal away.
func (e *studio) act() {
	e.refusal.acted = time.Now()
	if e.refusal.text != "" {
		e.refusal.text = ""
		e.painted = image.Point{}
	}
}

func (e *studio) paintRefusal(p painter) {
	n := &e.refusal
	if n.text == "" || e.menu != nil || e.sheet != nil || e.tips.shown {
		return
	}
	lines := p.wrap(n.text, refusalWide)
	if len(lines) > 5 {
		lines = append(lines[:4], strings.Join(lines[4:], " "))
	}
	p = p.own()
	w := 0
	for _, l := range lines {
		w = max(w, min(refusalWide, p.width(l, theme.Small, false)))
	}
	r := image.Rect(0, 0, w+44, 17*len(lines)+16).Add(n.at.Add(image.Pt(14, 20)))
	if r.Max.Y > p.size.Y-footH-4 {
		r = r.Add(image.Pt(0, n.at.Y-12-r.Max.Y))
	}
	r = r.Add(image.Pt(max(4, min(r.Min.X, p.size.X-4-r.Dx()))-r.Min.X, max(4, r.Min.Y)-r.Min.Y))
	p.box(r.Inset(-1), 6, theme.Edge, theme.Edge)
	p.box(r, 5, theme.Raised, theme.Warn)
	p.icon("warning", r.Min.X+17, r.Min.Y+16, 14, theme.Warn)
	for i, l := range lines {
		p.text(image.Rect(r.Min.X+32, r.Min.Y+8+17*i, r.Max.X-8, r.Min.Y+25+17*i), l, theme.Small, theme.Bright, false)
	}
}
