package screen

import (
	"math"
	"slices"
	"sync/atomic"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Painting is one drawing of a widget with [Type.Draw]. The methods of Args
// return the values of this moment.
type Painting struct {
	*Args
	Canvas widget.Canvas
	// Bounds is where the widget is on the canvas. What is painted outside of
	// it is cut off.
	Bounds geometry.Rect

	time     time.Duration
	animated bool
}

// Time returns how long ago the widget was drawn first. A drawing that asks
// for it is drawn again in the next frame, so ask only while something moves.
func (p *Painting) Time() time.Duration {
	p.animated = true
	return p.time
}

// Names of the properties that the user can replace for a part of a Hud.
const (
	propShape = "shape"
	propColor = "color"
)

// drawn is a widget that a [Type.Draw] paints.
type drawn struct {
	widget.WidgetBase
	t       *Type
	a       *Args
	size    geometry.Size // that it had in the last layout, before the constraints
	changed atomic.Bool   // whether a value has, since the last frame
	start   time.Time     // of the first drawing
}

func newDrawn(t *Type, a *Args) widget.Widget {
	if a.in.part != nil {
		if p := t.prop(propShape); p != nil && p.Kind == KindChoice {
			a.PartShape(propShape)
		}
		if p := t.prop(propColor); p != nil && p.Kind == KindColor {
			a.PartColor(propColor, widget.Color{})
		}
	}
	w := &drawn{t: t, a: a}
	w.SetVisible(true)
	w.SetEnabled(true)
	a.drawn = true
	w.measure() // reports mistakes
	a.quiet = true
	return w
}

// defaultSide is the width and the height without a [Type.Size].
const defaultSide = 64

func (w *drawn) measure() geometry.Size {
	if w.t.Size == nil {
		return geometry.Sz(defaultSide, defaultSide)
	}
	s := w.t.Size(w.a)
	valid := func(v float32) float32 {
		if !(v > 0) || math.IsInf(float64(v), 0) {
			return 0
		}
		return v
	}
	return geometry.Sz(valid(s.Width), valid(s.Height))
}

// Layout gives the widget the size that its type wants.
func (w *drawn) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	w.size = w.measure()
	return c.Constrain(w.size)
}

// LayoutFlex keeps its size.
func (*drawn) LayoutFlex(bool) widget.Flex { return widget.FlexRigid }

// Draw lets the type paint.
func (w *drawn) Draw(ctx widget.Context, canvas widget.Canvas) {
	b := w.Bounds()
	if !w.IsVisible() || b.IsEmpty() {
		return
	}
	now := ctx.Now()
	if w.start.IsZero() {
		w.start = now
	}
	p := &Painting{Args: w.a, Canvas: canvas, Bounds: b, time: max(0, now.Sub(w.start))}
	canvas.PushClip(b)
	w.t.Draw(p)
	canvas.PopClip()
	if !p.animated {
		return
	}
	w.SetNeedsRedraw(true)
	if sched, ok := ctx.(widget.AnimationScheduler); ok {
		sched.ScheduleAnimationFrame()
	} else {
		ctx.InvalidateRect(b)
	}
}

// Event ignores input.
func (*drawn) Event(widget.Context, event.Event) bool { return false }

// Children returns nil.
func (*drawn) Children() []widget.Widget { return nil }

// Mount starts to follow the values of the program and what the user has
// arranged.
func (w *drawn) Mount(ctx widget.Context) {
	sched := ctx.Scheduler()
	if sched == nil {
		return
	}
	follow := func(v live) {
		w.AddBinding(unbind(v.follow(func() {
			w.changed.Store(true)
			sched.MarkDirty(w)
		})))
	}
	for _, v := range w.a.lives(w.t) {
		follow(v)
	}
	for _, p := range w.t.Props {
		if _, ok := w.a.data(p.Name); !ok {
			continue
		}
		switch p.Kind {
		case KindTexts:
			follow(liveOf(w.a.LiveTexts(p.Name)))
		case KindItems:
			follow(liveOf(w.a.LiveItems(p.Name)))
		}
	}
	if parts := w.a.b.Data.Parts; parts != nil && w.a.in.part != nil {
		follow(liveOf(parts))
	}
	w.changed.Store(true) // they may have changed before
}

type unbind state.Unsubscribe

func (u unbind) Unbind() { u() }

// Unmount ends that, through the widget's bindings.
func (*drawn) Unmount() {}

// TickAnimation asks for a layout before the frame if a value has changed the
// size. Most change only the picture.
func (w *drawn) TickAnimation(widget.Context) {
	if w.changed.Swap(false) && w.measure() != w.size {
		w.MarkNeedsLayout()
		w.SetNeedsRedraw(true)
	}
}

// AccessibilityRole returns that it is a picture.
func (*drawn) AccessibilityRole() a11y.Role { return a11y.RoleImage }

// AccessibilityLabel returns the property label, if the type has it.
func (w *drawn) AccessibilityLabel() string {
	if p := w.t.prop("label"); p == nil || p.Kind != KindText {
		return ""
	}
	return w.a.LiveText("label", -1).Get()
}

// AccessibilityHint returns nothing.
func (*drawn) AccessibilityHint() string { return "" }

// AccessibilityValue returns nothing.
func (*drawn) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it is hidden.
func (w *drawn) AccessibilityState() a11y.State { return a11y.State{Hidden: !w.IsVisible()} }

// AccessibilityActions returns nil.
func (*drawn) AccessibilityActions() []a11y.Action { return nil }

// chosen returns what the user has chosen for the part of a Hud that a drawn
// widget is in.
func (a *Args) chosen() Part {
	if !a.drawn || a.in.part == nil || a.b.Data.Parts == nil {
		return Part{}
	}
	return a.b.Data.Parts.Get()[a.in.part.ID]
}

// chosenShape returns the position of the shape that the user has chosen, or
// -1.
func (a *Args) chosenShape(p *Prop) int {
	if p.Name != propShape || p.Kind != KindChoice {
		return -1
	}
	if s := a.chosen().Shape; s != "" {
		return slices.Index(p.Choices, s)
	}
	return -1
}

var (
	_ widget.Widget          = (*drawn)(nil)
	_ widget.Lifecycle       = (*drawn)(nil)
	_ widget.AnimationTicker = (*drawn)(nil)
	_ a11y.Accessible        = (*drawn)(nil)
)
