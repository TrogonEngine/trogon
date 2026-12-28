package studio

import (
	"image"
	"uuid"

	theme "github.com/trogonengine/ui/style/studio"
)

// Corners within this many points of each other join.
const cornerReach = 12

// cornerSnap moves what is dragged so that one of its corners, or the middle
// of one of its edges, lies on one of another object.
type cornerSnap struct {
	own    []vec // of the dragged objects, before the drag
	others []vec
	at     vec // where they met, for the mark
	on     bool
}

// corners are the eight corners of the box of n and the middles of its edges.
func (v *viewport) corners(n *node) []vec {
	return v.solid(n).points()
}

func (e *studio) newCornerSnap(t *transformEdit) *cornerSnap {
	// Ctrl can ask for this in the middle of a drag, when the preview has
	// moved the objects. The drag shows them again after it.
	for i := range t.roots {
		t.roots[i].to = t.roots[i].from
	}
	t.show(e.nodes)
	c := &cornerSnap{}
	for i := range e.nodes {
		n := &e.nodes[i]
		if n.land != nil || n.hidden || n.holds && n.mesh.Mesh == (uuid.UUID{}) || n.mesh.Mesh == (uuid.UUID{}) {
			continue
		}
		if j, ok := t.byID[n.id]; ok && j >= 0 {
			c.own = append(c.own, e.view.corners(n)...)
		} else if len(c.others) < 4000 {
			c.others = append(c.others, e.view.corners(n)...)
		}
	}
	return c
}

// pull corrects a move by delta. allowed says which way the handle can go.
func (c *cornerSnap) pull(g gizmoFrame, delta vec, allowed func(vec) vec) vec {
	c.on = false
	best := cornerReach * cornerReach
	out := delta
	type spot struct {
		at vec
		px image.Point
	}
	// In sight only: what is behind the eye has no place in the picture.
	near := func(p vec) (spot, bool) {
		at := g.project(p)
		return spot{p, at}, -g.inverse.Rotate(p.Sub(g.eye))[2] > .01 && at.In(g.viewport)
	}
	var others []spot
	for _, p := range c.others {
		if s, ok := near(p); ok {
			others = append(others, s)
		}
	}
	for _, p := range c.own {
		s, ok := near(p.Add(delta))
		if !ok {
			continue
		}
		for _, o := range others {
			d := o.px.Sub(s.px)
			if far := d.X*d.X + d.Y*d.Y; far < best {
				next := delta.Add(allowed(o.at.Sub(s.at)))
				end := g.project(p.Add(next)).Sub(o.px)
				if end.X*end.X+end.Y*end.Y > 4 {
					continue // the handle cannot go there
				}
				best, out, c.at, c.on = far, next, o.at, true
			}
		}
	}
	return out
}

func (e *studio) paintCornerSnap(p painter) {
	d := e.typedTransform()
	if d == nil || d.corners == nil || !d.corners.on {
		return
	}
	at := d.frame.project(d.corners.at)
	if r := (image.Rectangle{Min: at, Max: at}).Inset(-6); r.In(d.frame.viewport) {
		outline(p.fill, r, theme.Orange, 2)
	}
}

// snapMenu sets what a drag lands on.
func (e *studio) snapMenu(at image.Point) {
	set := func(fn func(*Settings)) func() {
		return func() {
			s := e.personal()
			fn(&s)
			e.change(s)
		}
	}
	o := e.options()
	items := []popupItem{
		{action{label: "Snap to steps", icon: "grid-snap", mark: o.GridSnap}, set(func(s *Settings) { s.GridSnap = !o.GridSnap })},
		{action{label: "Snap to corners of objects", icon: "selection", mark: o.SnapObjects}, set(func(s *Settings) { s.SnapObjects = !o.SnapObjects })},
	}
	step := o.SnapCM
	if step == 0 {
		step = o.MoveCM
	}
	for i, cm := range []int{1, 5, 10, 25, 50, 100, 200} {
		items = append(items, popupItem{action{label: "Move by " + units(" cm", "")(cm), icon: "move-tool", mark: cm == step, rule: i == 0}, set(func(s *Settings) { s.SnapCM, s.GridSnap = cm, true })})
	}
	for i, deg := range turnSteps {
		items = append(items, popupItem{action{label: "Turn by " + units("°", "")(deg), icon: "rotate-tool", mark: deg == o.TurnDegrees, rule: i == 0}, set(func(s *Settings) { s.TurnDegrees, s.GridSnap = deg, true })})
	}
	e.showMenu("Snapping", at, items)
}
