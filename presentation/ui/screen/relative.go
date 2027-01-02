package screen

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

const autoLayoutGroup = "Auto layout"

func relativeType() *Type {
	return &Type{Name: "Relative", Group: autoLayoutGroup, Children: ManyChildren, relative: true,
		Example: `Relative { width: fill; height: fill; gap: 8 }`,
		Doc:     "Position children against a parent anchor or named siblings on either axis.",
		Props:   boxProps, New: newRelative}
}

type placement struct {
	node *Node
	id   string
	axes [2]relation
}

type relation struct {
	name      string
	alignment int
	offset    float32
}

func (a *Args) recordPlacement(p *placement, n *Node) {
	if p == nil || p.node != n {
		if a.Has("xTarget") || a.Has("yTarget") || a.Has("xAlign") || a.Has("yAlign") {
			a.Failf("", "sibling placement needs a Relative parent")
		}
		return
	}
	p.id = a.String("id")
	for i, axis := range []string{"x", "y"} {
		p.axes[i] = relation{a.String(axis + "Target"), a.Choice(axis+"Align", 0), a.Number(axis, 0)}
	}
}

type link struct {
	child, target int
	alignment     int
	offset        float32
}

type relative struct {
	*primitives.BoxWidget
	links [2][]link
}

func newRelative(a *Args) widget.Widget {
	r := &relative{BoxWidget: box(a, primitives.Stack(a.Children...))}
	r.SetSelf(r)
	names := make(map[string]int)
	for i, p := range a.positions {
		if p.id != "" {
			names[p.id] = i
		}
	}
	for axis := range r.links {
		r.links[axis] = a.orderLinks(axis, names)
	}
	return r
}

// Resolve each axis independently. A horizontal link from A to B and a
// vertical link from B to A do not form a cycle. Keep the drawing order.
func (a *Args) orderLinks(axis int, names map[string]int) []link {
	var links []link
	status := make([]uint8, len(a.positions))
	var visit func(int)
	visit = func(i int) {
		pos := a.positions[i]
		ref := pos.axes[axis]
		if ref.name == "" || status[i] == 2 {
			return
		}
		if status[i] == 1 {
			a.b.failf(a.in, pos.node.Pos, "cyclic sibling placement at %s", ref.name)
			return
		}
		target, ok := names[ref.name]
		if !ok {
			a.b.failf(a.in, pos.node.Pos, "no sibling with id %s in this Relative", ref.name)
			return
		}
		status[i] = 1
		visit(target)
		status[i] = 2
		offset := ref.offset
		if ref.alignment < 2 {
			gap := a.Number("gap", 0)
			if ref.alignment == 1 {
				gap = -gap
			}
			offset += gap
		}
		links = append(links, link{i, target, ref.alignment, offset})
	}
	for i := range a.positions {
		visit(i)
	}
	return links
}

func (l link) start(minimum, maximum, size float32) float32 {
	switch l.alignment {
	case 1:
		return minimum - size + l.offset
	case 2:
		return minimum + l.offset
	case 3:
		return (minimum+maximum-size)/2 + l.offset
	case 4:
		return maximum - size + l.offset
	default:
		return maximum + l.offset
	}
}

type placedWidget interface {
	Bounds() geometry.Rect
	SetBounds(geometry.Rect)
}

func (r *relative) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	size := r.BoxWidget.Layout(ctx, c)
	children := r.Children()
	for axis, links := range r.links {
		for _, l := range links {
			child := children[l.child].(placedWidget)
			b := child.Bounds()
			target := children[l.target].(placedWidget).Bounds()
			if b.IsEmpty() || target.IsEmpty() {
				continue
			} // use the parent anchor when hidden
			at := b.Min
			if axis == 0 {
				at.X = l.start(target.Min.X, target.Max.X, b.Width())
			} else {
				at.Y = l.start(target.Min.Y, target.Max.Y, b.Height())
			}
			child.SetBounds(geometry.FromPointSize(at, b.Size()))
		}
	}
	return size
}
