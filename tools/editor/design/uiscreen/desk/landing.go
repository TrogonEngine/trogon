package desk

import (
	"math"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
)

// A landing is where a dragged widget would go. Paths and indexes are those
// of the file before the drop.
type landing struct {
	to    screen.Path
	index int
	free  bool           // the container places its children by x and y
	line  geometry.Rect  // shows the place among others, on the screen
	spot  geometry.Point // in a free container, from its corner
	say   string
}

func snap(v float32) float32 {
	return float32(math.Round(float64(v)/designer.Grid)) * designer.Grid
}

func snapUp(v float32) float32 {
	return float32(math.Ceil(float64(v)/designer.Grid)) * designer.Grid
}

// deepest returns the innermost widget at a point, looking through those that
// are being dragged.
func (d *Desk) deepest(p geometry.Point, but []screen.Path) screen.Path {
	f := d.ed.File()
	if f == nil {
		return nil
	}
	var find func(n *screen.Node, at screen.Path) screen.Path
	find = func(n *screen.Node, at screen.Path) screen.Path {
		for _, b := range but {
			if within(at, b) {
				return nil
			}
		}
		if len(at) > 0 && d.ownLock(at) {
			return nil // the pointer goes through it
		}
		kids := n.Kids()
		for i := len(kids) - 1; i >= 0; i-- {
			if d.isEffect(kids[i]) {
				continue
			}
			if found := find(kids[i], append(at[:len(at):len(at)], i)); found != nil {
				return found
			}
		}
		if d.ed.Rect(n).Contains(p) {
			return at
		}
		return nil
	}
	return find(f.Root, screen.Path{})
}

// across reports whether the next child of a container stands beside the last
// one, and whether there are several rows of them.
func (d *Desk) across(n *screen.Node) (across, rows bool) {
	switch n.Type {
	case "AutoGrid", "Grid", "Wrap":
		return true, true
	case "Row":
		return d.ed.PropertyValue(n, "direction").Text != "vertical", d.ed.PropertyValue(n, "wrap").Text == "true"
	}
	return d.ed.PropertyValue(n, "direction").Text == "horizontal", false
}

// land finds the container at a point that takes a widget. Near the edge of a
// container the place is beside it and not inside, so that both can be
// reached. scale is that of the canvas.
func (d *Desk) land(p geometry.Point, but []screen.Path, scale float32) *landing {
	f := d.ed.File()
	at := d.deepest(p, but)
	if at == nil {
		return nil
	}
	for ; ; at = at[:len(at)-1] {
		n := f.At(at)
		if d.takes(n) && !(len(at) > 0 && d.atEdge(f.At(at[:len(at)-1]), n, p, scale)) {
			break
		}
		if len(at) == 0 {
			return nil
		}
	}
	to := f.At(at)
	l := &landing{to: at, free: freeIn(to.Type)}
	r := d.ed.Rect(to)
	if l.free {
		l.index, l.spot = len(to.Kids()), p.Sub(r.Min)
		l.say = "Inside " + d.caption(to)
		return l
	}
	d.among(l, to, p, but, scale)
	return l
}

// atEdge reports whether a point on a container means the place beside it.
func (d *Desk) atEdge(parent, n *screen.Node, p geometry.Point, scale float32) bool {
	if !d.takes(parent) || freeIn(parent.Type) {
		return false
	}
	r := d.ed.Rect(n)
	if across, _ := d.across(parent); across {
		edge := min(8/scale, r.Width()/4)
		return p.X < r.Min.X+edge || p.X > r.Max.X-edge
	}
	edge := min(8/scale, r.Height()/4)
	return p.Y < r.Min.Y+edge || p.Y > r.Max.Y-edge
}

