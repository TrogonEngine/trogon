package widget

import "slices"

// TextFonts selects the fonts that text without a [TextStyle.FontFamily] is
// measured and painted with, and where any text finds glyphs its own family
// lacks. Families are named as they were registered, and a name that is not
// registered is skipped.
//
// TextFonts belong to a theme, so every app, and every subtree under a
// primitives.ThemeScope, can have its own. The registered fonts the names refer
// to are shared by the whole process.
type TextFonts struct {
	// Family is the default font family. Empty means the embedded font.
	Family string

	// Fallback lists the families to search, in order, for a character the
	// text's own family has no glyph for. The embedded font is searched only
	// if the list names it ("Inter"). A character that none of them has is
	// painted as the missing glyph of the text's own family.
	Fallback []string
}

// Equal reports whether f and g select the same fonts.
func (f TextFonts) Equal(g TextFonts) bool {
	return f.Family == g.Family && slices.Equal(f.Fallback, g.Fallback)
}

// TextFontProvider is an optional interface for a [ThemeProvider] that chooses
// the fonts of the text it themes. A [Context] may implement it as well, to
// override what its theme says. Use [TextFontsOf] to query it.
type TextFontProvider interface {
	TextFonts() TextFonts
}

// TextFontSetter is an optional interface for canvases whose text methods,
// such as [Canvas.DrawText] and [Canvas.MeasureText], can use other fonts than
// the embedded one. A canvas starts out with the zero [TextFonts].
type TextFontSetter interface {
	SetTextFonts(fonts TextFonts)
	TextFonts() TextFonts
}

// ContextScoper is an optional interface for widgets that hand their children
// a different [Context] from the one they receive, such as
// primitives.ThemeScope. Code that reaches a widget without going through the
// Layout, Draw or Event of its ancestors calls ScopeContext on each of them, so
// the widget sees the same context either way.
type ContextScoper interface {
	ScopeContext(parent Context) Context
}

// TextFontsOf returns the fonts text is measured and painted with under ctx.
// The result is the zero value, the embedded font alone, if ctx is nil or its
// theme chooses none.
func TextFontsOf(ctx Context) TextFonts {
	if ctx == nil {
		return TextFonts{}
	}
	if p, ok := ctx.(TextFontProvider); ok {
		return p.TextFonts()
	}
	if p, ok := ctx.ThemeProvider().(TextFontProvider); ok {
		return p.TextFonts()
	}
	return TextFonts{}
}

// UseTextFonts makes canvas paint text with the fonts of ctx, so that it
// matches what was measured under ctx, and returns a function that restores
// the previous fonts. [DrawTree] calls it, so a widget needs it only to draw
// children under a context of its own.
func UseTextFonts(ctx Context, canvas Canvas) (restore func()) {
	setter, ok := canvas.(TextFontSetter)
	if !ok || ctx == nil {
		return func() {}
	}
	previous := setter.TextFonts()
	setter.SetTextFonts(TextFontsOf(ctx))
	return func() { setter.SetTextFonts(previous) }
}

// scopeContext returns the context the children of w receive when w receives
// ctx.
func scopeContext(w Widget, ctx Context) Context {
	if s, ok := w.(ContextScoper); ok && ctx != nil {
		return s.ScopeContext(ctx)
	}
	return ctx
}
