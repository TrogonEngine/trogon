package primitives_test

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/canvas/scene"
	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// styledMockCanvas extends mockCanvas with StyledTextDrawer support.
// Used to test TextWidget.FontFamily rendering path.
type styledMockCanvas struct {
	drawTextCount       int
	drawStyledTextCount int
	lastText            string
	lastTextColor       widget.Color
	lastStyledText      string
	lastStyle           widget.TextStyle
}

func (c *styledMockCanvas) Clear(_ widget.Color)                                  {}
func (c *styledMockCanvas) DrawRect(_ geometry.Rect, _ widget.Color)              {}
func (c *styledMockCanvas) FillRectDirect(_ geometry.Rect, _ widget.Color)        {}
func (c *styledMockCanvas) StrokeRect(_ geometry.Rect, _ widget.Color, _ float32) {}
func (c *styledMockCanvas) DrawRoundRect(_ geometry.Rect, _ widget.Color, _ float32) {
}
func (c *styledMockCanvas) StrokeRoundRect(_ geometry.Rect, _ widget.Color, _ float32, _ float32) {
}
func (c *styledMockCanvas) DrawCircle(_ geometry.Point, _ float32, _ widget.Color) {}
func (c *styledMockCanvas) StrokeCircle(_ geometry.Point, _ float32, _ widget.Color, _ float32) {
}
func (c *styledMockCanvas) StrokeArc(_ geometry.Point, _ float32, _, _ float64, _ widget.Color, _ float32) {
}
func (c *styledMockCanvas) DrawLine(_, _ geometry.Point, _ widget.Color, _ float32) {}
func (c *styledMockCanvas) DrawText(text string, _ geometry.Rect, _ float32, color widget.Color, _ bool, _ widget.TextAlign) {
	c.drawTextCount++
	c.lastTextColor = color
	c.lastText = text
}
func (c *styledMockCanvas) MeasureText(text string, fontSize float32, _ bool) float32 {
	return float32(len([]rune(text))) * fontSize * 0.5
}
func (c *styledMockCanvas) DrawImage(_ image.Image, _ geometry.Point)    {}
func (c *styledMockCanvas) PushClip(_ geometry.Rect)                     {}
func (c *styledMockCanvas) PushClipRoundRect(_ geometry.Rect, _ float32) {}
func (c *styledMockCanvas) PopClip()                                     {}
func (c *styledMockCanvas) PushTransform(_ geometry.Point)               {}
func (c *styledMockCanvas) PopTransform()                                {}
func (c *styledMockCanvas) TransformOffset() geometry.Point              { return geometry.Point{} }
func (c *styledMockCanvas) ScreenOriginBase() geometry.Point             { return geometry.Point{} }
func (c *styledMockCanvas) ClipBounds() geometry.Rect {
	return geometry.NewRect(0, 0, 10000, 10000)
}
func (c *styledMockCanvas) ReplayScene(_ widget.SceneCache) {}

// StyledTextDrawer implementation.
func (c *styledMockCanvas) DrawStyledText(text string, _ geometry.Rect, style widget.TextStyle) {
	c.drawStyledTextCount++
	c.lastStyledText = text
	c.lastStyle = style
}

func (c *styledMockCanvas) MeasureStyledText(text string, style widget.TextStyle) float32 {
	return float32(len([]rune(text))) * style.FontSize * 0.5
}

// Compile-time interface checks.
var (
	_ widget.Canvas           = (*styledMockCanvas)(nil)
	_ widget.StyledTextDrawer = (*styledMockCanvas)(nil)
)

// --- Text construction ---

func TestTextStaticContent(t *testing.T) {
	tw := primitives.Text("Hello")
	if tw.Content() != "Hello" {
		t.Errorf("expected 'Hello', got %q", tw.Content())
	}
}

func TestTextReactiveContent(t *testing.T) {
	counter := 0
	tw := primitives.TextFn(func() string {
		return fmt.Sprintf("Count: %d", counter)
	})

	if tw.Content() != "Count: 0" {
		t.Errorf("expected 'Count: 0', got %q", tw.Content())
	}

	counter = 42
	if tw.Content() != "Count: 42" {
		t.Errorf("expected 'Count: 42', got %q", tw.Content())
	}
}

func TestTextIsReactive(t *testing.T) {
	static := primitives.Text("Hello")
	if static.IsReactive() {
		t.Error("static text should not be reactive")
	}

	reactive := primitives.TextFn(func() string { return "hi" })
	if !reactive.IsReactive() {
		t.Error("TextFn should be reactive")
	}
}

func TestTextDefaultStyle(t *testing.T) {
	tw := primitives.Text("Hello")
	style := tw.Style()
	if style.FontSize != 14 {
		t.Errorf("expected default font size 14, got %f", style.FontSize)
	}
	if style.Color != widget.ColorBlack {
		t.Error("expected default color black")
	}
	if style.Bold {
		t.Error("should not be bold by default")
	}
	if style.LineHeight != 1.2 {
		t.Errorf("expected default line height 1.2, got %f", style.LineHeight)
	}
}

func TestTextIsVisibleAndEnabled(t *testing.T) {
	tw := primitives.Text("Hello")
	if !tw.IsVisible() {
		t.Error("text should be visible by default")
	}
	if !tw.IsEnabled() {
		t.Error("text should be enabled by default")
	}
}

// --- Fluent style methods ---

