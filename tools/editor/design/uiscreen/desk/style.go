package desk

import (
	"time"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// style draws the desk's own controls like those of the stock designer.
type style struct {
	look *screen.Look
	say  func(string) string
}

// t puts a text of the desk into the user's language.
func (s style) t(text string) string {
	if s.say == nil {
		return text
	}
	return s.say(text)
}

// spoken draws a part of the stock designer in the user's language.
type spoken struct {
	*primitives.BoxWidget
	s    style
	only string // or all texts
}

func newSpoken(s style, w widget.Widget, only string) widget.Widget {
	if s.say == nil {
		return w
	}
	all := &spoken{BoxWidget: primitives.VBox(w).CrossAlign(primitives.CrossAxisStretch), s: s, only: only}
	all.SetSelf(all)
	return all
}

func (w *spoken) Draw(ctx widget.Context, canvas widget.Canvas) {
	w.BoxWidget.Draw(ctx, translateCanvas(canvas, w.s, w.only))
}

// Preserve the optional SVG renderer when translating labels. The stock
// palette and toolbar draw their icons through this interface.
func translateCanvas(canvas widget.Canvas, s style, only string) widget.Canvas {
	c := spokenCanvas{Canvas: canvas, s: s, only: only}
	if svg, ok := canvas.(widget.SVGRenderer); ok {
		return struct {
			spokenCanvas
			widget.SVGRenderer
		}{c, svg}
	}
	return c
}

type spokenCanvas struct {
	widget.Canvas
	s    style
	only string // or all texts
}

func (c spokenCanvas) DrawText(text string, bounds geometry.Rect, size float32, color widget.Color, bold bool, align widget.TextAlign) {
	if c.only == "" || c.only == text {
		text = c.s.t(text)
	}
	c.Canvas.DrawText(text, bounds, size, color, bold, align)
}

const (
	rowHeight  = 30
	rowFont    = 12
	panelInset = 16
	iconRoom   = 30 // before the name of an item
)

func (s style) color(name string) widget.Color { return s.look.Colors[name] }

func (s style) accent() widget.Color {
	if c, ok := s.look.Colors["primary"]; ok {
		return c
	}
	return accent
}

func (s style) text(text string, size float32) *primitives.TextWidget {
	return primitives.Text(s.t(text)).FontSize(size).Color(s.color("onSurface"))
}

func (s style) heading(text string) widget.Widget {
	return primitives.VBox(
		primitives.Box(s.text(text, 13).Bold()).PaddingXY(panelInset, 12).Background(s.color("onSurface").WithAlpha(.045)),
		primitives.Box().Height(1).Background(s.color("onSurface").WithAlpha(.1)),
	).CrossAlign(primitives.CrossAxisStretch)
}

func (s style) section(text string) widget.Widget {
	return primitives.Box(s.text(text, rowFont).Bold().Color(s.color("onSurface").WithAlpha(.7))).PaddingTop(10).PaddingBottom(2)
}

func (s style) tip(w widget.Widget, text string, at popover.Placement) widget.Widget {
	if text == "" {
		return w
	}
	return popover.NewTooltip(popover.TriggerWidget(w), popover.TooltipText(s.t(text)), popover.PlacementOpt(at), popover.PainterOpt(tipPainter{s: s}),
		popover.MaxWidth(240), popover.Gap(6), popover.Delay(450*time.Millisecond))
}

type tipPainter struct {
	popover.DefaultPainter
	s style
}

func (p tipPainter) PaintTooltip(canvas widget.Canvas, st *popover.TooltipPaintState) {
	on := p.s.color("onSurface")
	canvas.DrawRoundRect(st.Bounds, p.s.color("surface").Lerp(on, .07), 5)
	canvas.StrokeRoundRect(st.Bounds, on.WithAlpha(.16), 5, 1)
	lines := st.Lines
	if len(lines) == 0 {
		lines = []popover.TooltipLine{{Text: st.Text, Bounds: st.Bounds.Inset(geometry.Insets{Left: 8, Right: 8})}}
	}
	for _, l := range lines {
		canvas.DrawText(l.Text, l.Bounds, rowFont, on.WithAlpha(.92), false, widget.TextAlignLeft)
	}
}

// buttonPainter draws a quiet button. from is a button of the stock designer
// with the same picture, because its icons are not public; without one the
// name is all there is.
type buttonPainter struct {
	s    style
	from *button.Widget
	icon bool // only the icon shows
	on   func() bool
	// framed makes a button without a picture look like one.
	framed bool
}

func (buttonPainter) ButtonHeight(button.Size) float32 { return rowHeight }
func (p buttonPainter) ButtonPadding(button.Size) (x, y float32) {
	if p.icon {
		return 0, 0
	}
	return 10, 0
}
func (buttonPainter) ButtonFontSize(button.Size) float32 { return rowFont }
func (buttonPainter) ButtonRadius() float32              { return 5 }

func (p buttonPainter) PaintButton(canvas widget.Canvas, st button.PaintState) {
	on, b := p.s.color("onSurface"), st.Bounds
	switch {
	case st.Disabled:
	case p.on != nil && p.on():
		canvas.DrawRoundRect(b, p.s.accent().WithAlpha(.22), 5)
	case st.Pressed:
		canvas.DrawRoundRect(b, on.WithAlpha(.16), 5)
	case st.Hovered:
		canvas.DrawRoundRect(b, on.WithAlpha(.09), 5)
	}
	if p.framed {
		canvas.StrokeRoundRect(b.Expand(-.5), on.WithAlpha(.2), 5, 1)
	}
	if st.Focused && !st.Disabled {
		canvas.StrokeRoundRect(b.Expand(-.75), p.s.accent(), 5, 1.5)
	}
	if p.from != nil {
		canvas.PushClip(b)
		p.from.SetBounds(b)
		if !p.icon && p.s.say != nil {
			canvas = translateCanvas(canvas, p.s, st.Text)
		}
		p.from.Draw(widget.NewContext(), canvas)
		canvas.PopClip()
		return
	}
	color := on.WithAlpha(.92)
	if st.Disabled {
		color = on.WithAlpha(.25)
	}
	canvas.DrawText(p.s.t(st.Text), b, rowFont, color, false, widget.TextAlignCenter)
}

// buttonsOf finds the buttons in a part of the stock designer by name.
func buttonsOf(w widget.Widget) map[string]*button.Widget {
	all := map[string]*button.Widget{}
	var walk func(widget.Widget)
	walk = func(w widget.Widget) {
		if b, ok := w.(*button.Widget); ok {
			all[b.AccessibilityLabel()] = b
		}
		for _, c := range w.Children() {
			walk(c)
		}
	}
	walk(w)
	return all
}

type fieldPainter struct {
	textfield.DefaultPainter
	s      style
	mixed  bool // several widgets have different values
	solid  bool // it stands on the canvas, and nothing may shine through
	search bool
}

func (p *fieldPainter) ContentPadding() (horizontal, vertical float32) { return 10, 6 }
func (p *fieldPainter) TextFieldFontSize() float32 {
	if p.solid {
		return 14
	}
	return rowFont
}

func (p *fieldPainter) PaintTextField(canvas widget.Canvas, st *textfield.PaintState) {
	c, on := *st, p.s.color("onSurface")
	back := on.WithAlpha(.06)
	if p.solid {
		back = p.s.color("surface")
	}
	c.ColorScheme = textfield.TextFieldColorScheme{
		Background: back, Border: on.WithAlpha(.2), FocusBorder: p.s.accent(), ErrorBorder: warn, TextColor: on,
		Placeholder: on.WithAlpha(.35), CursorColor: on, DisabledBg: on.WithAlpha(.02), DisabledFg: on.WithAlpha(.3),
		SelectionBg: p.s.accent().WithAlpha(.35), ErrorText: warn,
	}
	if p.mixed {
		c.Placeholder = mixed
	}
	c.Placeholder = p.s.t(c.Placeholder)
	p.DefaultPainter.PaintTextField(canvas, &c)
	if c.Focused && c.DisplayText == "" {
		canvas.DrawText(c.Placeholder, c.ContentRect, p.TextFieldFontSize(), on.WithAlpha(.25), false, widget.TextAlignLeft)
	}
}

// choicePainter draws dropdowns that fit into a row of the inspector.
type choicePainter struct{ s style }

func (p choicePainter) MenuStyle() dropdown.MenuStyle {
	m := dropdown.DefaultPainter{}.MenuStyle()
	if d, ok := p.s.look.Dropdown.(dropdown.MenuStyler); ok {
		m = d.MenuStyle()
	}
	m.ItemHeight, m.FontSize, m.Padding, m.Radius = rowHeight, rowFont, 10, 4
	return m
}

func (p choicePainter) PaintTrigger(canvas widget.Canvas, st *dropdown.TriggerPaintState) {
	b, on := st.Bounds, p.s.color("onSurface")
	border := on.WithAlpha(.2)
	if st.Focused || st.Open {
		border = p.s.accent()
	}
	canvas.DrawRoundRect(b, on.WithAlpha(.06), 4)
	canvas.StrokeRoundRect(b, border, 4, 1)
	x, y := b.Max.X-13, b.Center().Y
	canvas.DrawLine(geometry.Pt(x-4, y-2), geometry.Pt(x, y+2), on.WithAlpha(.6), 1.5)
	canvas.DrawLine(geometry.Pt(x, y+2), geometry.Pt(x+4, y-2), on.WithAlpha(.6), 1.5)
	fg := on
	if st.IsPlaceholder || st.SelectedText == p.s.t(unset) {
		fg = on.WithAlpha(.35)
	}
	text := geometry.Rect{Min: geometry.Pt(b.Min.X+8, b.Min.Y), Max: geometry.Pt(b.Max.X-22, b.Max.Y)}
	canvas.PushClip(text)
	canvas.DrawText(p.s.t(st.SelectedText), text, rowFont, fg, false, widget.TextAlignLeft)
	canvas.PopClip()
}

func (p choicePainter) PaintMenu(canvas widget.Canvas, st *dropdown.MenuPaintState) {
	var theme dropdown.Painter = dropdown.DefaultPainter{}
	if d := p.s.look.Dropdown; d != nil {
		theme = d
	}
	theme.PaintMenu(canvas, st)
}
