package screen

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/core/crosshair"
	"github.com/trogonengine/trogon/presentation/ui/core/gauge"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Part is how the user has arranged a child of a Hud. The zero value is as
// the file has it.
type Part struct {
	// Anchor is one of [Anchors], or "" for the place in the file.
	Anchor string `json:"anchor,omitempty"`
	// X and Y are the offset from the anchor, as x and y are in a file. They
	// count only with an Anchor. Parts without an offset stand in a column.
	X float32 `json:"x,omitempty"`
	Y float32 `json:"y,omitempty"`
	// Shape replaces the shape of the Gauges and the direction of the Lists
	// in the part. Those that do not have it stay as they are.
	Shape string `json:"shape,omitempty"`
	// Scale is how large the part is, from 0.5 to 2, and Opacity is from 0.1
	// to 1. 0 is 1 for both.
	Scale   float32 `json:"scale,omitempty"`
	Opacity float32 `json:"opacity,omitempty"`
	// Color replaces the color of the Gauges and Crosshairs in the part, and of
	// the widgets of the program that have one, but not the one of a low
	// value. It is written as "#rrggbb".
	Color string `json:"color,omitempty"`
	Show  Show   `json:"show,omitempty"`
}

// Validate returns what is wrong with the part, such as in a save that
// somebody has changed. A shape that the part does not have is no mistake.
func (p Part) Validate() error {
	var errs []error
	if p.Anchor != "" && !slices.Contains(anchors, p.Anchor) {
		errs = append(errs, fmt.Errorf("there is no anchor %q%s", p.Anchor, near(p.Anchor, anchors)))
	}
	if far := func(v float32) bool { return !(math.Abs(float64(v)) <= 1e5) }; far(p.X) || far(p.Y) {
		errs = append(errs, fmt.Errorf("it cannot be at %v, %v", p.X, p.Y))
	}
	if p.Scale != 0 && !(p.Scale >= .5 && p.Scale <= 2) {
		errs = append(errs, fmt.Errorf("the scale is from 0.5 to 2, not %v", p.Scale))
	}
	if p.Opacity != 0 && !(p.Opacity >= .1 && p.Opacity <= 1) {
		errs = append(errs, fmt.Errorf("the opacity is from 0.1 to 1, not %v", p.Opacity))
	}
	if _, ok := parseColor(p.Color); p.Color != "" && !ok {
		errs = append(errs, fmt.Errorf("the color %q is not like #ff8800", p.Color))
	}
	if p.Show != ShowDefault && p.Show != ShowAlways && p.Show != ShowNever {
		errs = append(errs, fmt.Errorf("show is always, never or empty, not %q", p.Show))
	}
	return errors.Join(errs...)
}

// Show is when a part of a Hud shows.
type Show string

// Values of Show.
const (
	ShowDefault Show = "" // when the program wants it
	ShowAlways  Show = "always"
	ShowNever   Show = "never"
)

// Parts are the arranged parts of a Hud by id.
type Parts = map[string]Part

// Anchors returns the names of the anchors, row by row.
func Anchors() []string { return slices.Clone(anchors) }

// HudPart is a child of a Hud that the user can arrange, as it has an id.
type HudPart struct {
	ID     string
	File   Part     // what the file says
	Shapes []string // that it can have; nil if it has only one
	// Colored is whether Part.Color does something.
	Colored bool

	// Widget is the part in its place, and Hud what it is in.
	Widget widget.Widget
	Hud    *primitives.BoxWidget
}

// Parts returns the parts of the Huds in the screen.
func (v *View) Parts() []HudPart {
	all := make([]HudPart, len(v.parts))
	for i, p := range v.parts {
		all[i] = *p
	}
	return all
}

// hudPart is the part of a Hud that a node is in.
type hudPart struct {
	*HudPart
	node *Node
}

// partOf returns the part that a child of a Hud is, or nil if it has no id.
func (b *builder) partOf(kid *Node, s *scope) *hudPart {
	id := kid.Get("id")
	if id.Kind != Name || s.row {
		return nil
	}
	p := &HudPart{ID: s.ids + id.Text}
	b.view.parts = append(b.view.parts, p)
	return &hudPart{p, kid}
}