func TestTextFontSize(t *testing.T) {
	tw := primitives.Text("Hello").FontSize(24)
	if tw.Style().FontSize != 24 {
		t.Errorf("expected font size 24, got %f", tw.Style().FontSize)
	}
}

func TestTextColor(t *testing.T) {
	c := widget.Hex(0xFF0000)
	tw := primitives.Text("Hello").Color(c)
	if tw.Style().Color != c {
		t.Error("color not set")
	}
}

func TestTextBold(t *testing.T) {
	tw := primitives.Text("Hello").Bold()
	if !tw.Style().Bold {
		t.Error("bold not set")
	}
}

func TestTextAlign(t *testing.T) {
	tests := []struct {
		name  string
		align primitives.TextAlign
	}{
		{"Start", primitives.TextAlignStart},
		{"Center", primitives.TextAlignCenter},
		{"End", primitives.TextAlignEnd},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tw := primitives.Text("Hello").Align(tt.align)
			if tw.Style().Align != tt.align {
				t.Errorf("expected align %s, got %s", tt.align, tw.Style().Align)
			}
		})
	}
}

func TestTextMaxLines(t *testing.T) {
	tw := primitives.Text("Hello").MaxLines(3)
	if tw.Style().MaxLines != 3 {
		t.Errorf("expected 3 max lines, got %d", tw.Style().MaxLines)
	}
}

func TestTextEllipsis(t *testing.T) {
	tw := primitives.Text("Hello").Ellipsis()
	if tw.Style().Overflow != primitives.TextOverflowEllipsis {
		t.Errorf("expected ellipsis overflow, got %s", tw.Style().Overflow)
	}
}

func TestTextLineHeight(t *testing.T) {
	tw := primitives.Text("Hello").LineHeight(1.5)
	if tw.Style().LineHeight != 1.5 {
		t.Errorf("expected 1.5, got %f", tw.Style().LineHeight)
	}
}

func TestTextFluentChaining(t *testing.T) {
	tw := primitives.Text("Hello").
		FontSize(18).
		Color(widget.ColorRed).
		Bold().
		Align(primitives.TextAlignCenter).
		MaxLines(2).
		Ellipsis().
		LineHeight(1.4)

	style := tw.Style()
	if style.FontSize != 18 {
		t.Error("font size not chained")
	}
	if !style.Bold {
		t.Error("bold not chained")
	}
	if style.Align != primitives.TextAlignCenter {
		t.Error("align not chained")
	}
	if style.MaxLines != 2 {
		t.Error("max lines not chained")
	}
	if style.Overflow != primitives.TextOverflowEllipsis {
		t.Error("overflow not chained")
	}
	if style.LineHeight != 1.4 {
		t.Error("line height not chained")
	}
}

// --- Layout ---

func TestTextLayoutEmptyString(t *testing.T) {
	tw := primitives.Text("")
	ctx := widget.NewContext()
	size := tw.Layout(ctx, geometry.Loose(geometry.Sz(200, 200)))
	if size.Width != 0 || size.Height != 0 {
		t.Errorf("empty text should have zero size, got %s", size)
	}
}

func TestTextLayoutSingleLine(t *testing.T) {
	tw := primitives.Text("Hello").FontSize(14)
	ctx := widget.NewContext()
	size := tw.Layout(ctx, geometry.Loose(geometry.Sz(500, 500)))

	// "Hello" is 33.74 px wide in Inter at 14 px, and its line box 17 px tall.
	if size.Width < 33 || size.Width > 35 {
		t.Errorf("unexpected single-line width: %f", size.Width)
	}
	if size.Height != 17 {
		t.Errorf("unexpected single-line height: %f", size.Height)
	}
}

func TestTextLayoutWraps(t *testing.T) {
	// About 140 px wide, constrained to 100
	tw := primitives.Text("Hello World 12345678").FontSize(14)
	ctx := widget.NewContext()
	size := tw.Layout(ctx, geometry.Loose(geometry.Sz(100, 500)))

	// Should wrap to multiple lines
	singleLineHeight := float32(14 * 1.2)
	if size.Height <= singleLineHeight+0.1 {
		t.Errorf("text should wrap: height=%f, singleLine=%f", size.Height, singleLineHeight)
	}
}

func TestTextLayoutMaxLinesTruncates(t *testing.T) {
	// Long text that would wrap to many lines
	tw := primitives.Text("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA").
		FontSize(14).MaxLines(2)
	ctx := widget.NewContext()
	size := tw.Layout(ctx, geometry.Loose(geometry.Sz(100, 500)))

	maxHeight := float32(2 * 17)
	if size.Height > maxHeight+0.1 {
		t.Errorf("max lines should limit height: got %f, want <= %f", size.Height, maxHeight)
	}
}

func TestTextLayoutUnbounded(t *testing.T) {
	tw := primitives.Text("Hello").FontSize(14)
	ctx := widget.NewContext()
	size := tw.Layout(ctx, geometry.Expand())

	// Should be a single line with computed width
	if size.Width < 33 {
		t.Errorf("unbounded width too small: %f", size.Width)
	}
	lineH := float32(14 * 1.2)
	if size.Height < lineH-1 || size.Height > lineH+1 {
		t.Errorf("unbounded should be single line: height=%f", size.Height)
	}
}

