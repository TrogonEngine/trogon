package desk

import (
	"fmt"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// PickKind is what a list of choices is about.
type PickKind int

// The kinds of a Pick.
const (
	PickPicture   PickKind = iota + 1 // a file, from the folder of the screen
	PickAction                        // the name of an action
	PickColor                         // a name of the look, or "#rrggbb"
	PickTextStyle                     // a name of the look
)

// Pick asks for the value of a property of the selected widgets.
type Pick struct {
	Kind  PickKind
	Prop  string
	Value string // now, or "" for none
	// Set gives the widgets a value, and "" takes it away.
	Set func(value string) error
}

func pickKind(p screen.Prop) PickKind {
	switch {
	case p.Name == "source" && p.Kind == screen.KindText:
		return PickPicture
	case p.Kind == screen.KindAction:
		return PickAction
	case p.Kind == screen.KindColor:
		return PickColor
	}
	return 0
}

var pickTips = map[PickKind]string{PickPicture: "Choose a picture", PickAction: "Choose what it does", PickColor: "Choose a colour"}

// pickButton opens the list for a property. It stands beside the field, which
// takes a value that is not in the list.
func (s style) pickButton(d *Desk, p screen.Prop, kind PickKind) widget.Widget {
	var b *button.Widget
	b = button.New(button.Text(fmt.Sprintf("%s: %s", pickTips[kind], nameOf(p.Name))), button.PainterOpt(arrowPainter{s}), button.OnClick(func() {
		var now string
		if n := d.ed.Selected(); n != nil {
			now = d.ed.PropertyValue(n, p.Name).Text
		}
		d.cfg.Pick(Pick{Kind: kind, Prop: p.Name, Value: now, Set: func(value string) error { return d.Set(p.Name, pickValue(kind, value)) }}, below(b))
	}))
	return primitives.Sized(s.tip(b, pickTips[kind], popover.Bottom), primitives.Fixed(26), primitives.Fixed(rowHeight))
}

func pickValue(kind PickKind, text string) screen.Value {
	switch {
	case text == "":
		return screen.Value{}
	case kind == PickPicture, text[0] == '#':
		return screen.StringValue(text)
	}
	return screen.NameValue(text)
}

// below is where a menu of a button opens, in the window.
func below(w interface{ ScreenBounds() geometry.Rect }) geometry.Point {
	r := w.ScreenBounds()
	return geometry.Pt(r.Min.X, r.Max.Y+2)
}

// arrowPainter draws a button as the end of a drop-down list.
type arrowPainter struct{ s style }

func (arrowPainter) ButtonHeight(button.Size) float32         { return rowHeight }
func (arrowPainter) ButtonPadding(button.Size) (x, y float32) { return 0, 0 }
func (arrowPainter) ButtonFontSize(button.Size) float32       { return rowFont }
func (arrowPainter) ButtonRadius() float32                    { return 4 }

func (p arrowPainter) PaintButton(c widget.Canvas, st button.PaintState) {
	b, on := st.Bounds, p.s.color("onSurface")
	back := on.WithAlpha(.06)
	if st.Hovered || st.Pressed {
		back = on.WithAlpha(.14)
	}
	c.DrawRoundRect(b, back, 4)
	line := on.WithAlpha(.2)
	if st.Focused {
		line = p.s.accent()
	}
	c.StrokeRoundRect(b, line, 4, 1)
	at := b.Center()
	c.DrawLine(at.Add(geometry.Pt(-4, -2)), at.Add(geometry.Pt(0, 2)), on.WithAlpha(.8), 1.5)
	c.DrawLine(at.Add(geometry.Pt(0, 2)), at.Add(geometry.Pt(4, -2)), on.WithAlpha(.8), 1.5)
}
