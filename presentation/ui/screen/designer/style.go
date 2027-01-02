package designer

import (
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/core/scrollview"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/core/treeview"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/theme/material3"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Style is how the editor itself looks, apart from the screen in it. The
// zero value is dark.
type Style struct {
	Look *screen.Look     // colors, buttons and scrollbars
	Tree treeview.Painter // of the structure. Without one it has the colors of Look
}

func (s Style) withDefaults() Style {
	if s.Look == nil {
		s.Look = screen.DefaultLook()
	}
	if s.Tree == nil {
		t, on := material3.NewDark(widget.Hex(0x6750A4)), s.color("onSurface")
		t.Colors.Primary, t.Colors.OnSurface, t.Colors.OnSurfaceVariant = s.accent(), on, on.WithAlpha(.7)
		s.Tree = structurePainter{material3.TreeViewPainter{Theme: t}, on, s.accent()}
	}
	return s
}

func (s Style) color(name string) widget.Color { return s.Look.Colors[name] }

// accent marks what has the focus, is chosen or stands out.
func (s Style) accent() widget.Color {
	if c, ok := s.Look.Colors["primary"]; ok {
		return c
	}
	return accent
}

// floating is behind what stands above the panels, such as a menu.
func (s Style) floating() widget.Color {
	return s.color("surface").Lerp(s.color("onSurface"), .07)
}

func (s Style) text(text string, size float32) *primitives.TextWidget {
	return primitives.Text(text).FontSize(size).Color(s.color("onSurface"))
}

// heading is the title of a panel, with a line below it.
func (s Style) heading(text string) widget.Widget {
	return primitives.VBox(
		primitives.Box(s.text(text, 13).Bold()).PaddingXY(panelInset, 12),
		primitives.Box().Height(1).Background(s.color("onSurface").WithAlpha(.1)),
	).CrossAlign(primitives.CrossAxisStretch)
}

// section is the title of a group in a panel.
func (s Style) section(text string) widget.Widget {
	return primitives.Box(s.text(text, 12).Bold().Color(s.color("onSurface").WithAlpha(.7))).PaddingTop(10).PaddingBottom(2)
}

func (s Style) button(text string, variant button.Variant, do func()) *button.Widget {
	o := []button.Option{button.Text(text), button.SizeOpt(button.Small), button.VariantOpt(variant), button.OnClick(do)}
	if p := s.Look.Button; p != nil {
		o = append(o, button.PainterOpt(p))
	}
	return button.New(o...)
}

func (s Style) scroll(content widget.Widget) widget.Widget {
	var o []scrollview.Option
	if p := s.Look.ScrollView; p != nil {
		o = append(o, scrollview.PainterOpt(p))
	}
	return scrollview.New(content, o...)
}

// scrollToFocus is like scroll, and shows the control that gets the focus.
func (s Style) scrollToFocus(content *follower) widget.Widget {
	y := state.NewSignal[float32](0)
	o := []scrollview.Option{scrollview.ScrollYSignal(y)}
	if p := s.Look.ScrollView; p != nil {
		o = append(o, scrollview.PainterOpt(p))
	}
	view := scrollview.New(content, o...)
	content.focused = func(r geometry.Rect) {
		const room = 12 // for what stands around it
		if h := view.ViewportSize().Height; h > 0 {
			y.Set(max(0, min(r.Min.Y-room, max(y.Get(), r.Max.Y+room-h))))
		}
	}
	return view
}

// The inspector shows many properties at once, so its controls are lower
// than those of a theme.
const (
	rowHeight  = 30
	rowFont    = 12
	fieldGap   = 6
	panelInset = 16
	// Align icons inside list items with the panel heading.
	panelPadding = panelInset - itemIcon
)

// menu makes a dropdown that fits into a row. icon returns that of an item, or
// nil, and may be nil itself.
func (s Style) menu(width primitives.Extent, index state.Signal[int], items []string, icon func(item string) *glyph, change func(i int, word string)) widget.Widget {
	if icon != nil && !slices.ContainsFunc(items, func(it string) bool { return icon(it) != nil }) {
		icon = nil
	}
	o := []dropdown.Option{dropdown.Items(items...), dropdown.SelectedSignal(index), dropdown.OnChange(change), dropdown.PainterOpt(menuPainter{style: s, icon: icon})}
	if icon != nil {
		o = append(o, dropdown.MaxVisibleItems(12), dropdown.PaintItem(rowHeight, func(_ widget.Context, canvas widget.Canvas, st *dropdown.ItemPaintState) {
			b := st.Bounds.Inset(geometry.Insets{Left: 6})
			s.iconText(canvas, b, icon(st.Item.Value), st.Item.Value, st.Style.Colors.TextColor)
		}))
	}
	return primitives.Sized(dropdown.New(o...), width, primitives.Fixed(rowHeight))
}

// iconText draws an icon, if there is one, and a word beside it.
func (s Style) iconText(canvas widget.Canvas, b geometry.Rect, icon *glyph, text string, color widget.Color) {
	if icon != nil {
		icon.paint(canvas, geometry.NewRect(b.Min.X, b.Min.Y, iconSize, b.Height()), iconSize, color.WithAlpha(color.A*.8), s.accent())
	}
	b.Min.X += iconSize + 7
	canvas.DrawText(text, b, rowFont, color, false, widget.TextAlignLeft)
}

// picture is an icon as a widget.
func (s Style) picture(icon *glyph, size float32) widget.Widget {
	w := &iconWidget{style: s, icon: icon}
	w.SetVisible(true)
	return primitives.Sized(w, primitives.Fixed(size), primitives.Fixed(size))
}

type iconWidget struct {
	widget.WidgetBase
	style Style
	icon  *glyph
}

func (w *iconWidget) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return c.Constrain(geometry.Sz(iconSize, iconSize))
}