// Equal rune counts used to get equal widths.
func TestTextLayoutUsesGlyphAdvances(t *testing.T) {
	ctx := widget.NewContext()
	layout := func(tw *primitives.TextWidget) geometry.Size {
		return tw.Layout(ctx, geometry.Expand())
	}
	narrow, wide := layout(primitives.Text("iiii")), layout(primitives.Text("WWWW"))
	if wide.Width < 3*narrow.Width {
		t.Errorf("WWWW = %v, iiii = %v: want glyph advances, not a per-rune estimate", wide.Width, narrow.Width)
	}
	if bold := layout(primitives.Text("Wave").Bold()); bold.Width <= layout(primitives.Text("Wave")).Width {
		t.Error("bold text should be wider than regular")
	}
}

func TestTextLayoutLineHeight(t *testing.T) {
	ctx := widget.NewContext()
	for _, tt := range []struct {
		name string
		tw   *primitives.TextWidget
		want float32
	}{
		{"font metrics", primitives.Text("Hello").FontSize(14), 17},
		{"larger font", primitives.Text("Hello").FontSize(24), 29},
		{"explicit", primitives.Text("Hello").FontSize(14).LineHeight(1.5), 21},
		{"unset size", primitives.Text("Hello").FontSize(0), 17},
	} {
		if got := tt.tw.Layout(ctx, geometry.Expand()).Height; got != tt.want {
			t.Errorf("%s: height = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// A parent that rounds its size down hands the text up to half a pixel less
// than it asked for. That must not push it onto a second line.
func TestTextLayoutToleratesParentRounding(t *testing.T) {
	ctx := widget.NewContext()
	tw := primitives.Text("Hello")
	natural := tw.Layout(ctx, geometry.Expand())
	got := tw.Layout(ctx, geometry.Loose(geometry.Sz(natural.Width-0.49, 100)))
	if got.Height != natural.Height {
		t.Errorf("height = %v, want one line of %v", got.Height, natural.Height)
	}
}

func TestTextLayoutReactive(t *testing.T) {
	text := "Short"
	tw := primitives.TextFn(func() string { return text }).FontSize(14)
	ctx := widget.NewContext()

	size1 := tw.Layout(ctx, geometry.Loose(geometry.Sz(500, 500)))

	text = "A much longer string"
	size2 := tw.Layout(ctx, geometry.Loose(geometry.Sz(500, 500)))

	if size2.Width <= size1.Width {
		t.Errorf("longer text should be wider: %f <= %f", size2.Width, size1.Width)
	}
}

func TestTextLayoutSetsBounds(t *testing.T) {
	tw := primitives.Text("Hello").FontSize(14)
	ctx := widget.NewContext()
	size := tw.Layout(ctx, geometry.Loose(geometry.Sz(500, 500)))

	bounds := tw.Bounds()
	if bounds.Width() != size.Width || bounds.Height() != size.Height {
		t.Errorf("bounds should match layout size: bounds=%s, size=%s", bounds.Size(), size)
	}
}

// --- Draw ---

func TestTextDrawNoPanicEmpty(t *testing.T) {
	tw := primitives.Text("")
	ctx := widget.NewContext()
	canvas := &mockCanvas{}
	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(100, 100)))
	tw.Draw(ctx, canvas) // Should not panic
}

func TestTextDrawRendersText(t *testing.T) {
	tw := primitives.Text("Hello").FontSize(14)
	ctx := widget.NewContext()
	canvas := &mockCanvas{}
	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(100, 100)))
	tw.Draw(ctx, canvas)

	if canvas.drawTextCount == 0 {
		t.Error("text draw should call DrawText")
	}
}

func TestTextDrawInvisible(t *testing.T) {
	tw := primitives.Text("Hello")
	tw.SetVisible(false)
	ctx := widget.NewContext()
	canvas := &mockCanvas{}
	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(100, 100)))
	tw.Draw(ctx, canvas)

	if canvas.drawRectCount != 0 {
		t.Error("invisible text should not draw")
	}
}

// --- Event ---

func TestTextEventNotConsumed(t *testing.T) {
	tw := primitives.Text("Hello")
	ctx := widget.NewContext()
	e := &event.Base{}
	if tw.Event(ctx, e) {
		t.Error("text should not consume events")
	}
}

// --- Children ---

func TestTextChildrenNil(t *testing.T) {
	tw := primitives.Text("Hello")
	if tw.Children() != nil {
		t.Error("text should have no children")
	}
}

// --- Accessibility ---

func TestTextAccessibilityRole(t *testing.T) {
	tw := primitives.Text("Hello")
	if tw.AccessibilityRole() != a11y.RoleLabel {
		t.Errorf("expected RoleLabel, got %s", tw.AccessibilityRole())
	}
}

func TestTextAccessibilityLabelStatic(t *testing.T) {
	tw := primitives.Text("Hello World")
	if tw.AccessibilityLabel() != "Hello World" {
		t.Errorf("expected 'Hello World', got %q", tw.AccessibilityLabel())
	}
}

func TestTextAccessibilityLabelReactive(t *testing.T) {
	text := "Initial"
	tw := primitives.TextFn(func() string { return text })
	if tw.AccessibilityLabel() != "Initial" {
		t.Errorf("expected 'Initial', got %q", tw.AccessibilityLabel())
	}

	text = "Updated"
	if tw.AccessibilityLabel() != "Updated" {
		t.Errorf("expected 'Updated', got %q", tw.AccessibilityLabel())
	}
}

