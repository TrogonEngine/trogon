package screen

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func viewBox(a *Args) geometry.Size {
	if v := a.Numbers("viewBox"); len(v) == 2 && v[0] > 0 && v[1] > 0 {
		return geometry.Sz(v[0], v[1])
	}
	return geometry.Sz(100, 100)
}

// shapeSize is the size of a Shape. One that has only a width or only a
// height keeps its proportions.
func shapeSize(a *Args) geometry.Size {
	if v := a.Numbers("viewBox"); a.Has("viewBox") && (len(v) != 2 || !(v[0] > 0 && v[1] > 0)) {
		a.Failf("viewBox", "viewBox takes a width and a height, such as [200, 40]")
	}
	if !a.Has("path") {
		a.Failf("", "a Shape needs a path")
	} else if err := primitives.CheckPath(a.String("path")); err != nil {
		a.Failf("path", "%v", err)
	}
	size := viewBox(a)
	width, height := a.Number("width", 0), a.Number("height", 0)
	switch {
	case width > 0 && !a.Has("height"):
		return geometry.Sz(width, width*size.Height/size.Width)
	case height > 0 && !a.Has("width"):
		return geometry.Sz(height*size.Width/size.Height, height)
	}
	return size
}

func drawShape(p *Painting) {
	color, ok := p.Color("color")
	if !ok {
		if color, ok = p.Look().Colors["onSurface"]; !ok {
			color = widget.ColorWhite
		}
	}
	s := primitives.Shape{
		Path: p.String("path"), ViewBox: viewBox(p.Args), Line: p.Number("line", 0), Flat: p.Bool("flat", false), Turn: p.Number("turn", 0),
	}
	if p.Has("value") {
		s.Value = p.Number("value", 1)
		from := 0
		if s.Line == 0 {
			from = 1
		}
		s.From = primitives.ShapeFromStart + primitives.ShapeFrom(p.Choice("from", from)) //nolint:gosec // one of five
	}
	if p.Has("value") && p.Has("low") && s.Value <= p.Number("low", 0) {
		if color, ok = p.Color("lowColor"); !ok {
			color = p.Look().Colors["error"]
		}
	}
	s.Color = color
	_ = primitives.DrawShape(p.Canvas, p.Bounds, s) // shapeSize has reported a mistake
}
