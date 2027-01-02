package primitives

import (
	"math"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/bidi"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// defaultFontSize is the font size used when none is specified.
const defaultFontSize float32 = 14

// defaultLineHeight is the nominal line height multiplier reported by
// [TextWidget.Style] until [TextWidget.LineHeight] sets one. Layout uses the
// font's own line height instead.
const defaultLineHeight float32 = 1.2

// TextStyle holds all visual styling for a [TextWidget].
type TextStyle struct {
	FontSize   float32
	Color      widget.Color
	Bold       bool
	Italic     bool
	Align      TextAlign
	MaxLines   int
	Overflow   TextOverflow
	LineHeight float32

	// Weight is the CSS weight, 1 to 1000, for a family with more weights
	// than regular and bold. It wins over Bold; 0 leaves the weight to Bold.
	Weight int

	// NoWrap keeps each line of the text whole, however wide: lines break
	// only at newlines. See [TextWidget.Wrap].
	NoWrap bool

	// FontFamily specifies a custom font family name (e.g., "NotoSansCJK").
	// When empty (the default), the theme's family is used, or the embedded
	// Inter font if the theme chooses none; see [widget.TextFonts].
	// Custom fonts must be registered via the plugin system or font registry
	// before they can be referenced here.
	FontFamily string

	// Direction is the direction of the text's paragraphs. The zero value
	// takes it from the first letter that has one, or else from the layout
	// ([widget.LayoutDirectionOf]). It orders text that mixes directions and
	// says which edge [TextAlignStart] is.
	Direction widget.ReadingDirection
}

// TextWidget displays static or reactive text content.
//
// TextWidget implements [widget.Widget] and [a11y.Accessible].
//
// Create a TextWidget with [Text] (static) or [TextFn] (reactive).
//
// # Theme-Aware Default Color
//
// By default, TextWidget uses the theme's OnSurface color for text
// when a ThemeProvider is available on the context. If no theme is set,
// the fallback is [widget.ColorBlack]. An explicit call to [TextWidget.Color]
// always takes precedence over the theme default.
//
// # Wrapping
//
// Text wider than the width its parent offers wraps at spaces, and the widget
// grows in height. A word too long for a line of its own is split between
// characters, and a newline always starts a new line. [TextWidget.MaxLines]
// limits the number of lines, and so does a bounded height: lines that do not
// fit are not drawn. With a single line allowed, text is never wrapped, so a
// label in a row of fixed height stays on one line. [TextWidget.Ellipsis]
// marks text that was cut off. [TextWidget.Wrap] turns wrapping off.
//
// # Fonts of the host
//
// A text given a [widget.ParagraphShaper] with [TextWidget.Shaper] is laid
// out, wrapped and painted by it, in the fonts the host registered with it,
// unless it has effects.
type TextWidget struct {
	widget.WidgetBase

	style         TextStyle
	content       string
	fn            func() string
	contentSignal state.ReadonlySignal[string]
	colorExplicit bool // true when Color() was called explicitly

	lineHeightExplicit bool // true when LineHeight() was called explicitly

	minFontSize float32 // 0 keeps the size
	fitted      float32 // the font size of laidOut, if it is smaller

	laidOut textLayout // result of the last line breaking

	antialias       *textfx.Antialias // nil is that of the window
	antialiasSignal state.ReadonlySignal[textfx.Antialias]

	effects       []textfx.Effect
	effectsFn     func() []textfx.Effect
	effectsSignal state.ReadonlySignal[[]textfx.Effect]
	painter       render.EffectPainter

	shaper widget.ParagraphShaper // nil paints with the canvas
	shaped shapedPicture          // what the shaper laid out last, painted
}

// textLayout is text broken into lines, with the inputs that produced them.
type textLayout struct {
	text       string
	style      TextStyle
	dir        widget.ReadingDirection // resolved, LeftToRight or RightToLeft
	fonts      widget.TextFonts
	lines      []string
	lineHeight float32
	width      float32
	short      bool // whether text is missing
	cut        bool // the same, without dots that say so

	para      widget.TextParagraph // laid out by the shaper, or nil
	paraWidth float64              // the width para was wrapped at, 0 for none
}

// Text creates a new text widget with static content.
//
//	label := primitives.Text("Hello World").FontSize(18).Bold()
func Text(content string) *TextWidget {
	t := &TextWidget{
		content: content,
		style: TextStyle{
			FontSize:   defaultFontSize,
			Color:      widget.ColorBlack,
			LineHeight: defaultLineHeight,
		},
	}
	t.SetVisible(true)
	t.SetEnabled(true)
	return t
}

// TextFn creates a new text widget with reactive content.
//
// The function fn is called during layout and draw to obtain the current
// text. When the function reads a signal's value, changes to that signal
// will cause re-layout and re-draw when the binding is set up externally.
//
//	counter := state.NewSignal(0)
//	label := primitives.TextFn(func() string {
//	    return fmt.Sprintf("Count: %d", counter.Get())
//	}).FontSize(14)
func TextFn(fn func() string) *TextWidget {
	t := &TextWidget{
		fn: fn,
		style: TextStyle{
			FontSize:   defaultFontSize,
			Color:      widget.ColorBlack,
			LineHeight: defaultLineHeight,
		},
	}
	t.SetVisible(true)
	t.SetEnabled(true)
	return t
}

// ContentSignal binds the text content to a read-only reactive signal.
// When set, the signal value takes precedence over both [TextFn] and static
// content set via [Text].
//
// Because TextWidget is display-only, only [state.ReadonlySignal] is accepted
// (no write-back capability is needed).
//
//	name := state.NewSignal("Alice")
//	label := primitives.Text("").ContentSignal(name).FontSize(14)
func (t *TextWidget) ContentSignal(sig state.ReadonlySignal[string]) *TextWidget {
	t.contentSignal = sig
	return t
}

// --- Effects ---

// Effects paints the text with effects, the first at the bottom, or plainly if
// there are none:
//
//	title := primitives.Text("GAME OVER").FontSize(96).Effects(
//	    textfx.Shadow{Y: 6, Blur: 8, Paint: textfx.Solid(widget.RGBA(0, 0, 0, .5))},
//	    textfx.Outline{Width: 4, Paint: textfx.Solid(widget.Hex(0x2A0500))},
//	    textfx.Fill{Paint: textfx.Paint{Colors: []widget.Color{top, bottom}, Angle: 90}},
//	)
//
// The letters stand where they would without effects. Only a GPU, which puts
// the letters of small plain texts on whole pixels, sets those up to a few
// pixels apart. Effects that reach beyond the letters do not change the layout:
// give the text room where others must not touch it. A container that clips its
// content, such as a scroll view, clips them too. Effects that move keep the
// window drawing as long as the text can be seen.
//
// A glyph without an outline, such as a color emoji, is left out, as it is
// from a plain text. A text of more than 8192 pixels of the display in width or
// height has no effects but the color of its fill, and neither has one on a
// canvas that is no [widget.ScaledImageDrawer].
func (t *TextWidget) Effects(effects ...textfx.Effect) *TextWidget {
	t.effects = slices.Clone(effects)
	t.SetNeedsRedraw(true)
	return t
}

// EffectsFn paints the text with the effects that fn returns. It is called each
// time the text is drawn, and more often to see how far they reach, so it
// should be cheap. When fn reads a signal's value, changes to that
// signal cause a re-draw when the binding is set up externally. fn must not
// change a list that it has returned.
func (t *TextWidget) EffectsFn(fn func() []textfx.Effect) *TextWidget {
	t.effectsFn = fn
	t.SetNeedsRedraw(true)
	return t
}

// EffectsSignal binds the effects to a read-only reactive signal. When set, the
// signal value takes precedence over both [TextWidget.EffectsFn] and
// [TextWidget.Effects].
func (t *TextWidget) EffectsSignal(sig state.ReadonlySignal[[]textfx.Effect]) *TextWidget {
	t.effectsSignal = sig
	t.SetNeedsRedraw(true)
	return t
}

// CurrentEffects returns the effects that the text is painted with.
//
// Resolution priority: [TextWidget.EffectsSignal] > [TextWidget.EffectsFn] >
// [TextWidget.Effects].
func (t *TextWidget) CurrentEffects() []textfx.Effect {
	if t.effectsSignal != nil {
		return t.effectsSignal.Get()
	}
	if t.effectsFn != nil {
		return t.effectsFn()
	}
	return t.effects
}

// Antialias sets how smooth the edges of the letters and of their effects are.
// A text that does not call it has what the window says; see [TextSettings].
//
// [textfx.Normal] without effects is drawn as any text. All others are painted
// on the CPU, once, and take about four times as long with [textfx.High]. The
// letters stand in the same place with each of them.
func (t *TextWidget) Antialias(a textfx.Antialias) *TextWidget {
	t.antialias = &a
	t.SetNeedsRedraw(true)
	return t
}

// AntialiasSignal binds the antialiasing to a read-only reactive signal. When
// set, the signal value takes precedence over [TextWidget.Antialias].
func (t *TextWidget) AntialiasSignal(sig state.ReadonlySignal[textfx.Antialias]) *TextWidget {
	t.antialiasSignal = sig
	t.SetNeedsRedraw(true)
	return t
}

// settings returns those of the window, with what the text chooses itself.
func (t *TextWidget) settings(ctx widget.Context) TextSettings {
	s := TextSettingsOf(ctx)
	if t.antialiasSignal != nil {
		s.Antialias = t.antialiasSignal.Get()
	} else if t.antialias != nil {
		s.Antialias = *t.antialias
	}
	return s
}

// PaintOverflow returns how far the effects reach outside the widget.
// Implements [widget.PaintOverflower].
func (t *TextWidget) PaintOverflow() geometry.Insets {
	return t.painter.Overflow(t.CurrentEffects(), t.Bounds().Size())
}

// --- Fluent style methods ---

// FontSize sets the font size in logical pixels.
func (t *TextWidget) FontSize(size float32) *TextWidget {
	relayout(t, &t.style.FontSize, size)
	return t
}

// MinFontSize lets the font get smaller, down to size, where the text would
// otherwise be cut off or a word split between two lines. Zero, the default,
// keeps the size that [TextWidget.FontSize] sets.
func (t *TextWidget) MinFontSize(size float32) *TextWidget {
	relayout(t, &t.minFontSize, max(0, size))
	return t
}

// FittedFontSize returns the size that the text was last laid out with. It is
// less than that of [TextWidget.Style] if [TextWidget.MinFontSize] allows it.
func (t *TextWidget) FittedFontSize() float32 { return t.textStyle().FontSize }

// Color sets the text color explicitly.
//
// An explicit color always takes precedence over the theme's default
// OnSurface color.
func (t *TextWidget) Color(c widget.Color) *TextWidget {
	repaint(t, &t.style.Color, c)
	repaint(t, &t.colorExplicit, true)
	return t
}

// Bold enables bold font weight.
func (t *TextWidget) Bold() *TextWidget {
	relayout(t, &t.style.Bold, true)
	return t
}

// Italic enables italic font style.
func (t *TextWidget) Italic() *TextWidget {
	relayout(t, &t.style.Italic, true)
	return t
}

// Weight sets the CSS weight of the font, 1 to 1000, such as 300 for light
// or 900 for black, for a family that has more weights than regular and bold.
// It wins over [TextWidget.Bold]; 0 leaves the weight to Bold. Without a face
// of that weight the family's closest one is used.
func (t *TextWidget) Weight(w int) *TextWidget {
	relayout(t, &t.style.Weight, min(max(w, 0), 1000))
	return t
}

// Wrap turns wrapping at the widget's width on, as it is by default, or off.
// Without it each line of the text stays whole, and breaks only at newlines:
// a line wider than the widget is cut off, or ends in dots with
// [TextWidget.Ellipsis].
func (t *TextWidget) Wrap(on bool) *TextWidget {
	relayout(t, &t.style.NoWrap, !on)
	return t
}

// FontFamily sets a custom font family name.
//
// The font must be registered via the plugin system's [plugin.AssetLoader]
// or [render.RegisterFontFamily] before it can be used. When set, the
// widget will use [widget.StyledTextDrawer] to render text with the custom
// font, falling back to the standard [widget.Canvas.DrawText] with Inter
// if the canvas does not support styled text.
//
// Example:
//
//	label := primitives.Text("CJK").FontFamily("NotoSansCJK").FontSize(18)
func (t *TextWidget) FontFamily(name string) *TextWidget {
	relayout(t, &t.style.FontFamily, name)
	return t
}

// Align sets horizontal text alignment.
func (t *TextWidget) Align(a TextAlign) *TextWidget {
	relayout(t, &t.style.Align, a)
	return t
}

// Direction sets the direction of the text's paragraphs; see
// [TextStyle.Direction].
func (t *TextWidget) Direction(d widget.ReadingDirection) *TextWidget {
	relayout(t, &t.style.Direction, d)
	return t
}

// direction returns the direction of the paragraphs of text under ctx.
func (t *TextWidget) direction(ctx widget.Context, text string) widget.ReadingDirection {
	if d := t.style.Direction; d != widget.ReadingAuto {
		return d
	}
	switch bidi.FirstStrong(text) {
	case bidi.LeftToRight:
		return widget.LeftToRight
	case bidi.RightToLeft:
		return widget.RightToLeft
	}
	if ctx == nil {
		return widget.LeftToRight
	}
	return widget.LayoutDirectionOf(ctx)
}

// MaxLines limits the number of displayed lines. Zero means unlimited.
// MaxLines(1) turns wrapping off.
func (t *TextWidget) MaxLines(n int) *TextWidget {
	relayout(t, &t.style.MaxLines, n)
	return t
}

// Ellipsis enables truncation with "..." when text overflows: the last line
// that fits ends in "..." if more text follows it.
func (t *TextWidget) Ellipsis() *TextWidget {
	relayout(t, &t.style.Overflow, TextOverflowEllipsis)
	return t
}

// LineHeight sets the line height as a multiple of the font size.
//
// Until it is called, lines are as tall as the font asks for: its ascent,
// descent and line gap, which for the default font is about 1.2 times the
// font size.
func (t *TextWidget) LineHeight(v float32) *TextWidget {
	// The first call counts even when it repeats the default, which until
	// then only stands for the font's own line height.
	relayout(t, &t.style.LineHeight, v)
	relayout(t, &t.lineHeightExplicit, true)
	return t
}

// Style returns the current text style (read-only snapshot).
func (t *TextWidget) Style() TextStyle {
	return t.style
}

// Content returns the current text content.
//
// Resolution priority: [ContentSignal] > [TextFn] > static [Text].
func (t *TextWidget) Content() string {
	if t.contentSignal != nil {
		return t.contentSignal.Get()
	}
	if t.fn != nil {
		return t.fn()
	}
	return t.content
}

// IsReactive returns true if the widget uses a function or signal for its content.
func (t *TextWidget) IsReactive() bool {
	return t.contentSignal != nil || t.fn != nil
}

// --- widget.Widget interface ---

// Layout measures the text and returns the constrained size.
//
// The size comes from the metrics of the font the text is painted with: glyph
// advances for the width, and ascent, descent and line gap for the height
// unless [TextWidget.LineHeight] overrides it. Text wider than a bounded
// maximum width wraps; see [TextWidget].
func (t *TextWidget) Layout(ctx widget.Context, constraints geometry.Constraints) geometry.Size {
	text := t.Content()
	var size geometry.Size
	if text != "" {
		t.breakLines(ctx, text, geometry.Sz(constraints.MaxWidth, constraints.MaxHeight))
		size = geometry.Sz(t.laidOut.width, float32(len(t.laidOut.lines))*t.laidOut.lineHeight)
		if p := t.laidOut.para; p != nil {
			w, h := p.Size()
			size = geometry.Sz(float32(math.Ceil(w)), float32(math.Ceil(h)))
		}
	}
	resultSize := constraints.Constrain(size)
	t.SetBounds(geometry.FromPointSize(t.Position(), resultSize))
	return resultSize
}

// LayoutProblems reports a text that is cut off. [widget.LayoutProblems]
// collects it.
func (t *TextWidget) LayoutProblems() []widget.LayoutProblem {
	if t.Content() == "" || !t.laidOut.cut {
		return nil
	}
	return []widget.LayoutProblem{{Widget: t, Child: t, Kind: widget.ProblemTextCut}}
}

// LayoutFlex lets the text get narrower, where it wraps, but not lower, unless it may
// end in "...".
func (t *TextWidget) LayoutFlex(horizontal bool) widget.Flex {
	if horizontal || t.style.Overflow == TextOverflowEllipsis {
		return widget.FlexShrink
	}
	return widget.FlexRigid
}

// Draw renders the text content.
//
// The text color is resolved with the following priority:
//  1. Explicit color set via [TextWidget.Color] (always wins)
//  2. ThemeProvider's OnSurface color (if a theme is active)
//  3. [widget.ColorBlack] (fallback when no theme is set)
//
// When a custom [TextWidget.FontFamily] or [TextWidget.Italic] is set
// and the canvas supports [widget.StyledTextDrawer], the styled text
// path is used to render with the custom font. Otherwise, the standard
// [widget.Canvas.DrawText] is used with the canvas's own fonts, which are
// those of ctx; see [widget.UseTextFonts].
func (t *TextWidget) Draw(ctx widget.Context, canvas widget.Canvas) {
	if !t.IsVisible() {
		return
	}

	text, bounds := t.Content(), t.Bounds()
	if text == "" || bounds.IsEmpty() {
		t.painter.Plain()
		return
	}

	// Reactive content or styling may have changed since Layout, and some
	// parents assign bounds without one. Fit the text to what it was given.
	if t.laidOut.text != text || t.laidOut.style != t.style || !t.laidOut.fonts.Equal(widget.TextFontsOf(ctx)) ||
		t.laidOut.dir != t.direction(ctx, text) || (t.laidOut.para != nil) != t.usesShaper() {
		t.breakLines(ctx, text, bounds.Size())
	}
	if t.laidOut.para != nil {
		t.painter.Plain()
		t.drawShaped(ctx, canvas, text, bounds)
		return
	}

	style := t.textStyle()
	style.Color = t.resolveColor(ctx)

	lines := make([]render.TextLine, len(t.laidOut.lines))
	if len(lines) == 1 {
		lines[0] = render.TextLine{Text: t.laidOut.lines[0], Bounds: bounds}
	} else {
		// Center the block vertically, as the canvas does with a single line.
		lineH := t.laidOut.lineHeight
		y := bounds.Min.Y + max(0, (bounds.Height()-float32(len(lines))*lineH)/2)
		for i, line := range t.laidOut.lines {
			lines[i] = render.TextLine{Text: line, Bounds: geometry.NewRect(bounds.Min.X, y+float32(i)*lineH, bounds.Width(), lineH)}
		}
	}

	effects := t.CurrentEffects()
	if ok, animated := t.painter.Draw(ctx, canvas, bounds, lines, style, effects, render.TextSettings(t.settings(ctx))); ok {
		if animated {
			t.animate(ctx)
		}
		return
	}
	style.Color = render.PlainColor(effects, style.Color)
	for _, line := range lines {
		drawTextLine(canvas, line.Text, line.Bounds, style)
	}
}

// animate asks for the next frame.
func (t *TextWidget) animate(ctx widget.Context) {
	t.SetNeedsRedraw(true)
	if sched, ok := ctx.(widget.AnimationScheduler); ok {
		sched.ScheduleAnimationFrame()
	} else {
		ctx.InvalidateRect(t.Bounds())
	}
}

// drawTextLine draws one line, through [widget.StyledTextDrawer] when the
// style needs it and the canvas supports it.
//
// The direction of the style is that of the line's paragraph. Text in a
// right-to-left paragraph, and a line whose own first letter reads the other
// way, need it to be laid out; [widget.Canvas.DrawText] would take the
// direction from the line.
func drawTextLine(canvas widget.Canvas, line string, bounds geometry.Rect, style widget.TextStyle) {
	rtl := style.Direction == widget.RightToLeft
	style.Align = style.Align.Resolve(rtl)
	if style.FontFamily != "" || style.Italic || style.Weight != 0 || rtl || bidi.FirstStrong(line) == bidi.RightToLeft {
		if sd, ok := canvas.(widget.StyledTextDrawer); ok {
			sd.DrawStyledText(line, bounds, style)
			return
		}
	}
	canvas.DrawText(line, bounds, style.FontSize, style.Color, style.Bold, style.Align)
}

// resolveColor returns the text color using the priority chain:
// explicit > ThemeProvider.OnSurface() > ColorBlack.
func (t *TextWidget) resolveColor(ctx widget.Context) widget.Color {
	if t.colorExplicit {
		return t.style.Color
	}
	if ctx != nil {
		if tp := ctx.ThemeProvider(); tp != nil {
			return tp.OnSurface()
		}
	}
	return t.style.Color // defaults to ColorBlack from constructor
}

// Event returns false. Text widgets do not consume events.
func (t *TextWidget) Event(_ widget.Context, _ event.Event) bool {
	return false
}

// Children returns nil. Text is a leaf widget.
func (t *TextWidget) Children() []widget.Widget {
	return nil
}

// --- a11y.Accessible interface ---

// AccessibilityRole returns [a11y.RoleLabel].
func (t *TextWidget) AccessibilityRole() a11y.Role {
	return a11y.RoleLabel
}

// AccessibilityLabel returns the text content.
func (t *TextWidget) AccessibilityLabel() string {
	return t.Content()
}

// AccessibilityHint returns an empty string.
func (t *TextWidget) AccessibilityHint() string {
	return ""
}

// AccessibilityValue returns an empty string.
func (t *TextWidget) AccessibilityValue() string {
	return ""
}

// AccessibilityState returns the default state.
func (t *TextWidget) AccessibilityState() a11y.State {
	return a11y.State{
		Hidden: !t.IsVisible(),
	}
}

// AccessibilityActions returns nil. Text has no actions.
func (t *TextWidget) AccessibilityActions() []a11y.Action {
	return nil
}

// --- internal ---

// textStyle returns the style text is measured and painted with. Color is
// left to the caller.
func (t *TextWidget) textStyle() widget.TextStyle {
	fontSize := t.style.FontSize
	if fontSize <= 0 {
		fontSize = defaultFontSize
	}
	if t.fitted > 0 {
		fontSize = min(fontSize, t.fitted)
	}
	// Regular and bold keep the canvas's own text path.
	bold, weight := t.style.Bold, t.style.Weight
	switch {
	case weight == 400, weight == 700:
		bold, weight = weight == 700, 0
	case weight > 0:
		bold = weight >= 600
	}
	return widget.TextStyle{
		FontFamily: t.style.FontFamily,
		FontSize:   fontSize,
		Bold:       bold,
		Weight:     weight,
		Italic:     t.style.Italic,
		Align:      t.style.Align,
		Direction:  t.laidOut.dir,
	}
}

// breakLines breaks text into the lines that fit the available size and
// stores them in t.laidOut for Draw.
func (t *TextWidget) breakLines(ctx widget.Context, text string, available geometry.Size) {
	t.fitted = 0
	full := t.textStyle().FontSize
	t.breakAt(ctx, text, available)
	if t.minFontSize <= 0 || t.minFontSize >= full || t.fits(ctx, available.Width) {
		return
	}
	// Half points are fine enough to fill the space, and coarse enough that a
	// text does not tremble while its container grows.
	low, high := 0, int(math.Ceil(float64(full-t.minFontSize)*2))
	for high-low > 1 {
		mid := (low + high) / 2
		t.fitted = max(t.minFontSize, full-float32(mid)/2)
		t.breakAt(ctx, text, available)
		if t.fits(ctx, available.Width) {
			high = mid
		} else {
			low = mid
		}
	}
	t.fitted = max(t.minFontSize, full-float32(high)/2)
	t.breakAt(ctx, text, available)
}

// fits reports whether the text that was just laid out is all there, with
// whole words.
func (t *TextWidget) fits(ctx widget.Context, width float32) bool {
	if t.laidOut.short {
		return false
	}
	if p := t.laidOut.para; p != nil {
		w, _ := p.Size()
		return w <= float64(width)+.5
	}
	if width >= geometry.Infinity {
		return true
	}
	m := render.NewTextMeasurer(ctx, t.textStyle())
	for word := range strings.FieldsSeq(t.laidOut.text) {
		if m.Width(word) > width+.5 {
			return false
		}
	}
	return true
}

// breakAt is breakLines with the font size as it is.
func (t *TextWidget) breakAt(ctx widget.Context, text string, available geometry.Size) {
	t.laidOut.dir = t.direction(ctx, text)
	if t.usesShaper() {
		t.shapeAt(ctx, text, available)
		return
	}
	style := t.textStyle()
	m := render.NewTextMeasurer(ctx, style)
	lineH := m.LineHeight()
	if t.lineHeightExplicit {
		lineH = style.FontSize * t.style.LineHeight
	}

	maxLines := t.style.MaxLines
	// Tolerate half a pixel lost to a parent's rounding. Heights too large for
	// an int are as good as unbounded.
	if fit := (available.Height + 0.5) / lineH; lineH > 0 && fit < math.MaxInt32 {
		if rows := max(1, int(fit)); maxLines <= 0 || rows < maxLines {
			maxLines = rows
		}
	}

	width := available.Width
	if t.style.NoWrap {
		width = 0 // newlines only
	}
	block := m.Break(text, width, maxLines)
	ellipsis := t.style.Overflow == TextOverflowEllipsis
	if block.Truncated && ellipsis {
		last := len(block.Lines) - 1
		block.Lines[last] = m.Ellipsize(block.Lines[last], available.Width)
	}
	cut := block.Truncated && !ellipsis
	if t.style.NoWrap && available.Width < geometry.Infinity && block.Width > available.Width+.5 {
		// Lines wider than the widget are cut off, or end in dots.
		block.Width = available.Width
		for i, line := range block.Lines {
			if ellipsis && m.Width(line) > available.Width+.5 {
				block.Lines[i] = m.Ellipsize(line, available.Width)
			}
		}
		cut = cut || !ellipsis
	}
	t.laidOut = textLayout{text: text, style: t.style, dir: style.Direction, fonts: widget.TextFontsOf(ctx), lines: block.Lines, lineHeight: lineH, width: block.Width, short: block.Truncated, cut: cut}
}

// Mount creates signal bindings for push-based invalidation.
// Implements [widget.Lifecycle].
func (t *TextWidget) Mount(ctx widget.Context) {
	sched := ctx.Scheduler()
	if sched == nil {
		return
	}
	if t.contentSignal != nil {
		b := state.BindToSchedulerLayout(t.contentSignal, t, sched)
		t.AddBinding(b)
	}
	if t.effectsSignal != nil {
		t.AddBinding(state.BindToScheduler(t.effectsSignal, t, sched))
	}
	if t.antialiasSignal != nil {
		t.AddBinding(state.BindToScheduler(t.antialiasSignal, t, sched))
	}
}

// Unmount is called when the text widget is removed from the widget tree.
// Implements [widget.Lifecycle].
func (t *TextWidget) Unmount() {
	// Bindings are cleaned up automatically by WidgetBase.CleanupBindings().
	t.painter = render.EffectPainter{} // its pictures are large
}

// Compile-time interface checks.
var (
	_ widget.Widget          = (*TextWidget)(nil)
	_ a11y.Accessible        = (*TextWidget)(nil)
	_ widget.Lifecycle       = (*TextWidget)(nil)
	_ widget.PaintOverflower = (*TextWidget)(nil)
)
