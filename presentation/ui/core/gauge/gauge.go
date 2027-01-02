// Package gauge provides a value between 0 and 1 as a bar, a circle or an arc,
// such as the health in a HUD. A signal can change the shape while the
// program runs.
//
//	health := gauge.New(
//	    gauge.ValueSignal(player.Health),
//	    gauge.ShapeSignal(settings.Shape),
//	    gauge.Segments(5),
//	)
package gauge

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Shape is what a gauge looks like.
type Shape uint8

// Shapes.
const (
	Bar    Shape = iota // fills from left to right
	Circle              // clockwise from the top
	Arc                 // three quarters of a circle, open at the bottom
	Column              // a bar that stands, and fills from the bottom
)

func (s Shape) String() string {
	if int(s) < len(names) {
		return names[s]
	}
	return "unknown"
}

var names = [...]string{Bar: "bar", Circle: "circle", Arc: "arc", Column: "column"}

// The sizes that a gauge has without options.
const (
	defaultLength    = 220
	defaultDiameter  = 72
	defaultThickness = 12
)

// Option configures a gauge.
type Option func(*Widget)

// Value sets the value, from 0 to 1.
func Value(v float64) Option { return ValueSignal(state.NewSignal(v)) }

// ValueSignal makes the value follow a signal.
func ValueSignal(v state.ReadonlySignal[float64]) Option { return func(w *Widget) { w.value = v } }

// ShapeOpt sets the shape. The default is [Bar].
func ShapeOpt(s Shape) Option { return ShapeSignal(state.NewSignal(s)) }

// ShapeSignal makes the shape follow a signal.
func ShapeSignal(s state.ReadonlySignal[Shape]) Option { return func(w *Widget) { w.shape = s } }

// Length sets how long a [Bar] and a [Column] are. The default is 220.
func Length(v float32) Option { return func(w *Widget) { w.length = v } }

// Diameter sets how large a [Circle] and an [Arc] are. The default is 72.
func Diameter(v float32) Option { return func(w *Widget) { w.diameter = v } }

// Thickness sets how high a bar is, and how wide the line of the other
// shapes. The default is 12.
func Thickness(v float32) Option { return func(w *Widget) { w.thickness = v } }

// Segments divides the gauge into equal parts with gaps. The default is 1.
func Segments(n int) Option { return func(w *Widget) { w.segments = max(1, n) } }

// Colors sets the color of the value and of the rest.
func Colors(value, track widget.Color) Option {
	return func(w *Widget) { w.color, w.track = state.NewSignal(value), track }
}

// ColorSignal makes the color of the value follow a signal.
func ColorSignal(c state.ReadonlySignal[widget.Color]) Option {
	return func(w *Widget) { w.color = c }
}

// Low gives the value another color while it is not above a limit, such as
// red for the last quarter of the health.
func Low(limit float64, color widget.Color) Option {
	return func(w *Widget) { w.low, w.lowColor = limit, color }
}

// Label sets what the value is, for people who cannot see it.
func Label(label string) Option { return func(w *Widget) { w.label = label } }

// PainterOpt sets who draws the gauge. The default is [DefaultPainter].
func PainterOpt(p Painter) Option { return func(w *Widget) { w.painter = p } }

// Widget is a gauge. It takes no input.
type Widget struct {
	widget.WidgetBase

	value                       state.ReadonlySignal[float64]
	shape                       state.ReadonlySignal[Shape]
	length, diameter, thickness float32
	segments                    int
	color                       state.ReadonlySignal[widget.Color]
	track, lowColor             widget.Color
	low                         float64 // 0 is never
	label                       string
	painter                     Painter
	drawn                       float64 // the value of the last drawing
}

// New makes a gauge.
func New(options ...Option) *Widget {
	w := &Widget{
		value: state.NewSignal(0.0), shape: state.NewSignal(Bar), length: defaultLength, diameter: defaultDiameter, thickness: defaultThickness,
		segments: 1, color: state.NewSignal(widget.Hex(0x6750A4)), track: widget.RGBA(.9, .9, .9, 1), drawn: math.NaN(), painter: DefaultPainter{},
	}
	w.SetVisible(true)
	w.SetEnabled(true)
	for _, o := range options {
		o(w)
	}
	return w
}

// Value returns the value, from 0 to 1.
func (w *Widget) Value() float64 {
	v := w.value.Get()
	if math.IsNaN(v) {
		return 0
	}
	return min(max(v, 0), 1)
}

// Shape returns the shape it has now.
func (w *Widget) Shape() Shape { return w.shape.Get() }

// Layout gives the gauge the size of its shape.
func (w *Widget) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	switch w.Shape() {
	case Bar:
		return c.Constrain(geometry.Sz(w.length, w.thickness))
	case Column:
		return c.Constrain(geometry.Sz(w.thickness, w.length))
	}
	return c.Constrain(geometry.Sz(w.diameter, w.diameter))
}

// LayoutFlex keeps a gauge that is round at its size. A bar may get shorter.
func (w *Widget) LayoutFlex(horizontal bool) widget.Flex {
	if horizontal && w.Shape() == Bar || !horizontal && w.Shape() == Column {
		return widget.FlexShrink
	}
	return widget.FlexRigid
}

// Draw draws the gauge.
func (w *Widget) Draw(_ widget.Context, canvas widget.Canvas) {
	if !w.IsVisible() || w.Bounds().IsEmpty() {
		return
	}
	w.drawn = w.Value()
	p := PaintState{
		Value: w.drawn, Shape: w.Shape(), Bounds: w.Bounds(), Thickness: w.thickness, Segments: w.segments,
		Color: w.color.Get(), Track: w.track, Low: w.low > 0 && w.drawn <= w.low,
	}
	if p.Low {
		p.Color = w.lowColor
	}
	w.painter.PaintGauge(canvas, p)
}

// Event ignores input.
func (*Widget) Event(widget.Context, event.Event) bool { return false }

// Children returns nil.
func (*Widget) Children() []widget.Widget { return nil }

// Mount starts to follow the signals.
func (w *Widget) Mount(ctx widget.Context) {
	if sched := ctx.Scheduler(); sched != nil {
		w.AddBinding(state.BindToSchedulerFunc(w.value, func(float64) bool { return w.Value() != w.drawn }, w, sched))
		w.AddBinding(state.BindToSchedulerLayout(w.shape, w, sched))
		w.AddBinding(state.BindToScheduler(w.color, w, sched))
	}
}

// Unmount ends that, through the widget's bindings.
func (*Widget) Unmount() {}

// AccessibilityRole returns that it shows progress.
func (*Widget) AccessibilityRole() a11y.Role { return a11y.RoleProgressBar }

// AccessibilityLabel returns the label.
func (w *Widget) AccessibilityLabel() string { return w.label }

// AccessibilityHint returns nothing.
func (*Widget) AccessibilityHint() string { return "" }

// AccessibilityValue returns the value as a percentage.
func (w *Widget) AccessibilityValue() string { return fmt.Sprintf("%.0f%%", w.Value()*100) }

// AccessibilityState returns whether it is hidden.
func (w *Widget) AccessibilityState() a11y.State {
	return a11y.State{Disabled: !w.IsEnabled(), Hidden: !w.IsVisible()}
}

// AccessibilityActions returns nil.
func (*Widget) AccessibilityActions() []a11y.Action { return nil }

var (
	_ widget.Widget    = (*Widget)(nil)
	_ widget.Lifecycle = (*Widget)(nil)
	_ a11y.Accessible  = (*Widget)(nil)
)
