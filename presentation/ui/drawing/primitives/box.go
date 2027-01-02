package primitives

import (
	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/drawing/glass"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// BoxStyle holds all visual styling for a [BoxWidget].
type BoxStyle struct {
	Padding    geometry.Insets
	Background widget.Color
	Radius     float32
	Border     Border
	Shadow     Shadow
	Gap        float32

	// Explicit dimensions. Zero means unconstrained in that dimension.
	ExplicitWidth  float32
	ExplicitHeight float32
	MinWidth       float32
	MinHeight      float32
	MaxWidth       float32
	MaxHeight      float32
}

// BoxWidget is a container that lays out children vertically or horizontally
// with optional padding, background, border, rounded corners, shadow, and gap.
//
// BoxWidget implements [widget.Widget], [a11y.Accessible], and [widget.Lifecycle].
//
// Create a BoxWidget with the [Box] constructor. Use [HBox] or [VBox] for
// convenience constructors with a pre-set direction.
// CrossAxisAlignment controls how children are positioned on the cross axis.
// For VBox (vertical): cross axis = horizontal. For HBox: cross axis = vertical.
// Flutter equivalent: CrossAxisAlignment in Column/Row.
type CrossAxisAlignment int

const (
	// CrossAxisStart aligns children to the start (left for VBox, top for
	// HBox).
	CrossAxisStart CrossAxisAlignment = iota
	// CrossAxisCenter centers children on the cross axis.
	CrossAxisCenter
	// CrossAxisEnd aligns children to the end (right for VBox, bottom for HBox).
	CrossAxisEnd
	// CrossAxisStretch stretches children to fill the cross axis: the width
	// of a VBox, or the height of an HBox.
	CrossAxisStretch
)

// BoxWidget is a container that lays out children vertically or horizontally
// with optional padding, background, border, rounded corners, shadow, and gap.
//
// BoxWidget implements [widget.Widget], [a11y.Accessible], and [widget.Lifecycle].
//
// Create a BoxWidget with the [Box] constructor. Use [HBox] or [VBox] for
// convenience constructors with a pre-set direction.
type BoxWidget struct {
	glass *glass.Material // see [BoxWidget.Glass]
	paint func(widget.Canvas, geometry.Rect)
	widget.WidgetBase

	style              BoxStyle
	direction          Direction
	directionSignal    state.ReadonlySignal[Direction]
	mainAlign          MainAxisAlignment
	crossAlign         CrossAxisAlignment
	crossAlignSet      bool // a row without it stretches
	wrap, hug          bool
	kind               boxKind
	cellWidth          float32                // preferred minimum for an adaptive grid, zero for fixed columns
	columns            int                    // of a grid
	arc                arc                    // of a circle
	problems           []widget.LayoutProblem // of the last layout
	accessibilityLabel string
}

// Box creates a new container widget with the given children.
//
// Children are laid out vertically from top to bottom by default. Use
// [BoxWidget.SetDirection] to switch to horizontal layout, or use the
// [HBox] and [VBox] convenience constructors.
//
//	card := primitives.Box(
//	    primitives.Text("Title").Bold(),
//	    primitives.Text("Body"),
//	).Padding(16).Background(widget.Hex(0xFFFFFF))
func Box(children ...widget.Widget) *BoxWidget {
	b := &BoxWidget{}
	// Register the concrete container so AddChild can set the real parent on
	// each child (WidgetBase alone cannot know its enclosing type).
	b.SetSelf(b)
	b.SetVisible(true)
	b.SetEnabled(true)
	// Children live in the single WidgetBase store. AddChild establishes the
	// parent chain for upward dirty propagation (Flutter adoptChild) and mounts
	// any child added to an already-mounted box.
	for _, child := range children {
		b.AddChild(child)
	}
	return b
}

// HBox creates a new container that lays out children horizontally (left to right).
//
// This is a convenience constructor equivalent to Box(children...).SetDirection(DirectionHorizontal).
//
//	row := primitives.HBox(icon, label, spacer).Gap(8)
func HBox(children ...widget.Widget) *BoxWidget {
	b := Box(children...)
	b.direction = DirectionHorizontal
	return b
}

// VBox creates a new container that lays out children vertically (top to bottom).
//
// This is a convenience constructor equivalent to Box(children...).SetDirection(DirectionVertical).
// Since vertical is the default direction, VBox is primarily useful for readability
// when paired with [HBox] in the same codebase.
//
//	column := primitives.VBox(title, subtitle, body).Gap(4)
func VBox(children ...widget.Widget) *BoxWidget {
	return Box(children...)
}

// --- Fluent style methods ---

// Padding sets uniform padding on all edges.
func (b *BoxWidget) Padding(v float32) *BoxWidget {
	relayout(b, &b.style.Padding, geometry.UniformInsets(v))
	return b
}

// PaddingXY sets separate horizontal and vertical padding.
func (b *BoxWidget) PaddingXY(x, y float32) *BoxWidget {
	relayout(b, &b.style.Padding, geometry.SymmetricInsets(x, y))
	return b
}

// PaddingTop sets the top padding.
func (b *BoxWidget) PaddingTop(v float32) *BoxWidget {
	relayout(b, &b.style.Padding.Top, v)
	return b
}

// PaddingRight sets the right padding.
func (b *BoxWidget) PaddingRight(v float32) *BoxWidget {
	relayout(b, &b.style.Padding.Right, v)
	return b
}

// PaddingBottom sets the bottom padding.
func (b *BoxWidget) PaddingBottom(v float32) *BoxWidget {
	relayout(b, &b.style.Padding.Bottom, v)
	return b
}

// PaddingLeft sets the left padding.
func (b *BoxWidget) PaddingLeft(v float32) *BoxWidget {
	relayout(b, &b.style.Padding.Left, v)
	return b
}

// Paint draws with a function on top of [BoxWidget.Background] or
// [BoxWidget.Glass], and below what is in the box. nil ends it.
func (b *BoxWidget) Paint(draw func(canvas widget.Canvas, bounds geometry.Rect)) *BoxWidget {
	b.paint = draw
	b.SetNeedsRedraw(true)
	return b
}

// Background sets the background color.
func (b *BoxWidget) Background(c widget.Color) *BoxWidget {
	repaint(b, &b.style.Background, c)
	return b
}

// Rounded sets a uniform border radius.
func (b *BoxWidget) Rounded(r float32) *BoxWidget {
	repaint(b, &b.style.Radius, r)
	return b
}

// BorderStyle sets the border width and color.
func (b *BoxWidget) BorderStyle(width float32, color widget.Color) *BoxWidget {
	repaint(b, &b.style.Border, Border{Width: width, Color: color})
	return b
}

// ShadowLevel sets the elevation shadow level (0-5).
func (b *BoxWidget) ShadowLevel(level int) *BoxWidget {
	if level < 0 {
		level = 0
	}
	if level > maxShadowLevel {
		level = maxShadowLevel
	}
	repaint(b, &b.style.Shadow, Shadow{Level: level})
	return b
}

// Gap sets the spacing between children. The gap is applied in the layout
// direction: vertically for [DirectionVertical], horizontally for [DirectionHorizontal].
func (b *BoxWidget) Gap(v float32) *BoxWidget {
	relayout(b, &b.style.Gap, v)
	return b
}

// CrossAlign sets where children stand across the layout direction:
// horizontally in a VBox, vertically in an HBox. [CrossAxisStretch] makes
// them all as large as the largest one, or as the box if its parent sets
// the size.
//
// Until it is called, a VBox aligns children left and leaves them their
// width, and an HBox aligns them at the top and gives them its height where
// its parent sets one.
//
// Flutter equivalent: CrossAxisAlignment on Column/Row.
//
//	primitives.VBox(spinner).CrossAlign(primitives.CrossAxisCenter)
func (b *BoxWidget) CrossAlign(a CrossAxisAlignment) *BoxWidget {
	relayout(b, &b.crossAlign, a)
	relayout(b, &b.crossAlignSet, true)
	return b
}

// MainAlign sets how the box shares out space left over in its layout
// direction. The default is [MainAxisStart].
//
//	primitives.HBox(title, closeButton).Width(320).MainAlign(primitives.MainAxisSpaceBetween)
func (b *BoxWidget) MainAlign(a MainAxisAlignment) *BoxWidget {
	relayout(b, &b.mainAlign, a)
	return b
}

// Wrap lets children that do not fit in the layout direction continue on a
// new line, [BoxWidget.Gap] after the last one. Children keep their own
// size, also [Expanded] ones.
//
// Flutter equivalent: Wrap.
func (b *BoxWidget) Wrap(wrap bool) *BoxWidget {
	relayout(b, &b.wrap, wrap)
	return b
}

// Hug keeps the box as small as its content, also if children fill: those
// take the width or height that the others need. Without it, a filling
// child makes the box as large as its parent allows.
//
// In this menu the row is as wide as the title, and its buttons share that:
//
//	primitives.VBox(
//	    title,
//	    primitives.HBox(primitives.Expanded(yes), primitives.Expanded(no)),
//	).Hug(true)
func (b *BoxWidget) Hug(hug bool) *BoxWidget {
	relayout(b, &b.hug, hug)
	return b
}

// SetDirection sets the layout direction for child widgets.
//
//	primitives.Box(a, b, c).SetDirection(primitives.DirectionHorizontal)
func (b *BoxWidget) SetDirection(d Direction) *BoxWidget {
	relayout(b, &b.direction, d)
	return b
}

// DirectionSignal binds the layout direction to a read-only reactive signal.
// When set, the signal value takes precedence over the static direction set
// via [BoxWidget.SetDirection].
//
// Because BoxWidget is a container (not user-editable), only
// [state.ReadonlySignal] is accepted (no write-back capability is needed).
//
//	dir := state.NewSignal(primitives.DirectionHorizontal)
//	box := primitives.Box(a, b).DirectionSignal(dir)
func (b *BoxWidget) DirectionSignal(sig state.ReadonlySignal[Direction]) *BoxWidget {
	b.directionSignal = sig
	return b
}

// ResolvedDirection returns the effective layout direction.
// Priority: ReadonlySignal > Static.
func (b *BoxWidget) ResolvedDirection() Direction {
	if b.directionSignal != nil {
		return b.directionSignal.Get()
	}
	return b.direction
}

// Width sets an explicit width.
func (b *BoxWidget) Width(v float32) *BoxWidget {
	relayout(b, &b.style.ExplicitWidth, v)
	return b
}

// Height sets an explicit height.
func (b *BoxWidget) Height(v float32) *BoxWidget {
	relayout(b, &b.style.ExplicitHeight, v)
	return b
}

// MinWidthValue sets the minimum width.
func (b *BoxWidget) MinWidthValue(v float32) *BoxWidget {
	relayout(b, &b.style.MinWidth, v)
	return b
}

// MinHeightValue sets the minimum height.
func (b *BoxWidget) MinHeightValue(v float32) *BoxWidget {
	relayout(b, &b.style.MinHeight, v)
	return b
}

// MaxWidthValue sets the maximum width.
func (b *BoxWidget) MaxWidthValue(v float32) *BoxWidget {
	relayout(b, &b.style.MaxWidth, v)
	return b
}

// MaxHeightValue sets the maximum height.
func (b *BoxWidget) MaxHeightValue(v float32) *BoxWidget {
	relayout(b, &b.style.MaxHeight, v)
	return b
}

// Label sets a custom accessibility label for this container.
func (b *BoxWidget) Label(label string) *BoxWidget {
	b.accessibilityLabel = label
	return b
}

// Style returns the current box style (read-only snapshot).
func (b *BoxWidget) Style() BoxStyle {
	return b.style
}

// --- widget.Widget interface ---

// Layout calculates the box size by laying out children in the resolved
// direction (vertical or horizontal) with padding, gap and alignment, then
// constraining the result.
//
// In a right-to-left layout ([widget.LayoutDirectionOf]) the children are
// mirrored: the first child of a row is at its right, and so are start
// alignment, left padding and the left anchors of a stack.
func (b *BoxWidget) Layout(ctx widget.Context, constraints geometry.Constraints) geometry.Size {
	size := b.layoutChildren(ctx, constraints)
	if widget.LayoutDirectionOf(ctx) == widget.RightToLeft {
		b.mirrorChildren(size.Width)
	}
	return size
}

func (b *BoxWidget) layoutChildren(ctx widget.Context, constraints geometry.Constraints) geometry.Size {
	switch b.kind {
	case kindStack:
		return b.layoutStack(ctx, constraints)
	case kindDock:
		return b.layoutDock(ctx, constraints)
	case kindGrid:
		return b.layoutGrid(ctx, constraints)
	}
	if b.ResolvedDirection() == DirectionCircle {
		return b.layoutCircle(ctx, constraints)
	}
	return b.layoutFlex(ctx, constraints, axis(b.ResolvedDirection() == DirectionHorizontal))
}

// mirrorChildren moves each child that the layout just placed to where its
// mirror image is in a box of the given width.
func (b *BoxWidget) mirrorChildren(width float32) {
	for _, w := range shown(b.Children()) {
		bw, ok := w.(interface{ Bounds() geometry.Rect })
		if !ok {
			continue
		}
		r := bw.Bounds()
		setBounds(w, geometry.FromPointSize(geometry.Pt(width-r.Max.X, r.Min.Y), r.Size()))
	}
}

// Draw renders the box background, border, shadow, and then draws all children.
func (b *BoxWidget) Draw(ctx widget.Context, canvas widget.Canvas) {
	if !b.IsVisible() {
		return
	}

	bounds := b.Bounds()

	// The program draws a pane of glass, with its shadow.
	pane := b.glass != nil && composesGlass(ctx)

	// Draw shadow layers (outermost first, innermost last).
	if !b.style.Shadow.IsZero() && !pane {
		b.drawShadow(canvas, bounds)
	}

	// Draw background
	if !b.style.Background.IsTransparent() && !pane {
		if b.style.Radius > 0 {
			canvas.DrawRoundRect(bounds, b.style.Background, b.style.Radius)
		} else {
			canvas.DrawRect(bounds, b.style.Background)
		}
	}
	if b.paint != nil {
		b.paint(canvas, bounds)
	}

	// Clip children when the box has a border or rounded corners,
	// so content doesn't overflow the visual boundary.
	// Uses PushClipRoundRect for rounded corners (GPU SDF clip),
	// falls back to rectangular PushClip otherwise.
	clipChildren := !b.style.Border.IsZero() || b.style.Radius > 0
	if clipChildren {
		if b.style.Radius > 0 {
			canvas.PushClipRoundRect(bounds, b.style.Radius)
		} else {
			canvas.PushClip(bounds)
		}
	}

	// Draw children with transform offset for this box's position.
	// No viewport culling here — DrawChild skip pattern makes offscreen
	// boundary children cheap (O(1) stamp + skip). Compositor-level culling
	// via CompositorClip handles GPU texture rendering and compositing.
	// Flutter: PaintingContext.paintChild always calls paint on all children;
	// visibility culling is in the compositor (addRetained vs addToScene).
	canvas.PushTransform(bounds.Min)
	// Iterate a snapshot so a child removed from inside Draw does not shift the
	// slice or skip a sibling.
	for _, child := range b.Children() {
		widget.StampScreenOrigin(child, canvas)
		widget.DrawChild(child, ctx, canvas)
	}
	canvas.PopTransform()

	if clipChildren {
		canvas.PopClip()
	}

	// Draw border AFTER children so it renders on top of content.
	if !b.style.Border.IsZero() {
		if b.style.Radius > 0 {
			canvas.StrokeRoundRect(bounds, b.style.Border.Color, b.style.Radius, b.style.Border.Width)
		} else {
			canvas.StrokeRect(bounds, b.style.Border.Color, b.style.Border.Width)
		}
	}
}

// drawShadow draws the shadow's layers, the largest first. Their alphas
// add up to the falloff of a blurred box; see [shadowLayers]. Those an opaque
// box would cover are left out.
func (b *BoxWidget) drawShadow(canvas widget.Canvas, bounds geometry.Rect) {
	opaque := b.style.Background.A >= 1
	for _, layer := range shadowLayers(b.style.Shadow.Level, b.style.Radius) {
		r := bounds.Expand(layer.spread).TranslateXY(0, layer.offsetY)
		if r.Width() <= 0 || r.Height() <= 0 || opaque && bounds.Union(r) == bounds {
			continue
		}
		radius := min(layer.radius, r.Width()/2, r.Height()/2)
		canvas.DrawRoundRect(r, widget.RGBA(0, 0, 0, layer.alpha), radius)
	}
}

// Event dispatches the event to children. Returns true if any child consumed it.
func (b *BoxWidget) Event(ctx widget.Context, e event.Event) bool {
	if !b.IsVisible() || !b.IsEnabled() {
		return false
	}

	// For mouse events, translate position to local coordinates and
	// dispatch only to children whose bounds contain the position.
	if me, ok := e.(*event.MouseEvent); ok {
		return b.dispatchMouseEvent(ctx, me)
	}

	// For wheel events, translate position to local coordinates
	// so hit-testing in children works correctly.
	if we, ok := e.(*event.WheelEvent); ok {
		return b.dispatchWheelEvent(ctx, we)
	}

	// Non-mouse events (keyboard, focus) broadcast to all children. Snapshot
	// the list once so a child removed during dispatch does not shift it.
	children := b.Children()
	for i := len(children) - 1; i >= 0; i-- {
		if children[i].Event(ctx, e) {
			return true
		}
	}
	return false
}

// dispatchMouseEvent translates mouse coordinates to Box-local space
// and dispatches only to children whose bounds contain the position.
// This mirrors PushTransform(bounds.Min) used in Draw.
func (b *BoxWidget) dispatchMouseEvent(ctx widget.Context, e *event.MouseEvent) bool {
	local := *e
	local.Position = e.Position.Sub(b.Bounds().Min)

	children := b.Children()
	for i := len(children) - 1; i >= 0; i-- {
		child := children[i]
		if bw, ok := child.(interface{ Bounds() geometry.Rect }); ok {
			if !bw.Bounds().Contains(local.Position) {
				continue
			}
		}
		if child.Event(ctx, &local) {
			return true
		}
	}
	return false
}

// dispatchWheelEvent translates wheel event position to Box-local space
// and dispatches to children whose bounds contain the position.
func (b *BoxWidget) dispatchWheelEvent(ctx widget.Context, e *event.WheelEvent) bool {
	local := *e
	local.Position = e.Position.Sub(b.Bounds().Min)

	children := b.Children()
	for i := len(children) - 1; i >= 0; i-- {
		child := children[i]
		if bw, ok := child.(interface{ Bounds() geometry.Rect }); ok {
			if !bw.Bounds().Contains(local.Position) {
				continue
			}
		}
		if child.Event(ctx, &local) {
			return true
		}
	}
	return false
}

// --- a11y.Accessible interface ---

// AccessibilityRole returns [a11y.RoleGenericContainer].
func (b *BoxWidget) AccessibilityRole() a11y.Role {
	return a11y.RoleGenericContainer
}

// AccessibilityLabel returns the custom label, or empty string if none set.
func (b *BoxWidget) AccessibilityLabel() string {
	return b.accessibilityLabel
}

// AccessibilityHint returns an empty string. Containers typically have no hint.
func (b *BoxWidget) AccessibilityHint() string {
	return ""
}

// AccessibilityValue returns an empty string. Containers have no value.
func (b *BoxWidget) AccessibilityValue() string {
	return ""
}

// AccessibilityState returns the default state.
func (b *BoxWidget) AccessibilityState() a11y.State {
	return a11y.State{
		Disabled: !b.IsEnabled(),
		Hidden:   !b.IsVisible(),
	}
}

// AccessibilityActions returns nil. Containers have no actions.
func (b *BoxWidget) AccessibilityActions() []a11y.Action {
	return nil
}

// applyExplicitConstraints integrates explicit dimensions and min/max into
// the parent constraints.
func (b *BoxWidget) applyExplicitConstraints(c geometry.Constraints) geometry.Constraints {
	if b.style.ExplicitWidth > 0 {
		c.MinWidth = b.style.ExplicitWidth
		c.MaxWidth = b.style.ExplicitWidth
	}
	if b.style.ExplicitHeight > 0 {
		c.MinHeight = b.style.ExplicitHeight
		c.MaxHeight = b.style.ExplicitHeight
	}
	if b.style.MinWidth > 0 && b.style.MinWidth > c.MinWidth {
		c.MinWidth = b.style.MinWidth
	}
	if b.style.MinHeight > 0 && b.style.MinHeight > c.MinHeight {
		c.MinHeight = b.style.MinHeight
	}
	if b.style.MaxWidth > 0 && b.style.MaxWidth < c.MaxWidth {
		c.MaxWidth = b.style.MaxWidth
	}
	if b.style.MaxHeight > 0 && b.style.MaxHeight < c.MaxHeight {
		c.MaxHeight = b.style.MaxHeight
	}
	return c
}

// Mount creates signal bindings for push-based invalidation.
// Implements [widget.Lifecycle].
func (b *BoxWidget) Mount(ctx widget.Context) {
	sched := ctx.Scheduler()
	if sched == nil {
		return
	}
	if b.directionSignal != nil {
		binding := state.BindToSchedulerLayout(b.directionSignal, b, sched)
		b.AddBinding(binding)
	}
}

// Unmount is called when the box widget is removed from the widget tree.
// Implements [widget.Lifecycle].
func (b *BoxWidget) Unmount() {
	// Bindings are cleaned up automatically by WidgetBase.CleanupBindings().
}

// Compile-time interface checks.
var (
	_ widget.Widget    = (*BoxWidget)(nil)
	_ a11y.Accessible  = (*BoxWidget)(nil)
	_ widget.Lifecycle = (*BoxWidget)(nil)
)
