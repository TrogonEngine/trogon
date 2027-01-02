package primitives

import (
	"time"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// ThemeScopeWidget overrides the theme for a subtree of widgets.
//
// All descendants of a ThemeScopeWidget receive the scoped ThemeProvider
// instead of the application-level theme. This enables use cases like a
// dark dialog inside a light application, a branded section, or a
// high-contrast widget region.
//
// ThemeScopeWidget is transparent to layout: it delegates sizing entirely
// to its single child. If the scope has no child, it reports zero size.
//
// Nested ThemeScopeWidgets follow the "nearest wins" rule, matching the
// Flutter InheritedWidget pattern. The priority chain is:
//
//	Widget override > Nearest ThemeScope > App theme > Default
//
// The fonts of text follow the same chain, except that a theme which chooses
// none leaves the outer ones in place; see [ThemeScopeWidget.ScopeContext].
//
// Create a ThemeScopeWidget with the [ThemeScope] constructor.
//
// Example:
//
//	darkTheme := material3.NewDark(widget.Hex(0x6750A4))
//	scoped := primitives.ThemeScope(darkTheme,
//	    primitives.Text("Dark text"),
//	    primitives.Box(
//	        primitives.Text("Also dark"),
//	    ).Padding(8),
//	)
type ThemeScopeWidget struct {
	widget.WidgetBase

	theme     widget.ThemeProvider
	direction widget.ReadingDirection // of the layout, or Auto to keep the parent's
	child     widget.Widget
}

// ThemeScope creates a new ThemeScopeWidget that overrides the theme for
// the given children.
//
// If multiple children are provided, they are wrapped in a Box container
// for vertical layout. A single child is used directly. If no children
// are provided, the scope has no child and reports zero size.
//
// The theme parameter must not be nil; passing nil causes ThemeScope to
// behave as if no theme override is applied (the parent context theme
// is used).
func ThemeScope(theme widget.ThemeProvider, children ...widget.Widget) *ThemeScopeWidget {
	ts := &ThemeScopeWidget{
		theme: theme,
	}
	ts.SetVisible(true)
	ts.SetEnabled(true)

	switch len(children) {
	case 0:
		// No child.
	case 1:
		ts.child = children[0]
	default:
		ts.child = Box(children...)
	}

	// ADR-028: parent chain for upward dirty propagation.
	// Flutter: RenderObject.adoptChild sets parent on each child.
	if ts.child != nil {
		type parentSetter interface{ SetParent(widget.Widget) }
		if ps, ok := ts.child.(parentSetter); ok {
			ps.SetParent(ts)
		}
	}

	return ts
}

// Theme returns the ThemeProvider set on this scope.
func (ts *ThemeScopeWidget) Theme() widget.ThemeProvider {
	return ts.theme
}

// SetTheme changes the scoped theme. If it chooses other fonts, the subtree is
// laid out again.
func (ts *ThemeScopeWidget) SetTheme(theme widget.ThemeProvider) {
	before := scopeFonts(widget.TextFonts{}, ts.theme)
	ts.theme = theme
	if !scopeFonts(widget.TextFonts{}, theme).Equal(before) {
		ts.MarkNeedsLayout()
		widget.InvalidateLayoutTree(ts)
	}
}

// Layout delegates sizing to the child widget, passing a context with
// the overridden theme.
func (ts *ThemeScopeWidget) Layout(ctx widget.Context, constraints geometry.Constraints) geometry.Size {
	scoped := ts.ScopeContext(ctx)

	if ts.child == nil {
		size := constraints.Constrain(geometry.Sz(0, 0))
		ts.SetBounds(geometry.FromPointSize(ts.Position(), size))
		return size
	}

	size := widget.LayoutChild(ts.child, scoped, constraints)

	// Position the child at origin (no offset).
	ts.child.(interface{ SetBounds(geometry.Rect) }).SetBounds(
		geometry.FromPointSize(geometry.Pt(0, 0), size),
	)

	ts.SetBounds(geometry.FromPointSize(ts.Position(), size))
	return size
}

// LayoutFlex returns what the child does with the space it gets.
func (ts *ThemeScopeWidget) LayoutFlex(horizontal bool) widget.Flex {
	if ts.child == nil {
		return widget.FlexRigid
	}
	return widget.LayoutFlexOf(ts.child, horizontal)
}

// Draw renders the child with the scoped theme context.
func (ts *ThemeScopeWidget) Draw(ctx widget.Context, canvas widget.Canvas) {
	if !ts.IsVisible() {
		return
	}

	if ts.child == nil {
		return
	}

	scoped := ts.ScopeContext(ctx)
	defer widget.UseTextFonts(scoped, canvas)()
	canvas.PushTransform(ts.Bounds().Min)
	widget.StampScreenOrigin(ts.child, canvas)
	ts.child.Draw(scoped, canvas)
	canvas.PopTransform()
}

// Event dispatches events to the child with the scoped theme context.
func (ts *ThemeScopeWidget) Event(ctx widget.Context, e event.Event) bool {
	if !ts.IsVisible() || !ts.IsEnabled() {
		return false
	}

	if ts.child == nil {
		return false
	}

	scoped := ts.ScopeContext(ctx)

	// Translate mouse events to local coordinates.
	if me, ok := e.(*event.MouseEvent); ok {
		local := *me
		local.Position = me.Position.Sub(ts.Bounds().Min)
		return ts.child.Event(scoped, &local)
	}

	return ts.child.Event(scoped, e)
}

// Children returns the child widget, or nil if none.
func (ts *ThemeScopeWidget) Children() []widget.Widget {
	if ts.child == nil {
		return nil
	}
	return []widget.Widget{ts.child}
}

// ScopeContext implements [widget.ContextScoper]. It returns parent with the
// scoped theme in place of its own, or parent itself if the scope has none.
//
// Text uses the fonts the scoped theme chooses. If that theme names no family,
// or no fallback, the parent's applies: a dark panel keeps the fonts of the app
// around it.
//
// A scope made by [DirectionScope] keeps the parent's theme and sets the
// layout direction instead.
func (ts *ThemeScopeWidget) ScopeContext(parent widget.Context) widget.Context {
	if ts.theme == nil && ts.direction == widget.ReadingAuto {
		return parent
	}
	theme := ts.theme
	if theme == nil {
		theme = parent.ThemeProvider()
	}
	fonts := scopeFonts(widget.TextFontsOf(parent), ts.theme)
	dir := ts.direction.Or(widget.LayoutDirectionOf(parent))
	switch p := parent.(type) {
	case *widget.ContextImpl:
		return &themeScopeContextImpl{ContextImpl: p, theme: theme, fonts: fonts, direction: dir}
	case *themeScopeContextImpl:
		return &themeScopeContextImpl{ContextImpl: p.ContextImpl, theme: theme, fonts: fonts, direction: dir}
	}
	return &themeScopeContext{parent: parent, theme: theme, fonts: fonts, direction: dir}
}

// DirectionScope lays out its children in a direction: a row of a
// [widget.RightToLeft] scope has its first child at the right, start padding
// and alignment are at the right, and text with no letters of its own
// direction starts at the right. A [widget.LeftToRight] scope keeps a part
// of a mirrored layout as it is, such as a media player's controls.
//
// The direction of a whole window is set with [widget.SetLayoutDirection].
// Like [ThemeScope], it takes several children into a column.
func DirectionScope(d widget.ReadingDirection, children ...widget.Widget) *ThemeScopeWidget {
	ts := ThemeScope(nil, children...)
	ts.direction = d
	return ts
}

// Direction returns the direction a [DirectionScope] sets, or
// [widget.ReadingAuto] if it keeps the parent's.
func (ts *ThemeScopeWidget) Direction() widget.ReadingDirection { return ts.direction }

// SetDirection changes the layout direction of the scope and lays the subtree
// out again.
func (ts *ThemeScopeWidget) SetDirection(d widget.ReadingDirection) {
	if d == ts.direction {
		return
	}
	ts.direction = d
	ts.MarkNeedsLayout()
	widget.InvalidateLayoutTree(ts)
}

// scopeFonts returns the parent's fonts with the theme's choices applied.
func scopeFonts(fonts widget.TextFonts, theme widget.ThemeProvider) widget.TextFonts {
	p, ok := theme.(widget.TextFontProvider)
	if !ok {
		return fonts
	}
	own := p.TextFonts()
	if own.Family != "" {
		fonts.Family = own.Family
	}
	if own.Fallback != nil {
		fonts.Fallback = own.Fallback
	}
	return fonts
}

// themeScopeContextImpl is the window's context with another theme. Embedding
// it keeps the optional interfaces, such as [widget.AnimationScheduler] and
// [widget.PointerCapturer], that widgets look for on their context.
type themeScopeContextImpl struct {
	*widget.ContextImpl
	theme     widget.ThemeProvider
	fonts     widget.TextFonts
	direction widget.ReadingDirection
}

// Value implements [widget.ValueProvider], with the scope's layout direction.
func (c *themeScopeContextImpl) Value(key any) any {
	if k, v := widget.LayoutDirectionValue(c.direction); key == k {
		return v
	}
	return c.ContextImpl.Value(key)
}

// ThemeProvider returns the overridden theme instead of the window's theme.
func (c *themeScopeContextImpl) ThemeProvider() widget.ThemeProvider { return c.theme }

// TextFonts implements [widget.TextFontProvider].
func (c *themeScopeContextImpl) TextFonts() widget.TextFonts { return c.fonts }

// themeScopeContext wraps any other parent Context and overrides ThemeProvider.
//
// All other methods delegate to the parent context unchanged.
type themeScopeContext struct {
	parent    widget.Context
	theme     widget.ThemeProvider
	fonts     widget.TextFonts
	direction widget.ReadingDirection
}

// TextFonts implements [widget.TextFontProvider].
func (c *themeScopeContext) TextFonts() widget.TextFonts { return c.fonts }

func (c *themeScopeContext) RequestFocus(w widget.Widget)       { c.parent.RequestFocus(w) }
func (c *themeScopeContext) ReleaseFocus(w widget.Widget)       { c.parent.ReleaseFocus(w) }
func (c *themeScopeContext) IsFocused(w widget.Widget) bool     { return c.parent.IsFocused(w) }
func (c *themeScopeContext) FocusedWidget() widget.Widget       { return c.parent.FocusedWidget() }
func (c *themeScopeContext) Now() time.Time                     { return c.parent.Now() }
func (c *themeScopeContext) DeltaTime() time.Duration           { return c.parent.DeltaTime() }
func (c *themeScopeContext) Invalidate()                        { c.parent.Invalidate() }
func (c *themeScopeContext) InvalidateRect(r geometry.Rect)     { c.parent.InvalidateRect(r) }
func (c *themeScopeContext) Cursor() widget.CursorType          { return c.parent.Cursor() }
func (c *themeScopeContext) SetCursor(cursor widget.CursorType) { c.parent.SetCursor(cursor) }
func (c *themeScopeContext) Scale() float32                     { return c.parent.Scale() }
func (c *themeScopeContext) OverlayManager() widget.OverlayManager {
	return c.parent.OverlayManager()
}

// Value implements [widget.ValueProvider].
func (c *themeScopeContext) Value(key any) any {
	if k, v := widget.LayoutDirectionValue(c.direction); key == k {
		return v
	}
	if p, ok := c.parent.(widget.ValueProvider); ok {
		return p.Value(key)
	}
	return nil
}
func (c *themeScopeContext) WindowSize() geometry.Size      { return c.parent.WindowSize() }
func (c *themeScopeContext) Scheduler() widget.SchedulerRef { return c.parent.Scheduler() }

// ThemeProvider returns the overridden theme instead of the parent's theme.
func (c *themeScopeContext) ThemeProvider() widget.ThemeProvider {
	return c.theme
}

// Compile-time interface checks.
var (
	_ widget.Widget           = (*ThemeScopeWidget)(nil)
	_ widget.ContextScoper    = (*ThemeScopeWidget)(nil)
	_ widget.Context          = (*themeScopeContext)(nil)
	_ widget.Context          = (*themeScopeContextImpl)(nil)
	_ widget.TextFontProvider = (*themeScopeContext)(nil)
	_ widget.ValueProvider    = (*themeScopeContext)(nil)
	_ widget.TextFontProvider = (*themeScopeContextImpl)(nil)
)