// zoom makes the size and the opacity of a part follow what the user has
// chosen.
func (b *builder) zoom(p *hudPart, w widget.Widget) widget.Widget {
	return primitives.Zoomed(w).Signal(mapSignal(b.Data.Parts, func(all Parts) primitives.Zoom {
		return primitives.Zoom{Scale: cmp.Or(all[p.ID].Scale, 1), Opacity: cmp.Or(all[p.ID].Opacity, 1)}
	}))
}

// PartColor returns the color of a property, or def, for a widget that
// [Type.New] makes. In a Hud, the user can replace it. A [Type.Draw] does not
// need it.
func (a *Args) PartColor(prop string, def widget.Color) state.ReadonlySignal[widget.Color] {
	own, ok := a.LiveColor(prop)
	if !ok {
		own = state.NewSignal(def)
	}
	p := a.in.part
	if p == nil || a.b.Data.Parts == nil {
		return own
	}
	p.Colored = true
	return both(own, a.b.Data.Parts, func(own widget.Color, all Parts) widget.Color {
		if c, ok := parseColor(all[p.ID].Color); ok {
			return c
		}
		return own
	})
}

// arrange makes a part follow what the user has chosen.
func (b *builder) arrange(p *hudPart, w *primitives.SizedWidget, a *Args) {
	file := primitives.Place{Anchor: choice[primitives.Anchor](a, "anchor"), Offset: geometry.Pt(a.Number("x", 0), a.Number("y", 0))}
	p.File = Part{Anchor: anchors[file.Anchor], X: file.Offset.X, Y: file.Offset.Y, Shape: p.File.Shape}
	p.Widget = w
	if b.Data.Parts == nil {
		return
	}
	w.PlaceSignal(mapSignal(b.Data.Parts, func(all Parts) primitives.Place {
		part := all[p.ID]
		i := slices.Index(anchors, part.Anchor)
		if i < 0 {
			return file
		}
		return primitives.Place{Anchor: primitives.Anchor(i), Offset: geometry.Pt(part.X, part.Y)} //nolint:gosec // less than 9
	}))
	w.ShowSignal(both(a.LiveBool("visible", true), b.Data.Parts, func(visible bool, all Parts) bool {
		switch all[p.ID].Show {
		case ShowAlways:
			return true
		case ShowNever:
			return false
		}
		return visible
	}))
}

// PartShape returns the position of a choice, of which the first one is the
// default, for a widget that [Type.New] makes. In a Hud, the user can replace
// it. A [Type.Draw] does not need it.
func (a *Args) PartShape(prop string) state.ReadonlySignal[int] {
	own, p := a.Choice(prop, 0), a.in.part
	if p == nil {
		return state.NewSignal(own)
	}
	choices := a.b.Library.types[a.node.Type].prop(prop).Choices
	if p.Shapes == nil {
		p.Shapes, p.File.Shape = choices, choices[own]
	}
	if a.b.Data.Parts == nil {
		return state.NewSignal(own)
	}
	return mapSignal(a.b.Data.Parts, func(all Parts) int {
		if i := slices.Index(choices, all[p.ID].Shape); i >= 0 {
			return i
		}
		return own
	})
}

// shape is [Args.PartShape] as a type that counts the same way.
func shape[T ~uint8](a *Args, prop string) state.ReadonlySignal[T] {
	return mapSignal(a.PartShape(prop), func(i int) T { return T(i) })
}

// twoSignals is a signal made of two others.
type twoSignals[A, B, C any] struct {
	a  state.ReadonlySignal[A]
	b  state.ReadonlySignal[B]
	to func(A, B) C
}

func both[A, B, C any](a state.ReadonlySignal[A], b state.ReadonlySignal[B], to func(A, B) C) state.ReadonlySignal[C] {
	return twoSignals[A, B, C]{a, b, to}
}

func (s twoSignals[A, B, C]) Get() C { return s.to(s.a.Get(), s.b.Get()) }

