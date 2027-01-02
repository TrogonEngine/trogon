// Package crosshair provides the mark in the middle of the screen that shows
// where the player aims. Signals change its shape and its color while the
// program runs, and open it, such as for a weapon that is less exact on the
// move.
//
//	primitives.Sized(crosshair.New(crosshair.SpreadSignal(weapon.Spread)), primitives.Hug(), primitives.Hug()).
//	    Anchor(primitives.AnchorCenter)
package crosshair

import (
	"math"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Shape is what a crosshair looks like.
type Shape uint8

// Shapes.
const (
	Cross    Shape = iota // four lines
	CrossDot              // and a dot between them
	Dot
	Circle
	CircleDot
	Tee // a cross without the upper line
)

var names = [...]string{Cross: "cross", CrossDot: "crossDot", Dot: "dot", Circle: "circle", CircleDot: "circleDot", Tee: "tee"}

func (s Shape) String() string {
	if int(s) < len(names) {
		return names[s]
	}
	return "unknown"
}

// Option configures a crosshair.
type Option func(*Widget)

// ShapeSignal makes the shape follow a signal. The default is [Cross].
func ShapeSignal(s state.ReadonlySignal[Shape]) Option { return func(w *Widget) { w.shape = s } }

// ShapeOpt sets the shape.
func ShapeOpt(s Shape) Option { return ShapeSignal(state.NewSignal(s)) }

// ColorSignal makes the color follow a signal. The default is white.
func ColorSignal(c state.ReadonlySignal[widget.Color]) Option {
	return func(w *Widget) { w.color = c }
}

// SpreadSignal makes the crosshair open: the lines and the circle are that
// much further from the center.
func SpreadSignal(v state.ReadonlySignal[float64]) Option { return func(w *Widget) { w.spread = v } }

// Length sets how long the lines are. The default is 8.
func Length(v float32) Option { return func(w *Widget) { w.length = v } }

// Gap sets how far the lines and the circle are from the center. The default
// is 5.
func Gap(v float32) Option { return func(w *Widget) { w.gap = v } }

// Thickness sets how wide the lines are, and the radius of the dot. The
// default is 2.
func Thickness(v float32) Option { return func(w *Widget) { w.thickness = v } }

// Outline sets the width of the dark edge that makes the crosshair stand out
// from a bright background. The default is 1.
func Outline(v float32) Option { return func(w *Widget) { w.outline = v } }

// PainterOpt sets who draws the crosshair. The default is [DefaultPainter].
func PainterOpt(p Painter) Option { return func(w *Widget) { w.painter = p } }

// Widget is a crosshair. It takes no input.
type Widget struct {
	widget.WidgetBase

	shape  state.ReadonlySignal[Shape]
	color  state.ReadonlySignal[widget.Color]
	spread state.ReadonlySignal[float64]

	length, gap, thickness, outline float32
	painter                         Painter
}

// New makes a crosshair.
func New(options ...Option) *Widget {
	w := &Widget{
		shape: state.NewSignal(Cross), color: state.NewSignal(widget.ColorWhite), spread: state.NewSignal(0.0),
		length: 8, gap: 5, thickness: 2, outline: 1, painter: DefaultPainter{},
	}
	w.SetVisible(true)
	w.SetEnabled(true)
	for _, o := range options {
		o(w)
	}
	return w
}

// Shape returns the shape it has now.
func (w *Widget) Shape() Shape { return w.shape.Get() }

// Color returns the color it has now.
func (w *Widget) Color() widget.Color { return w.color.Get() }

// maxSpread keeps a wrong value of the program from filling the screen.
const maxSpread = 500

func (w *Widget) open() float32 {
	v := w.spread.Get()
	if !(v > 0) {
		v = 0
	}
	return w.gap + float32(min(v, maxSpread))
}

// Layout gives the crosshair its size, which is odd or even as its lines are
// wide, so that they stand on whole pixels.
func (w *Widget) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	half := w.thickness
	switch w.Shape() {
	case Circle, CircleDot:
		half = w.open() + w.thickness
	case Cross, CrossDot, Tee:
		half = w.open() + w.length
	}
	side := 2*float32(math.Ceil(float64(half-w.thickness/2+w.outline))) + w.thickness
	return c.Constrain(geometry.Sz(side, side))
}

// LayoutFlex keeps its size.
func (*Widget) LayoutFlex(bool) widget.Flex { return widget.FlexRigid }

// Draw draws the crosshair.
func (w *Widget) Draw(_ widget.Context, canvas widget.Canvas) {
	if !w.IsVisible() {
		return
	}
	w.painter.PaintCrosshair(canvas, PaintState{
		Shape: w.Shape(), Bounds: w.Bounds(), Open: w.open(), Length: w.length, Thickness: w.thickness, Outline: w.outline, Color: w.color.Get(),
	})
}

// Event ignores input.
func (*Widget) Event(widget.Context, event.Event) bool { return false }

// Children returns nil.
func (*Widget) Children() []widget.Widget { return nil }

// Mount starts to follow the signals.
func (w *Widget) Mount(ctx widget.Context) {
	if sched := ctx.Scheduler(); sched != nil {
		w.AddBinding(state.BindToSchedulerLayout(w.shape, w, sched))
		w.AddBinding(state.BindToSchedulerLayout(w.spread, w, sched))
		w.AddBinding(state.BindToScheduler(w.color, w, sched))
	}
}

// Unmount ends that, through the widget's bindings.
func (*Widget) Unmount() {}

var (
	_ widget.Widget    = (*Widget)(nil)
	_ widget.Lifecycle = (*Widget)(nil)
)
