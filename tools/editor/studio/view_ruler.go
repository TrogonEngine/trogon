package studio

import (
	"errors"
	"fmt"
	"image"

	"github.com/go-gl/mathgl/mgl32"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A ruler measures between two points of the 3D view. It changes nothing.
type ruler struct {
	probe   *navigationView
	on      bool
	points  int // that are set: 0, 1 or 2
	a, b    vec
	over    bool // b follows the pointer and has a place
	overlay string
}

func (e *studio) canMeasure() error {
	switch {
	case e.play != nil:
		return errors.New("stop Play first")
	case !e.canLook():
		return errors.New("needs the 3D view")
	}
	return nil
}

func (e *studio) toggleRuler() {
	on := !e.ruler.on
	e.ruler = ruler{on: on}
	e.status = "Ruler    /    Click two points. Esc ends"
	if !on {
		e.status = "Ruler is put away"
	}
	e.redraw()
}

func (e *studio) rulerShown() bool {
	return e.ruler.on && !e.flat && e.play == nil && e.canLook() && e.conflict == nil
}

// rulerClick sets the first or the second point; a third click starts over.
func (e *studio) rulerClick(pt image.Point) bool {
	if !e.rulerShown() || !pt.In(e.viewRect(e.size)) {
		return false
	}
	e.painted = image.Point{}
	at, ok := e.pointAt(pt)
	if !ok {
		e.status = "Ruler    /    There is nothing to measure here"
		return true
	}
	u := &e.ruler
	if u.points != 1 {
		u.a, u.b, u.points, u.over = at, at, 1, false
		if u.probe != nil {
			e.redraw()
		}
		return true
	}
	u.b, u.points, u.over = at, 2, true
	if u.probe != nil {
		e.probePath()
		return true
	}
	e.status = "Ruler    /    " + u.text()
	return true
}

func (e *studio) rulerMove(pt image.Point) {
	u := &e.ruler
	if u.points != 1 || !e.rulerShown() || e.look != nil {
		return
	}
	at, ok := e.pointAt(pt)
	if ok && at != u.b || ok != u.over {
		if ok {
			u.b = at
		}
		u.over = ok
		e.painted = image.Point{}
	}
}

func (u *ruler) text() string {
	d := u.b.Sub(u.a)
	return fmt.Sprintf("%.2f m    /    X %.2f   Y %.2f   Z %.2f", d.Len(), mgl32.Abs(d[0]), mgl32.Abs(d[1]), mgl32.Abs(d[2]))
}

func (e *studio) paintRuler(p painter) {
	u := &e.ruler
	if !e.rulerShown() || u.points == 0 {
		return
	}
	vp := e.viewRect(p.size)
	g := e.viewFrame(vp)
	fill := func(r image.Rectangle, col uint32) {
		if r = r.Intersect(vp); !r.Empty() {
			p.fill(r, col)
		}
	}
	forward, near := e.view.forward(), e.view.clip()
	seen := func(at vec) bool { return at.Sub(g.eye).Dot(forward) > near }
	if !seen(u.a) || u.over && !seen(u.b) {
		return
	}
	a := g.project(u.a)
	dot := func(at image.Point) {
		if r := (image.Rectangle{Min: at, Max: at}).Inset(-4); r.In(vp) {
			p.box(r, 4, theme.Orange, theme.Edge)
		}
	}
	if !u.over {
		dot(a)
		return
	}
	b := g.project(u.b)
	if e.navVisible() {
		dot(a)
		dot(b)
		return
	}
	strokeSegment(fill, vp, a, b, 2, theme.Edge)
	strokeSegment(fill, vp, a, b, 1, theme.Orange)
	dot(a)
	dot(b)
	d := u.b.Sub(u.a)
	lines := [2]string{fmt.Sprintf("%.2f m", d.Len()), fmt.Sprintf("X %.2f   Y %.2f   Z %.2f", mgl32.Abs(d[0]), mgl32.Abs(d[1]), mgl32.Abs(d[2]))}
	w := max(p.width(lines[0], theme.Body, true), p.width(lines[1], theme.Small, false)) + 20
	at := image.Pt((a.X+b.X)/2+12, (a.Y+b.Y)/2+12)
	at.X, at.Y = max(vp.Min.X+4, min(at.X, vp.Max.X-w-4)), max(vp.Min.Y+4, min(at.Y, vp.Max.Y-50))
	r := image.Rect(at.X, at.Y, at.X+w, at.Y+46)
	if e.gpu != nil {
		e.gpu.top = len(e.gpu.ops)
	}
	p.box(r, 5, theme.Rail, theme.Bevel)
	p.text(image.Rect(r.Min.X+10, r.Min.Y+3, r.Max.X, r.Min.Y+24), lines[0], theme.Body, theme.Bright, true)
	p.text(image.Rect(r.Min.X+10, r.Min.Y+23, r.Max.X, r.Max.Y-3), lines[1], theme.Small, theme.Soft, false)
}