func TestTextAccessibilityState(t *testing.T) {
	tw := primitives.Text("Hello")
	accState := tw.AccessibilityState()
	if accState.Hidden || accState.Disabled {
		t.Error("default state should be visible and enabled")
	}

	tw.SetVisible(false)
	accState = tw.AccessibilityState()
	if !accState.Hidden {
		t.Error("invisible text should report Hidden=true")
	}
}

func TestTextAccessibilityActions(t *testing.T) {
	tw := primitives.Text("Hello")
	if tw.AccessibilityActions() != nil {
		t.Error("text should have no actions")
	}
}

func TestTextAccessibilityHint(t *testing.T) {
	tw := primitives.Text("Hello")
	if tw.AccessibilityHint() != "" {
		t.Error("text should have no hint")
	}
}

func TestTextAccessibilityValue(t *testing.T) {
	tw := primitives.Text("Hello")
	if tw.AccessibilityValue() != "" {
		t.Error("text should have no value")
	}
}

// --- Style enums ---

func TestTextAlignString(t *testing.T) {
	tests := []struct {
		align primitives.TextAlign
		want  string
	}{
		{widget.TextAlignLeft, "Left"},
		{primitives.TextAlignCenter, "Center"},
		{widget.TextAlignRight, "Right"},
		{primitives.TextAlignStart, "Start"},
		{primitives.TextAlignEnd, "End"},
		{primitives.TextAlign(99), "Unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			if got := tt.align.String(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTextOverflowString(t *testing.T) {
	tests := []struct {
		overflow primitives.TextOverflow
		want     string
	}{
		{primitives.TextOverflowClip, "Clip"},
		{primitives.TextOverflowEllipsis, "Ellipsis"},
		{primitives.TextOverflow(99), "Unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			if got := tt.overflow.String(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// --- Theme-aware default color ---

func TestTextDefaultColor_WithTheme(t *testing.T) {
	// When a ThemeProvider is set, Text should use OnSurface color.
	onSurface := widget.Hex(0x1C1B1F) // M3 light OnSurface
	tp := &testThemeProvider{onSurface: onSurface}

	ctx := widget.NewContext()
	ctx.SetThemeProvider(tp)

	tw := primitives.Text("Hello").FontSize(14)
	canvas := &mockCanvas{}
	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(200, 200)))
	tw.Draw(ctx, canvas)

	if canvas.drawTextCount == 0 {
		t.Fatal("expected DrawText call")
	}
	if canvas.lastTextColor != onSurface {
		t.Errorf("text color = %+v, want theme OnSurface %+v",
			canvas.lastTextColor, onSurface)
	}
}

func TestTextExplicitColor_OverridesTheme(t *testing.T) {
	// Explicit .Color() always wins over theme.
	onSurface := widget.Hex(0x1C1B1F)
	tp := &testThemeProvider{onSurface: onSurface}

	ctx := widget.NewContext()
	ctx.SetThemeProvider(tp)

	explicitRed := widget.ColorRed
	tw := primitives.Text("Hello").FontSize(14).Color(explicitRed)
	canvas := &mockCanvas{}
	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(200, 200)))
	tw.Draw(ctx, canvas)

	if canvas.drawTextCount == 0 {
		t.Fatal("expected DrawText call")
	}
	if canvas.lastTextColor != explicitRed {
		t.Errorf("text color = %+v, want explicit %+v",
			canvas.lastTextColor, explicitRed)
	}
}

func TestTextNoTheme_FallsBackToBlack(t *testing.T) {
	// Without a theme, text should default to black.
	ctx := widget.NewContext() // no theme provider

	tw := primitives.Text("Hello").FontSize(14)
	canvas := &mockCanvas{}
	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(200, 200)))
	tw.Draw(ctx, canvas)

	if canvas.drawTextCount == 0 {
		t.Fatal("expected DrawText call")
	}
	if canvas.lastTextColor != widget.ColorBlack {
		t.Errorf("text color = %+v, want ColorBlack %+v",
			canvas.lastTextColor, widget.ColorBlack)
	}
}

func TestTextReactiveFn_UsesThemeColor(t *testing.T) {
	// TextFn should also use theme colors.
	onSurface := widget.Hex(0xE6E1E5) // M3 dark OnSurface
	tp := &testThemeProvider{onSurface: onSurface, dark: true}

	ctx := widget.NewContext()
	ctx.SetThemeProvider(tp)

	tw := primitives.TextFn(func() string { return "Dynamic" }).FontSize(14)
	canvas := &mockCanvas{}
	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(200, 200)))
	tw.Draw(ctx, canvas)

	if canvas.drawTextCount == 0 {
		t.Fatal("expected DrawText call")
	}
	if canvas.lastTextColor != onSurface {
		t.Errorf("text color = %+v, want theme OnSurface %+v",
			canvas.lastTextColor, onSurface)
	}
}

// --- Signal Binding Tests ---

func TestTextContentSignal(t *testing.T) {
	sig := state.NewSignal("Signal Text")
	tw := primitives.Text("").ContentSignal(sig).FontSize(14)

	if tw.Content() != "Signal Text" {
		t.Errorf("content = %q, want %q", tw.Content(), "Signal Text")
	}
	if !tw.IsReactive() {
		t.Error("signal-bound text should be reactive")
	}
}

