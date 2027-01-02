package button

import (
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/input/gesture"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// interactionState represents the current user interaction state.
type interactionState uint8

const (
	stateNormal  interactionState = iota
	stateHover                    // mouse is over the button
	statePressed                  // mouse button is held down
)

// Widget implements a clickable button with configurable appearance and behavior.
//
// A button is created with [New] using functional options:
//
//	btn := button.New(
//	    button.Text("Submit"),
//	    button.OnClick(handleSubmit),
//	    button.VariantOpt(button.Filled),
//	)
//
// Fluent styling methods may be chained after construction:
//
//	btn.Padding(16).Background(theme.Primary).Rounded(8)
type Widget struct {
	widget.WidgetBase
	cfg     config
	state   interactionState
	painter Painter
	label   render.EffectPainter // of a label with effects

	// Gesture recognizer for click handling (ADR-049).
	clickRec *gesture.ClickRecognizer

	// Styling overrides set via fluent methods.
	paddingX           float32
	paddingY           float32
	textNeeds, textHas float32 // widths of the label and the button, of the last layout

	minWidth float32
	maxWidth float32
}

// New creates a new button Widget with the given options.
//
// The returned widget is visible, enabled, and focusable by default.
// Use options to configure text, click handler, variant, and size.
func New(opts ...Option) *Widget {
	w := &Widget{
		paddingX: defaultPaddingX,
		paddingY: defaultPaddingY,
		painter:  DefaultPainter{},
	}
	w.SetVisible(true)
	w.SetEnabled(true)

	// Default size is Medium.
	w.cfg.size = Medium

	for _, opt := range opts {
		opt(&w.cfg)
	}

	// Apply painter from config if set.
	if w.cfg.painter != nil {
		w.painter = w.cfg.painter
	}

	// Create ClickRecognizer for unified pointer pipeline (ADR-049).
	w.clickRec = gesture.NewClickRecognizer(gesture.ClickConfig{
		MaxClickCount: 1,
		OnClickDown: func(details gesture.ClickDownDetails) {
			if details.Button != event.ButtonLeft {
				return
			}
			w.state = statePressed
			w.SetNeedsRedraw(true)
		},
		OnClick: func(details gesture.ClickDetails) {
			if details.Button != event.ButtonLeft {
				return
			}
			w.state = stateNormal
			w.SetNeedsRedraw(true)
			fireOnClick(w)
		},
		OnClickCancel: func() {
			w.state = stateNormal
			w.SetNeedsRedraw(true)
		},
	})

	return w
}

// Default padding values.
const (
	defaultPaddingX float32 = 16
	defaultPaddingY float32 = 8
)

// IsFocusable reports whether the button can currently receive focus.
// A button is focusable when it is visible, enabled, and not disabled.
func (w *Widget) IsFocusable() bool {
	return w.IsVisible() && w.IsEnabled() && !w.cfg.ResolvedDisabled()
}

// Layout calculates the button's preferred size within the given constraints.
func (w *Widget) Layout(ctx widget.Context, constraints geometry.Constraints) geometry.Size {
	// Query LayoutMetrics from painter (type assert with default fallback).
	lm := resolveButtonLayoutMetrics(w.painter)

	height := lm.ButtonHeight(w.cfg.size)
	fontSize := lm.ButtonFontSize(w.cfg.size)
	padX, padY := lm.ButtonPadding(w.cfg.size)

	// Some painters draw filled buttons in bold, the wider weight.
	textWidth := render.TextWidth(ctx, w.cfg.ResolvedText(), fontSize, w.cfg.variant == Filled)

	totalWidth := textWidth + padX*2
	totalHeight := height

	// Apply min/max width overrides.
	if w.minWidth > 0 && totalWidth < w.minWidth {
		totalWidth = w.minWidth
	}
	if w.maxWidth > 0 && totalWidth > w.maxWidth {
		totalWidth = w.maxWidth
	}

	// Ensure height accounts for vertical padding.
	if totalHeight < padY*2 {
		totalHeight = padY * 2
	}

	size := constraints.Constrain(geometry.Sz(totalWidth, totalHeight))
	w.textNeeds, w.textHas = textWidth, size.Width
	return size
}

// LayoutProblems reports a label that is wider than the button.
// [widget.LayoutProblems] collects it.
func (w *Widget) LayoutProblems() []widget.LayoutProblem {
	if w.textNeeds <= w.textHas+.5 {
		return nil
	}
	return []widget.LayoutProblem{{Widget: w, Child: w, Kind: widget.ProblemTextCut, Horizontal: true, Need: w.textNeeds, Have: w.textHas}}
}

// LayoutFlex keeps the widget at its own size when space runs short.
func (*Widget) LayoutFlex(bool) widget.Flex {
	return widget.FlexRigid
}

// Draw renders the button to the canvas.
func (w *Widget) Draw(ctx widget.Context, canvas widget.Canvas) {
	var label *labelCanvas
	effects, settings := w.cfg.ResolvedEffects(), w.cfg.textSettings(ctx)
	if len(effects) > 0 || settings.Antialias != textfx.Normal {
		label = &labelCanvas{w: w, ctx: ctx, effects: effects, settings: settings, Canvas: canvas}
		canvas = label
	}
	w.painter.PaintButton(canvas, PaintState{
		Text:       w.cfg.ResolvedText(),
		Variant:    w.cfg.variant,
		Size:       w.cfg.size,
		Hovered:    w.state == stateHover,
		Pressed:    w.state == statePressed,
		Focused:    w.IsFocused(),
		Disabled:   w.cfg.ResolvedDisabled(),
		Bounds:     w.Bounds(),
		Background: w.cfg.background,
		Radius:     w.cfg.rounded,
	})
	if label == nil || !label.drawn {
		w.label.Plain()
	}
}

// Event handles an input event and returns true if consumed.
func (w *Widget) Event(ctx widget.Context, e event.Event) bool {
	return handleEvent(w, ctx, e)
}

// Children returns nil because a button is a leaf widget.
func (w *Widget) Children() []widget.Widget {
	return nil
}

// Mount creates signal bindings for push-based invalidation.
// Implements [widget.Lifecycle].
func (w *Widget) Mount(ctx widget.Context) {
	sched := ctx.Scheduler()
	if sched == nil {
		return
	}
	if w.cfg.readonlyTextSignal != nil {
		b := state.BindToSchedulerLayout(w.cfg.readonlyTextSignal, w, sched)
		w.AddBinding(b)
	} else if w.cfg.textSignal != nil {
		b := state.BindToSchedulerLayout(w.cfg.textSignal, w, sched)
		w.AddBinding(b)
	}
	if w.cfg.readonlyDisabledSignal != nil {
		b := state.BindToScheduler(w.cfg.readonlyDisabledSignal, w, sched)
		w.AddBinding(b)
	} else if w.cfg.disabledSignal != nil {
		b := state.BindToScheduler(w.cfg.disabledSignal, w, sched)
		w.AddBinding(b)
	}
	if w.cfg.readonlyEffectsSignal != nil {
		w.AddBinding(state.BindToScheduler(w.cfg.readonlyEffectsSignal, w, sched))
	}
	if w.cfg.readonlyAntialiasSignal != nil {
		w.AddBinding(state.BindToScheduler(w.cfg.readonlyAntialiasSignal, w, sched))
	}
}

// Unmount is called when the button is removed from the widget tree.
// Implements [widget.Lifecycle].
func (w *Widget) Unmount() {
	if w.clickRec != nil {
		w.clickRec.Dispose()
	}
	w.label = render.EffectPainter{} // its pictures are large
	// Bindings are cleaned up automatically by WidgetBase.CleanupBindings().
}

// GestureHitTest returns the gesture recognizers for a pointer event at pos.
// Implements [gesture.GestureAware] for the unified pointer pipeline (ADR-049).
// Button is a leaf widget — always returns recognizers (hit-test already
// confirmed bounds containment).
func (w *Widget) GestureHitTest(_ geometry.Point) []gesture.Recognizer {
	if w.clickRec == nil {
		return nil
	}
	return []gesture.Recognizer{w.clickRec}
}

// Verify Widget implements required interfaces at compile time.
var (
	_ widget.Widget          = (*Widget)(nil)
	_ widget.Focusable       = (*Widget)(nil)
	_ widget.Lifecycle       = (*Widget)(nil)
	_ widget.PaintOverflower = (*Widget)(nil)
	_ gesture.GestureAware   = (*Widget)(nil)
)