func (w *iconWidget) Draw(_ widget.Context, canvas widget.Canvas) {
	b := w.Bounds()
	w.icon.paint(canvas, b, b.Width(), w.style.color("onSurface").WithAlpha(.85), w.style.accent())
}

func (*iconWidget) Event(widget.Context, event.Event) bool { return false }
func (*iconWidget) Children() []widget.Widget              { return nil }

// fieldPainter draws text fields that fit into a row.
type fieldPainter struct {
	textfield.DefaultPainter
	style  Style
	search bool // whether it has a magnifying glass
}

func (p fieldPainter) ContentPadding() (horizontal, vertical float32) {
	if p.search {
		return 32, 6
	}
	return 10, 6
}
func (fieldPainter) TextFieldFontSize() float32 { return rowFont }

func (p fieldPainter) PaintTextField(canvas widget.Canvas, st *textfield.PaintState) {
	c, on := *st, p.style.color("onSurface")
	c.ColorScheme = textfield.TextFieldColorScheme{
		Background: on.WithAlpha(.06), Border: on.WithAlpha(.2), FocusBorder: p.style.accent(), ErrorBorder: warn, TextColor: on,
		Placeholder: on.WithAlpha(.35), CursorColor: on, DisabledBg: on.WithAlpha(.02), DisabledFg: on.WithAlpha(.3),
		SelectionBg: p.style.accent().WithAlpha(.35), ErrorText: warn,
	}
	p.DefaultPainter.PaintTextField(canvas, &c)
	if p.search {
		named("ui-search").paint(canvas, geometry.NewRect(c.Bounds.Min.X+8, c.Bounds.Min.Y, iconSize, c.Bounds.Height()), 14, on.WithAlpha(.6), on)
	}
	if c.Focused && c.DisplayText == "" { // what it is without a text, as before
		canvas.DrawText(c.Placeholder, c.ContentRect, rowFont, on.WithAlpha(.25), false, widget.TextAlignLeft)
	}
}

// menuPainter draws dropdowns that fit into a row. The open menu is the
// theme's.
type menuPainter struct {
	style Style
	icon  func(item string) *glyph // nil without icons
}

// MenuStyle is that of the theme, in the sizes of the inspector.
func (p menuPainter) MenuStyle() dropdown.MenuStyle {
	m := dropdown.DefaultPainter{}.MenuStyle()
	if d, ok := p.style.Look.Dropdown.(dropdown.MenuStyler); ok {
		m = d.MenuStyle()
	}
	m.ItemHeight, m.FontSize, m.Padding, m.Radius = rowHeight, rowFont, 10, 4
	return m
}

// frame draws the border and the arrow.
func (p menuPainter) frame(canvas widget.Canvas, st *dropdown.TriggerPaintState) {
	b, on := st.Bounds, p.style.color("onSurface")
	border := on.WithAlpha(.2)
	if st.Focused || st.Open {
		border = p.style.accent()
	}
	canvas.DrawRoundRect(b, on.WithAlpha(.06), 4)
	canvas.StrokeRoundRect(b, border, 4, 1)
	x, y := b.Max.X-13, b.Center().Y
	canvas.DrawLine(geometry.Pt(x-4, y-2), geometry.Pt(x, y+2), on.WithAlpha(.6), 1.5)
	canvas.DrawLine(geometry.Pt(x, y+2), geometry.Pt(x+4, y-2), on.WithAlpha(.6), 1.5)
}

func (p menuPainter) PaintTrigger(canvas widget.Canvas, st *dropdown.TriggerPaintState) {
	p.frame(canvas, st)
	b, on := st.Bounds, p.style.color("onSurface")
	fg := on
	if st.SelectedText == unset || st.IsPlaceholder {
		fg = on.WithAlpha(.35)
	}
	text := geometry.Rect{Min: geometry.Pt(b.Min.X+8, b.Min.Y), Max: geometry.Pt(b.Max.X-22, b.Max.Y)}
	canvas.PushClip(text)
	if icon := p.iconOf(st.SelectedText); icon != nil {
		p.style.iconText(canvas, text, icon, st.SelectedText, fg)
	} else {
		canvas.DrawText(st.SelectedText, text, rowFont, fg, false, widget.TextAlignLeft)
	}
	canvas.PopClip()
}

func (p menuPainter) iconOf(item string) *glyph {
	if p.icon == nil {
		return nil
	}
	return p.icon(item)
}

func (p menuPainter) PaintMenu(canvas widget.Canvas, st *dropdown.MenuPaintState) {
	var theme dropdown.Painter = dropdown.DefaultPainter{}
	if d := p.style.Look.Dropdown; d != nil {
		theme = d
	}
	theme.PaintMenu(canvas, st)
}