func TestTextContentSignalUpdate(t *testing.T) {
	sig := state.NewSignal("Initial")
	tw := primitives.Text("").ContentSignal(sig).FontSize(14)

	ctx := widget.NewContext()
	canvas := &mockCanvas{}

	// First draw with initial value.
	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(200, 200)))
	tw.Draw(ctx, canvas)

	if canvas.drawTextCount == 0 {
		t.Fatal("expected DrawText call")
	}
	if canvas.lastText != "Initial" {
		t.Errorf("text = %q, want %q", canvas.lastText, "Initial")
	}

	// Update signal and redraw.
	sig.Set("Updated")
	canvas = &mockCanvas{}
	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(200, 200)))
	tw.Draw(ctx, canvas)

	if canvas.drawTextCount == 0 {
		t.Fatal("expected DrawText call after signal update")
	}
	if canvas.lastText != "Updated" {
		t.Errorf("text = %q, want %q", canvas.lastText, "Updated")
	}
}

func TestTextContentSignalPriority(t *testing.T) {
	t.Run("Signal overrides Fn", func(t *testing.T) {
		sig := state.NewSignal("signal")
		tw := primitives.TextFn(func() string { return "fn" }).ContentSignal(sig)

		if tw.Content() != "signal" {
			t.Errorf("content = %q, want %q (signal should override fn)", tw.Content(), "signal")
		}
	})

	t.Run("Signal overrides static", func(t *testing.T) {
		sig := state.NewSignal("signal")
		tw := primitives.Text("static").ContentSignal(sig)

		if tw.Content() != "signal" {
			t.Errorf("content = %q, want %q (signal should override static)", tw.Content(), "signal")
		}
	})

	t.Run("Fn used when no signal", func(t *testing.T) {
		tw := primitives.TextFn(func() string { return "fn" })

		if tw.Content() != "fn" {
			t.Errorf("content = %q, want %q", tw.Content(), "fn")
		}
	})

	t.Run("Static used when no signal and no fn", func(t *testing.T) {
		tw := primitives.Text("static")

		if tw.Content() != "static" {
			t.Errorf("content = %q, want %q", tw.Content(), "static")
		}
	})
}

// testThemeProvider is a minimal ThemeProvider for testing theme-aware primitives.
type testThemeProvider struct {
	dark      bool
	onSurface widget.Color
}

func (tp *testThemeProvider) IsDark() bool {
	return tp.dark
}

func (tp *testThemeProvider) OnSurface() widget.Color {
	return tp.onSurface
}

// --- Lifecycle Tests ---

func TestTextWidget_LifecycleInterface(t *testing.T) {
	var _ widget.Lifecycle = primitives.Text("hello")
}

func TestTextWidget_Mount_CreatesBindings(t *testing.T) {
	sig := state.NewSignal("hello")
	tw := primitives.Text("").ContentSignal(sig.AsReadonly())

	sched := state.NewScheduler(func(_ []widget.Widget) {})
	ctx := widget.NewContext()
	ctx.SetScheduler(sched)

	tw.Mount(ctx)

	dirtyCount := 0
	sched.SetOnDirty(func() { dirtyCount++ })
	sig.Set("world")

	if dirtyCount == 0 {
		t.Error("signal change should mark widget dirty after mount")
	}
}

func TestTextWidget_Unmount_CleansBindings(t *testing.T) {
	sig := state.NewSignal("hello")
	tw := primitives.Text("").ContentSignal(sig.AsReadonly())

	sched := state.NewScheduler(func(_ []widget.Widget) {})
	ctx := widget.NewContext()
	ctx.SetScheduler(sched)

	tw.Mount(ctx)
	tw.CleanupBindings()
	tw.Unmount()

	sig.Set("world")

	if sched.PendingCount() != 0 {
		t.Error("signal change after unmount should not mark widget dirty")
	}
}

// --- FontFamily tests ---

func TestTextFontFamily_Setter(t *testing.T) {
	tw := primitives.Text("CJK").FontFamily("NotoSansCJK")
	if tw.Style().FontFamily != "NotoSansCJK" {
		t.Errorf("FontFamily = %q, want NotoSansCJK", tw.Style().FontFamily)
	}
}

func TestTextFontFamily_Default(t *testing.T) {
	tw := primitives.Text("Hello")
	if tw.Style().FontFamily != "" {
		t.Errorf("default FontFamily = %q, want empty string", tw.Style().FontFamily)
	}
}

func TestTextFontFamily_Draw_UsesStyledTextDrawer(t *testing.T) {
	tw := primitives.Text("CJK Text").FontFamily("NotoSansCJK").FontSize(16)
	ctx := widget.NewContext()
	canvas := &styledMockCanvas{}

	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(200, 100)))
	tw.Draw(ctx, canvas)

	if canvas.drawStyledTextCount != 1 {
		t.Errorf("DrawStyledText called %d times, want 1", canvas.drawStyledTextCount)
	}
	if canvas.drawTextCount != 0 {
		t.Errorf("DrawText called %d times, want 0 (should use styled path)", canvas.drawTextCount)
	}
	if canvas.lastStyle.FontFamily != "NotoSansCJK" {
		t.Errorf("FontFamily = %q, want NotoSansCJK", canvas.lastStyle.FontFamily)
	}
	if canvas.lastStyle.FontSize != 16 {
		t.Errorf("FontSize = %f, want 16", canvas.lastStyle.FontSize)
	}
}