// among finds the place between the children of a container.
func (d *Desk) among(l *landing, to *screen.Node, p geometry.Point, but []screen.Path, scale float32) {
	across, rows := d.across(to)
	type kid struct {
		index int
		rect  geometry.Rect
		node  *screen.Node
	}
	var kids []kid // those that stay
	all := to.Kids()
	for i, n := range all {
		path := append(l.to[:len(l.to):len(l.to)], i)
		dragged := false
		for _, b := range but {
			dragged = dragged || within(path, b)
		}
		if !dragged {
			kids = append(kids, kid{i, d.ed.Rect(n), n})
		}
	}
	r, thick := d.ed.Rect(to), 3/scale
	name := d.caption(to)
	if len(kids) == 0 {
		l.say = "Inside " + name
		if across {
			l.line = geometry.NewRect(r.Min.X+4, r.Min.Y+4, thick, max(thick, r.Height()-8))
		} else {
			l.line = geometry.NewRect(r.Min.X+4, r.Min.Y+4, max(thick, r.Width()-8), thick)
		}
		return
	}
	k := 0
	for ; k < len(kids); k++ {
		b := kids[k].rect
		if across {
			if rows && p.Y < b.Min.Y || (!rows || p.Y <= b.Max.Y) && p.X < b.Center().X {
				break
			}
		} else if p.Y < b.Center().Y {
			break
		}
	}
	if k == len(kids) {
		l.index = len(all)
		l.say = "In " + name + ", after " + d.caption(kids[k-1].node)
	} else {
		l.index = kids[k].index
		l.say = "In " + name + ", before " + d.caption(kids[k].node)
	}
	// The line stands in the middle of the gap, or just outside at the ends.
	sameRow := k > 0 && k < len(kids) && kids[k-1].rect.Max.Y > kids[k].rect.Min.Y
	if across {
		var x float32
		b := kids[min(k, len(kids)-1)].rect
		switch {
		case sameRow:
			x = (kids[k-1].rect.Max.X + b.Min.X) / 2
		case k < len(kids):
			x = b.Min.X - 3/scale
		default:
			x = b.Max.X + 3/scale
		}
		l.line = geometry.NewRect(x-thick/2, b.Min.Y, thick, b.Height())
		return
	}
	var y float32
	switch {
	case k == 0:
		y = kids[0].rect.Min.Y - 3/scale
	case k == len(kids):
		y = kids[k-1].rect.Max.Y + 3/scale
	default:
		y = (kids[k-1].rect.Max.Y + kids[k].rect.Min.Y) / 2
	}
	l.line = geometry.NewRect(r.Min.X, y-thick/2, r.Width(), thick)
}

// words is a text on the screen.
type words struct {
	rect geometry.Rect
	name string
}

// texts returns the widgets that show a text, without those in some paths.
func (d *Desk) texts(but []screen.Path) []words {
	return d.textsIn(func(p screen.Path) bool {
		for _, b := range but {
			if within(p, b) {
				return false
			}
		}
		return true
	})
}

func (d *Desk) textsIn(want func(screen.Path) bool) []words {
	f := d.ed.File()
	if f == nil {
		return nil
	}
	var all []words
	var walk func(n *screen.Node, p screen.Path)
	walk = func(n *screen.Node, p screen.Path) {
		if s := d.textOf(n); s != "" && want(p) && !d.isEffect(n) && d.ed.PropertyValue(n, "visible").Text != "false" {
			if r := d.ed.Rect(n); !r.IsEmpty() {
				all = append(all, words{r, d.caption(n)})
			}
		}
		for i, kid := range n.Kids() {
			walk(kid, append(p[:len(p):len(p)], i))
		}
	}
	walk(f.Root, screen.Path{})
	return all
}

func overlaps(a, b geometry.Rect) bool {
	// A shared edge is no overlap, and neither is a hair of rounding.
	return min(a.Max.X, b.Max.X)-max(a.Min.X, b.Min.X) > 1 && min(a.Max.Y, b.Max.Y)-max(a.Min.Y, b.Min.Y) > 1
}

// clash is a text that covers another one.
type clash struct {
	at        geometry.Rect
	top, over string
}

// clashes returns the texts of some widgets that cover other texts. by is how
// far those widgets are from where they stand now.
func (d *Desk) clashes(paths []screen.Path, by geometry.Point) []clash {
	mine := d.textsIn(func(p screen.Path) bool {
		for _, b := range paths {
			if within(p, b) {
				return true
			}
		}
		return false
	})
	if len(mine) == 0 {
		return nil
	}
	var all []clash
	for _, o := range d.texts(paths) {
		for _, m := range mine {
			r := m.rect.Translate(by)
			if overlaps(r, o.rect) {
				all = append(all, clash{geometry.Rect{
					Min: geometry.Pt(max(r.Min.X, o.rect.Min.X), max(r.Min.Y, o.rect.Min.Y)),
					Max: geometry.Pt(min(r.Max.X, o.rect.Max.X), min(r.Max.Y, o.rect.Max.Y)),
				}, m.name, o.name})
			}
		}
	}
	return all
}

// warnClash says so below the canvas if a selected text covers another one.
func (d *Desk) warnClash() {
	if all := d.clashes(d.Paths(), geometry.Point{}); len(all) > 0 {
		d.ed.Say(all[0].top + " covers " + all[0].over + ". Drag it away, or press Ctrl+Z.")
	}
}
