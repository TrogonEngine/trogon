package popover

import (
	"slices"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// defaultTooltipDelay is the default hover delay before showing a tooltip.
const defaultTooltipDelay = 500 * time.Millisecond

// Tooltip is a floating label beside a trigger widget. It appears a moment after
// the pointer enters the trigger, or the keyboard focus, and disappears when they
// leave, and when the user presses a button or a key. Events go to what is below
// it.
//
// Create with [NewTooltip] using functional options.
type Tooltip struct {
	widget.WidgetBase

	cfg     config
	painter Painter
	visible bool
	hovered bool
	focused bool // whether the trigger had the focus in the last frame

	// hoverStart tracks when the pointer or the focus entered the trigger. It is
	// zero while the tooltip is not to appear.
	hoverStart time.Time

	ctx widget.Context // that it was shown in

	// overlayWidget is the tooltip overlay pushed to the stack.
	overlayWidget *tooltipOverlay
}

// NewTooltip creates a new Tooltip with the given options.
//
// The tooltip is initially hidden and appears on hover after the configured delay.
func NewTooltip(opts ...Option) *Tooltip {
	t := &Tooltip{
		painter: DefaultPainter{},
	}
	t.cfg = defaultConfig()
	t.SetVisible(true)
	t.SetEnabled(true)

	for _, opt := range opts {
		opt(&t.cfg)
	}

	if t.cfg.painter != nil {
		t.painter = t.cfg.painter
	}

	// ADR-028: parent chain for upward dirty propagation.
	// Flutter: RenderObject.adoptChild sets parent on each child.
	if t.cfg.trigger != nil {
		type parentSetter interface{ SetParent(widget.Widget) }
		if ps, ok := t.cfg.trigger.(parentSetter); ok {
			ps.SetParent(t)
		}
	}

	return t
}

// Layout calculates the tooltip's size. The tooltip itself takes the size
// of its trigger widget.
func (t *Tooltip) Layout(ctx widget.Context, constraints geometry.Constraints) geometry.Size {
	t.showWhenDue(ctx)

	if t.cfg.trigger != nil {
		return widget.LayoutChild(t.cfg.trigger, ctx, constraints)
	}
	return constraints.Constrain(geometry.Sz(0, 0))
}

// showWhenDue shows the tooltip if the delay is over. It returns whether the
// delay goes on.
func (t *Tooltip) showWhenDue(ctx widget.Context) bool {
	if t.visible || t.hoverStart.IsZero() {
		return false
	}
	if ctx.Now().Sub(t.hoverStart) < t.cfg.delay {
		return true
	}
	t.show(ctx)
	return false
}

// TickAnimation waits for the delay, and looks for the focus.
func (t *Tooltip) TickAnimation(ctx widget.Context) {
	if focused := hasFocus(t.cfg.trigger); focused != t.focused {
		t.focused = focused
		switch {
		case focused && !t.hovered: // it came from the keys
			t.hoverStart = ctx.Now()
		case !focused && !t.hovered:
			t.cancel(ctx)
		}
	}
	if t.showWhenDue(ctx) {
		if s, ok := ctx.(widget.AnimationScheduler); ok {
			s.ScheduleAnimationFrame()
		}
	}
}

func hasFocus(w widget.Widget) bool {
	if w == nil {
		return false
	}
	if f, ok := w.(interface{ IsFocused() bool }); ok && f.IsFocused() {
		return true
	}
	return slices.ContainsFunc(w.Children(), hasFocus)
}

// HoverChanged follows the pointer, which may be over a widget in the trigger.
func (t *Tooltip) HoverChanged(ctx widget.Context, inside bool) {
	if t.cfg.ResolvedDisabled() || t.hovered == inside {
		return
	}
	t.hovered = inside
	if !inside {
		t.cancel(ctx)
		return
	}
	t.hoverStart = ctx.Now()
	// ADR-028: visual only — request frame for delay check.
	t.SetNeedsRedraw(true)
	ctx.InvalidateRect(t.Bounds())
}

// cancel hides the tooltip, until the pointer or the focus enters again.
func (t *Tooltip) cancel(ctx widget.Context) {
	t.hoverStart = time.Time{}
	t.hide(ctx)
}

// LayoutFlex returns what the trigger does with the space it gets.
func (t *Tooltip) LayoutFlex(horizontal bool) widget.Flex {
	if t.cfg.trigger == nil {
		return widget.FlexRigid
	}
	return widget.LayoutFlexOf(t.cfg.trigger, horizontal)
}

// SetBounds places the trigger, which covers the whole widget.
func (t *Tooltip) SetBounds(b geometry.Rect) {
	t.WidgetBase.SetBounds(b)
	setTriggerBounds(t.cfg.trigger, b)
}

// Draw renders the trigger widget. The tooltip content is drawn by the
// overlay stack.
func (t *Tooltip) Draw(ctx widget.Context, canvas widget.Canvas) {
	if canvas == nil {
		return
	}
	if t.cfg.trigger != nil {
		widget.StampScreenOrigin(t.cfg.trigger, canvas)
		widget.DrawChild(t.cfg.trigger, ctx, canvas)
	}
}

// Event handles input events, primarily mouse enter/leave on the trigger.
func (t *Tooltip) Event(ctx widget.Context, e event.Event) bool {
	if t.cfg.ResolvedDisabled() {
		return false
	}

	// A press on the trigger is for it alone.
	if me, ok := e.(*event.MouseEvent); ok && me.MouseType == event.MousePress {
		t.cancel(ctx)
	}

	// Delegate to trigger first.
	if t.cfg.trigger != nil && t.cfg.trigger.Event(ctx, e) {
		return true
	}

	me, ok := e.(*event.MouseEvent)
	if !ok {
		return false
	}

	return t.handleMouseEvent(ctx, me)
}

// Children returns the trigger widget as the sole child.
func (t *Tooltip) Children() []widget.Widget {
	if t.cfg.trigger == nil {
		return nil
	}
	return []widget.Widget{t.cfg.trigger}
}

// IsOpen returns true if the tooltip is currently visible.
func (t *Tooltip) IsOpen() bool {
	return t.visible
}

// Text returns the tooltip text.
func (t *Tooltip) Text() string {
	return t.cfg.tooltipText
}

// handleMouseEvent follows the pointer where the trigger leaves that to the
// tooltip. It consumes nothing.
func (t *Tooltip) handleMouseEvent(ctx widget.Context, e *event.MouseEvent) bool {
	switch e.MouseType {
	case event.MouseEnter:
		t.HoverChanged(ctx, true)
	case event.MouseLeave:
		t.HoverChanged(ctx, false)
	}
	return false
}

// show displays the tooltip overlay.
func (t *Tooltip) show(ctx widget.Context) {
	if t.visible || t.cfg.ResolvedDisabled() {
		return
	}

	om := ctx.OverlayManager()
	if om == nil {
		return
	}

	t.visible = true
	t.ctx = ctx

	// Update signal if bound.
	if t.cfg.visibleSignal != nil {
		t.cfg.visibleSignal.Set(true)
	}

	tooltipSize, lines := t.layoutText(ctx)

	// Create the overlay widget.
	t.overlayWidget = newTooltipOverlay(ctx, t.cfg.tooltipText, lines, t.painter, t.cfg.placement, tooltipSize)

	// Position relative to trigger.
	triggerBounds := triggerScreenBoundsOf(t.cfg.trigger)
	if triggerBounds.IsEmpty() {
		triggerBounds = t.ScreenBounds()
	}
	windowSize := ctx.WindowSize()
	pos := CalculatePosition(t.cfg.placement, triggerBounds, tooltipSize, windowSize, t.cfg.gap)

	t.overlayWidget.SetBounds(geometry.FromPointSize(pos, tooltipSize))

	// Push to overlay stack. Tooltip is non-modal, dismiss on any outside event.
	om.PushOverlay(t.overlayWidget, func() {
		t.cancel(ctx)
	})

	if t.cfg.onShow != nil {
		t.cfg.onShow()
	}

	// ADR-028: visual only — overlay display handled by DrawOverlays.
	t.SetNeedsRedraw(true)
}

// hide removes the tooltip overlay.
func (t *Tooltip) hide(ctx widget.Context) {
	if !t.visible {
		return
	}

	t.visible = false

	// Update signal if bound.
	if t.cfg.visibleSignal != nil {
		t.cfg.visibleSignal.Set(false)
	}

	if t.overlayWidget != nil {
		om := ctx.OverlayManager()
		if om != nil {
			om.RemoveOverlay(t.overlayWidget)
		}
		t.overlayWidget = nil
	}

	if t.cfg.onHide != nil {
		t.cfg.onHide()
	}

	// ADR-028: visual only — overlay removal handled by DrawOverlays.
	t.SetNeedsRedraw(true)
}

// layoutText breaks the tooltip text into lines no wider than the maximum
// width. It returns the size of the tooltip around them, and the lines placed
// relative to its top-left corner, or nil if there is only one.
func (t *Tooltip) layoutText(ctx widget.Context) (geometry.Size, []TooltipLine) {
	m := render.NewTextMeasurer(ctx, widget.TextStyle{FontSize: t.cfg.tooltipFontSize})
	block := m.Break(t.cfg.tooltipText, t.cfg.maxWidth, 0)
	padH, padV := t.cfg.tooltipPaddingH, t.cfg.tooltipPaddingV
	size := geometry.Sz(block.Width+padH*2, t.cfg.tooltipFontSize+padV*2)
	if len(block.Lines) == 1 {
		return size, nil
	}

	lineH := m.LineHeight()
	lines := make([]TooltipLine, len(block.Lines))
	for i, line := range block.Lines {
		lines[i] = TooltipLine{
			Text:   line,
			Bounds: geometry.NewRect(padH, padV+float32(i)*lineH, block.Width, lineH),
		}
	}
	size.Height = float32(len(lines))*lineH + padV*2
	return size, lines
}

// Mount creates signal bindings for push-based invalidation.
func (t *Tooltip) Mount(ctx widget.Context) {
	sched := ctx.Scheduler()
	if sched == nil {
		return
	}
	if t.cfg.visibleSignal != nil {
		b := state.BindToScheduler(t.cfg.visibleSignal, t, sched)
		t.AddBinding(b)
	}
}

// Unmount is called when the tooltip is removed from the widget tree.
func (t *Tooltip) Unmount() {
	t.hovered, t.focused, t.hoverStart = false, false, time.Time{}
	if t.visible {
		t.hide(t.ctx)
	}
	// Bindings are cleaned up automatically by WidgetBase.CleanupBindings().
}

// tooltipOverlay is the overlay widget that displays the tooltip text.
type tooltipOverlay struct {
	widget.WidgetBase

	ctx       widget.Context // the text was measured under it
	text      string
	lines     []TooltipLine // relative to the bounds; nil for a single line
	painter   Painter
	placement Placement
	size      geometry.Size
}

// newTooltipOverlay creates a new tooltip overlay widget.
func newTooltipOverlay(ctx widget.Context, text string, lines []TooltipLine, painter Painter, placement Placement, size geometry.Size) *tooltipOverlay {
	to := &tooltipOverlay{
		ctx:       ctx,
		text:      text,
		lines:     lines,
		painter:   painter,
		placement: placement,
		size:      size,
	}
	to.SetVisible(true)
	to.SetEnabled(true)
	return to
}

// Layout returns the pre-calculated tooltip size.
func (to *tooltipOverlay) Layout(_ widget.Context, constraints geometry.Constraints) geometry.Size {
	return constraints.Constrain(to.size)
}

// Draw renders the tooltip background and text.
func (to *tooltipOverlay) Draw(_ widget.Context, canvas widget.Canvas) {
	if canvas == nil {
		return
	}

	var lines []TooltipLine
	for _, line := range to.lines {
		line.Bounds = line.Bounds.Translate(to.Bounds().Min)
		lines = append(lines, line)
	}

	defer widget.UseTextFonts(to.ctx, canvas)()
	to.painter.PaintTooltip(canvas, &TooltipPaintState{
		Bounds:    to.Bounds(),
		Text:      to.text,
		Lines:     lines,
		Placement: to.placement,
	})
}

// IsPassiveOverlay lets events go to what is below the tooltip.
func (*tooltipOverlay) IsPassiveOverlay() bool { return true }

// Event returns false; tooltips do not consume events.
func (to *tooltipOverlay) Event(_ widget.Context, _ event.Event) bool {
	return false
}

// Children returns nil; tooltip overlay is a leaf widget.
func (to *tooltipOverlay) Children() []widget.Widget {
	return nil
}

// Compile-time interface checks.
var (
	_ widget.Lifecycle       = (*Tooltip)(nil)
	_ widget.HoverWatcher    = (*Tooltip)(nil)
	_ widget.AnimationTicker = (*Tooltip)(nil)
	_ widget.PassiveOverlay  = (*tooltipOverlay)(nil)
)