func TestTextFontFamily_Draw_FallsBackWhenNotSupported(t *testing.T) {
	tw := primitives.Text("CJK Text").FontFamily("NotoSansCJK").FontSize(16)
	ctx := widget.NewContext()
	// Use the regular mockCanvas which does NOT implement StyledTextDrawer.
	canvas := &mockCanvas{}

	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(200, 100)))
	tw.Draw(ctx, canvas)

	// Should fall back to regular DrawText.
	if canvas.drawTextCount != 1 {
		t.Errorf("DrawText called %d times, want 1 (fallback path)", canvas.drawTextCount)
	}
}

func TestTextItalic_Draw_UsesStyledTextDrawer(t *testing.T) {
	tw := primitives.Text("Italic").Italic().FontSize(14)
	ctx := widget.NewContext()
	canvas := &styledMockCanvas{}

	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(200, 100)))
	tw.Draw(ctx, canvas)

	if canvas.drawStyledTextCount != 1 {
		t.Errorf("DrawStyledText called %d times, want 1 for italic text", canvas.drawStyledTextCount)
	}
	if !canvas.lastStyle.Italic {
		t.Error("Italic should be true in TextStyle")
	}
}

func TestTextNoFontFamily_Draw_UsesRegularPath(t *testing.T) {
	tw := primitives.Text("Regular").FontSize(14)
	ctx := widget.NewContext()
	canvas := &styledMockCanvas{}

	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(200, 100)))
	tw.Draw(ctx, canvas)

	// Without FontFamily or Italic, should use regular DrawText.
	if canvas.drawTextCount != 1 {
		t.Errorf("DrawText called %d times, want 1 for regular text", canvas.drawTextCount)
	}
	if canvas.drawStyledTextCount != 0 {
		t.Errorf("DrawStyledText called %d times, want 0 for regular text", canvas.drawStyledTextCount)
	}
}

func TestTextFontFamily_FluentChaining(t *testing.T) {
	tw := primitives.Text("Test").
		FontFamily("CustomFont").
		FontSize(18).
		Bold().
		Italic().
		Color(widget.ColorRed)

	s := tw.Style()
	if s.FontFamily != "CustomFont" {
		t.Errorf("FontFamily = %q, want CustomFont", s.FontFamily)
	}
	if s.FontSize != 18 {
		t.Errorf("FontSize = %f, want 18", s.FontSize)
	}
	if !s.Bold {
		t.Error("Bold should be true")
	}
	if !s.Italic {
		t.Error("Italic should be true")
	}
}

func TestTextFontFamily_Draw_PassesBoldFlag(t *testing.T) {
	tw := primitives.Text("Bold CJK").FontFamily("NotoSansCJK").Bold().FontSize(14)
	ctx := widget.NewContext()
	canvas := &styledMockCanvas{}

	_ = tw.Layout(ctx, geometry.Loose(geometry.Sz(200, 100)))
	tw.Draw(ctx, canvas)

	if canvas.drawStyledTextCount != 1 {
		t.Fatalf("DrawStyledText called %d times, want 1", canvas.drawStyledTextCount)
	}
	if !canvas.lastStyle.Bold {
		t.Error("Bold should be passed through TextStyle")
	}
}

// --- Wrapping ---

const paragraph = "The quick brown fox jumps over the lazy dog, then naps in the sun."

// layoutAndDraw lays tw out, draws it and returns its size and painted lines.
func layoutAndDraw(tw *primitives.TextWidget, c geometry.Constraints) (geometry.Size, []uitest.DrawTextCall) {
	ctx := widget.NewContext()
	canvas := &uitest.MockCanvas{}
	size := tw.Layout(ctx, c)
	tw.Draw(ctx, canvas)
	return size, canvas.Texts
}

func lineTexts(calls []uitest.DrawTextCall) []string {
	texts := make([]string, len(calls))
	for i, c := range calls {
		texts[i] = c.Text
	}
	return texts
}

func TestTextWrapsAndGrows(t *testing.T) {
	size, lines := layoutAndDraw(primitives.Text(paragraph), geometry.Loose(geometry.Sz(150, 1000)))
	if len(lines) < 3 {
		t.Fatalf("painted %q, want several lines", lineTexts(lines))
	}
	if want := float32(17 * len(lines)); size.Height != want {
		t.Errorf("height = %v for %d lines, want %v", size.Height, len(lines), want)
	}
	if size.Width != 150 {
		t.Errorf("width = %v, want the width it wrapped to", size.Width)
	}
	if got := strings.Join(lineTexts(lines), " "); got != paragraph {
		t.Errorf("painted %q, want %q", got, paragraph)
	}
	for i, l := range lines {
		if want := geometry.NewRect(0, float32(17*i), 150, 17); l.Bounds != want {
			t.Errorf("line %d bounds = %v, want %v", i, l.Bounds, want)
		}
	}
}