func (s twoSignals[A, B, C]) Subscribe(ctx context.Context, fn func(C)) state.Unsubscribe {
	a := s.a.Subscribe(ctx, func(A) { fn(s.Get()) })
	b := s.b.Subscribe(ctx, func(B) { fn(s.Get()) })
	return func() { a(); b() }
}

func (s twoSignals[A, B, C]) SubscribeForever(fn func(C)) state.Unsubscribe {
	a := s.a.SubscribeForever(func(A) { fn(s.Get()) })
	b := s.b.SubscribeForever(func(B) { fn(s.Get()) })
	return func() { a(); b() }
}

func newHud(a *Args) widget.Widget {
	b := box(a, primitives.Dock(a.Children...))
	for _, p := range a.b.view.parts {
		if slices.Contains(a.Children, p.Widget) {
			p.Hud = b
		}
	}
	return b
}

func newGauge(a *Args) widget.Widget {
	n := a.Number("segments", 1)
	if n < 1 || n > 100 || n != float32(int(n)) {
		a.Failf("segments", "segments must be a whole number from 1 to 100")
		n = 1
	}
	o := []gauge.Option{
		gauge.ValueSignal(a.LiveNumber("value", 0)), gauge.ShapeSignal(shape[gauge.Shape](a, propShape)),
		gauge.Segments(int(n)), gauge.Label(a.String("label")),
	}
	for name, option := range map[string]func(float32) gauge.Option{"length": gauge.Length, "diameter": gauge.Diameter, "thickness": gauge.Thickness} { //nolint:goconst // names of properties
		if !a.Has(name) {
			continue
		}
		v := a.Number(name, 0)
		if v <= 0 {
			a.Failf(name, "%s must be greater than 0", name)
		}
		o = append(o, option(v))
	}
	low := a.Number("low", 0)
	if low < 0 || low > 1 {
		a.Failf("low", "low must be from 0 to 1")
	}
	lowColor, ok := a.Color("lowColor")
	if !ok {
		lowColor = a.Look().Colors["error"]
	}
	track, ok := a.Color("track")
	if !ok {
		track = a.Look().Colors["surfaceVariant"]
	}
	if p := a.Look().Gauge; p != nil {
		o = append(o, gauge.PainterOpt(p))
	}
	return gauge.New(append(o, gauge.Colors(lowColor, track), gauge.ColorSignal(a.PartColor(propColor, a.Look().Colors["primary"])), gauge.Low(float64(low), lowColor))...)
}

func newCrosshair(a *Args) widget.Widget {
	o := []crosshair.Option{
		crosshair.ShapeSignal(shape[crosshair.Shape](a, propShape)), crosshair.SpreadSignal(a.LiveNumber("spread", 0)),
	}
	for name, option := range map[string]func(float32) crosshair.Option{
		"length": crosshair.Length, "gap": crosshair.Gap, "thickness": crosshair.Thickness, "outline": crosshair.Outline, //nolint:goconst // names of properties
	} {
		if !a.Has(name) {
			continue
		}
		v := a.Number(name, 0)
		if v < 0 || v == 0 && name == "thickness" {
			a.Failf(name, "%s is too small", name)
		}
		o = append(o, option(v))
	}
	if p := a.Look().Crosshair; p != nil {
		o = append(o, crosshair.PainterOpt(p))
	}
	return crosshair.New(append(o, crosshair.ColorSignal(a.PartColor(propColor, widget.ColorWhite)))...)
}

// circle makes a container put its children around a circle where its
// direction is one.
func circle(a *Args, b *primitives.BoxWidget) *primitives.BoxWidget {
	r := a.Number("circleRadius", 0)
	if r < 0 {
		a.Failf("circleRadius", "circleRadius cannot be less than 0")
	}
	return b.Arc(r, a.Number(wordStart, 0), a.Number("sweep", 360))
}

var circleProps = []Prop{
	{Name: "circleRadius", Kind: KindNumber, Doc: "The least distance of the children of a circle from its center. They stand further out if they need it."},
	{Name: wordStart, Kind: KindNumber, Doc: "Where the first one of a circle stands, in degrees clockwise from the top. The default is 0."},
	{Name: "sweep", Kind: KindNumber, Doc: "Degrees from the first one of a circle to the last one. The default is 360, all around."},
}