// Every painted line must fit the width it was laid out in, on both canvases.
func TestTextWrapPaintMeasureAgreement(t *testing.T) {
	dc := gg.NewContext(400, 400)
	defer func() { _ = dc.Close() }()
	canvases := map[string]widget.Canvas{
		"direct":   render.NewCanvas(dc, 400, 400),
		"recorded": render.NewSceneCanvas(scene.NewScene(), 400, 400),
	}
	for _, s := range []string{
		paragraph,
		"AV Wave To Ty AVAVAVAVAVAVAVAVAVAVAVAVAVAVAVAV",
		"السلام عليكم ورحمة الله وبركاته يا أصدقائي",
		"Trogon 12 כתב 34 and العربية with English",
	} {
		for _, width := range []float32{40, 97.3, 180} {
			size, lines := layoutAndDraw(primitives.Text(s), geometry.Loose(geometry.Sz(width, geometry.Infinity)))
			for _, l := range lines {
				for name, c := range canvases {
					if w := c.MeasureText(l.Text, l.FontSize, l.Bold); w > size.Width+0.5 {
						t.Errorf("%s canvas paints %q %v wide in a box of %v", name, l.Text, w, size.Width)
					}
				}
			}
		}
	}
}

func TestTextNewlines(t *testing.T) {
	size, lines := layoutAndDraw(primitives.Text("one\n\nthree"), geometry.Expand())
	if got := lineTexts(lines); !slices.Equal(got, []string{"one", "", "three"}) {
		t.Errorf("painted %q", got)
	}
	if size.Height != 3*17 {
		t.Errorf("height = %v, want three lines", size.Height)
	}
	if one := primitives.Text("three").Layout(widget.NewContext(), geometry.Expand()); size.Width != one.Width {
		t.Errorf("width = %v, want the widest line's %v", size.Width, one.Width)
	}
}

// Labels that were a single line must stay one: in a row of fixed height, with
// MaxLines(1), or when the available width is unbounded or zero.
func TestTextSingleLineStaysSingle(t *testing.T) {
	for _, tt := range []struct {
		name string
		tw   *primitives.TextWidget
		c    geometry.Constraints
		want geometry.Size
	}{
		{"fixed row", primitives.Text(paragraph), geometry.Loose(geometry.Sz(100, 24)), geometry.Sz(100, 17)},
		{"low row", primitives.Text(paragraph), geometry.Loose(geometry.Sz(100, 10)), geometry.Sz(100, 10)},
		{"max lines", primitives.Text(paragraph).MaxLines(1), geometry.Loose(geometry.Sz(100, 500)), geometry.Sz(100, 17)},
	} {
		size, lines := layoutAndDraw(tt.tw, tt.c)
		if size != tt.want {
			t.Errorf("%s: size = %v, want %v", tt.name, size, tt.want)
		}
		if got := lineTexts(lines); !slices.Equal(got, []string{paragraph}) {
			t.Errorf("%s: painted %q, want one line", tt.name, got)
		}
	}

	ctx := widget.NewContext()
	if size := primitives.Text(paragraph).Layout(ctx, geometry.Expand()); size.Height != 17 {
		t.Errorf("unbounded: size = %v, want one line", size)
	}
	if size := primitives.Text(paragraph).Layout(ctx, geometry.Loose(geometry.Sz(0, 100))); size != geometry.Sz(0, 17) {
		t.Errorf("zero width: size = %v, want 0x17", size)
	}
	// Scroll views offer heights that are huge without being Infinity.
	c := geometry.Loose(geometry.Sz(100, 1e30))
	if size := primitives.Text(paragraph).Layout(ctx, c); size.Height <= 17 {
		t.Errorf("huge height: size = %v, want wrapped text", size)
	}
}

func TestTextLineLimits(t *testing.T) {
	for _, tt := range []struct {
		name  string
		tw    *primitives.TextWidget
		c     geometry.Constraints
		lines int
		dots  bool
	}{
		{"max lines", primitives.Text(paragraph).MaxLines(2), geometry.Loose(geometry.Sz(150, 500)), 2, false},
		{"max lines with ellipsis", primitives.Text(paragraph).MaxLines(2).Ellipsis(), geometry.Loose(geometry.Sz(150, 500)), 2, true},
		{"bounded height", primitives.Text(paragraph).Ellipsis(), geometry.Loose(geometry.Sz(150, 40)), 2, true},
		{"one line with ellipsis", primitives.Text(paragraph).MaxLines(1).Ellipsis(), geometry.Loose(geometry.Sz(150, 500)), 1, true},
		{"ellipsis not needed", primitives.Text("Short").MaxLines(1).Ellipsis(), geometry.Loose(geometry.Sz(150, 500)), 1, false},
	} {
		size, lines := layoutAndDraw(tt.tw, tt.c)
		if len(lines) != tt.lines || size.Height != float32(17*tt.lines) {
			t.Errorf("%s: painted %q in %v, want %d lines", tt.name, lineTexts(lines), size, tt.lines)
			continue
		}
		last := lines[len(lines)-1].Text
		if strings.HasSuffix(last, "...") != tt.dots {
			t.Errorf("%s: last line %q, want ellipsis %v", tt.name, last, tt.dots)
		}
		if w := render.TextWidth(nil, last, 14, false); tt.dots && w > 150.5 {
			t.Errorf("%s: last line %q is %v wide", tt.name, last, w)
		}
	}
}

func TestTextWrapPushesSiblingsDown(t *testing.T) {
	body, footer := primitives.Text(paragraph), primitives.Text("footer")
	box := primitives.VBox(body, footer).Width(150)
	box.Layout(widget.NewContext(), geometry.Loose(geometry.Sz(800, 600)))
	if h := body.Bounds().Height(); h < 3*17 || footer.Bounds().Min.Y != h {
		t.Errorf("body is %v tall, footer starts at %v", h, footer.Bounds().Min.Y)
	}
}

// TextFn content may change between Layout and Draw.
func TestTextDrawFitsChangedContent(t *testing.T) {
	content := paragraph
	tw := primitives.TextFn(func() string { return content })
	ctx := widget.NewContext()
	size := tw.Layout(ctx, geometry.Loose(geometry.Sz(150, 500)))

	content = strings.Repeat(paragraph+" ", 3)
	canvas := &uitest.MockCanvas{}
	tw.Draw(ctx, canvas)
	if got, want := len(canvas.Texts), int(size.Height/17); got != want {
		t.Errorf("painted %d lines in a box for %d", got, want)
	}

	content = "Short"
	canvas.Texts = nil
	tw.Draw(ctx, canvas)
	if got := lineTexts(canvas.Texts); !slices.Equal(got, []string{"Short"}) || canvas.Texts[0].Bounds != tw.Bounds() {
		t.Errorf("painted %q in %v, want one line in the whole box", got, canvas.Texts)
	}
}

// Bounds taller than the text center the lines, as they do a single line.
func TestTextWrapCentersInTallBounds(t *testing.T) {
	_, lines := layoutAndDraw(primitives.Text("a\nb"), geometry.Tight(geometry.Sz(100, 54)))
	if len(lines) != 2 || lines[0].Bounds.Min.Y != 10 || lines[1].Bounds.Min.Y != 27 {
		t.Errorf("painted %v, want lines at y=10 and y=27", lines)
	}
}

func TestTextWrapStyled(t *testing.T) {
	ctx := widget.NewContext()
	canvas := &uitest.MockCanvas{}
	tw := primitives.Text(paragraph).Italic().LineHeight(1.5).Align(primitives.TextAlignEnd)
	size := tw.Layout(ctx, geometry.Loose(geometry.Sz(150, 500)))
	tw.Draw(ctx, canvas)
	if n := len(canvas.StyledTexts); n < 3 || size.Height != float32(21*n) {
		t.Fatalf("painted %d styled lines in %v", n, size)
	}
	// End is the right edge of a left-to-right paragraph.
	if got := canvas.StyledTexts[1].Style; got.Align != widget.TextAlignRight || !got.Italic {
		t.Errorf("style = %+v", got)
	}
}

func TestTextWeight(t *testing.T) {
	for _, tc := range []struct {
		text   *primitives.TextWidget
		weight int  // of the style
		styled bool // painted through StyledTextDrawer
		bold   bool
	}{
		{primitives.Text("w").Weight(300), 300, true, false},
		{primitives.Text("w").Weight(650), 650, true, true},
		{primitives.Text("w").Weight(5000), 1000, true, true},
		{primitives.Text("w").Weight(-1).Bold(), 0, false, true},
		{primitives.Text("w").Weight(700), 700, false, true},
		{primitives.Text("w").Bold().Weight(400), 400, false, false},
	} {
		if got := tc.text.Style().Weight; got != tc.weight {
			t.Errorf("weight %d, want %d", got, tc.weight)
		}
		ctx, canvas := widget.NewContext(), &uitest.MockCanvas{}
		tc.text.Layout(ctx, geometry.Loose(geometry.Sz(100, 100)))
		tc.text.Draw(ctx, canvas)
		switch {
		case tc.styled && len(canvas.StyledTexts) == 1:
			if s := canvas.StyledTexts[0].Style; s.Weight != tc.weight || s.Bold != tc.bold {
				t.Errorf("weight %d: painted with weight %d bold %v", tc.weight, s.Weight, s.Bold)
			}
		case !tc.styled && len(canvas.Texts) == 1:
			if canvas.Texts[0].Bold != tc.bold {
				t.Errorf("weight %d: bold %v", tc.weight, canvas.Texts[0].Bold)
			}
		default:
			t.Errorf("weight %d: %d texts, %d styled", tc.weight, len(canvas.Texts), len(canvas.StyledTexts))
		}
	}
}

func TestTextNoWrap(t *testing.T) {
	tw := primitives.Text(paragraph).Wrap(false)
	if !tw.Style().NoWrap {
		t.Fatal("Wrap(false) is not in the style")
	}
	size, lines := layoutAndDraw(tw, geometry.Loose(geometry.Sz(150, 1000)))
	if got := lineTexts(lines); len(got) != 1 || got[0] != paragraph || size.Width != 150 {
		t.Errorf("painted %q in %v, want the whole line cut at 150", got, size)
	}
	if len(tw.LayoutProblems()) != 1 {
		t.Error("the cut line is not a problem")
	}
	// Newlines still break; dots end each line that is too wide.
	tw = primitives.Text("short\n" + paragraph).Wrap(false).Ellipsis()
	_, lines = layoutAndDraw(tw, geometry.Loose(geometry.Sz(150, 1000)))
	if got := lineTexts(lines); len(got) != 2 || got[0] != "short" || !strings.HasSuffix(got[1], "...") || len(got[1]) >= len(paragraph) {
		t.Errorf("painted %q", got)
	}
	if len(tw.LayoutProblems()) != 0 {
		t.Error("text that ends in dots is a problem")
	}
	if tw.Wrap(true).Style().NoWrap {
		t.Error("Wrap(true) does not wrap again")
	}
}
