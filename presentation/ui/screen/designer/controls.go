package designer

import (
	"time"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// toolSize is the width and the height of a button that is only an icon.
const toolSize = 30

// tool makes a button that is an icon, with its name in a tooltip. can is
// whether it does something now, and may be nil.
func (s Style) tool(icon, name string, do func(), can func() bool) (*button.Widget, widget.Widget) {
	b := button.New(button.Text(name), button.PainterOpt(toolPainter{style: s, icon: named(icon)}), button.OnClick(do),
		button.DisabledFn(func() bool { return can != nil && !can() }))
	return b, primitives.Sized(s.tip(b, name, popover.Bottom), primitives.Fixed(toolSize), primitives.Fixed(toolSize))
}

// toolPainter draws an icon that is quiet until the pointer is there.
type toolPainter struct {
	style Style
	icon  *glyph
}

func (toolPainter) ButtonHeight(button.Size) float32         { return toolSize }
func (toolPainter) ButtonPadding(button.Size) (x, y float32) { return 0, 0 }
func (toolPainter) ButtonFontSize(button.Size) float32       { return rowFont }
func (toolPainter) ButtonRadius() float32                    { return 5 }

func (p toolPainter) PaintButton(canvas widget.Canvas, st button.PaintState) {
	on := p.style.color("onSurface")
	color := on.WithAlpha(.75)
	if st.Hovered || st.Pressed || st.Focused {
		color = on
	}
	if st.Disabled {
		color = on.WithAlpha(.25)
	}
	p.style.back(canvas, st)
	p.icon.paint(canvas, st.Bounds, iconSize, color, color)
}

// back draws what is behind a quiet button.
func (s Style) back(canvas widget.Canvas, st button.PaintState) {
	on := s.color("onSurface")
	switch {
	case st.Disabled:
	case st.Pressed:
		canvas.DrawRoundRect(st.Bounds, on.WithAlpha(.16), 5)
	case st.Hovered:
		canvas.DrawRoundRect(st.Bounds, on.WithAlpha(.09), 5)
	}
	if st.Focused && !st.Disabled {
		canvas.StrokeRoundRect(st.Bounds.Expand(-.75), s.accent(), 5, 1.5)
	}
}

// itemPainter draws a button as an icon with a name.
type itemPainter struct {
	toolPainter
}

func (itemPainter) ButtonHeight(button.Size) float32 { return itemHeight }

// The name stands between the paddings, and gives up some of the right one to
// the icon.
func (itemPainter) ButtonPadding(button.Size) (x, y float32) { return (itemText + itemEnd) / 2, 0 }

const (
	itemHeight = 30
	itemIcon   = 8  // before the icon
	itemText   = 30 // before the name
	itemEnd    = 4  // after it
)

func (p itemPainter) PaintButton(canvas widget.Canvas, st button.PaintState) {
	on := p.style.color("onSurface")
	p.style.back(canvas, st)
	lines := on.WithAlpha(.75)
	if st.Hovered || st.Focused {
		lines = on
	}
	b := st.Bounds
	p.icon.paint(canvas, geometry.NewRect(b.Min.X+itemIcon, b.Min.Y, iconSize, b.Height()), iconSize, lines, p.style.accent())
	canvas.DrawText(st.Text, geometry.Rect{Min: geometry.Pt(b.Min.X+itemText, b.Min.Y), Max: b.Max}, rowFont, on.WithAlpha(.92), false, widget.TextAlignLeft)
}

// tip says something about a widget after a moment.
func (s Style) tip(w widget.Widget, text string, at popover.Placement) widget.Widget {
	return popover.NewTooltip(popover.TriggerWidget(w), popover.TooltipText(text), popover.PlacementOpt(at), popover.PainterOpt(tipPainter{style: s}),
		popover.MaxWidth(240), popover.Gap(6), popover.Delay(450*time.Millisecond))
}

type tipPainter struct {
	popover.DefaultPainter
	style Style
}

func (p tipPainter) PaintTooltip(canvas widget.Canvas, st *popover.TooltipPaintState) {
	on, back := p.style.color("onSurface"), p.style.floating()
	canvas.DrawRoundRect(st.Bounds, back, 5)
	canvas.StrokeRoundRect(st.Bounds, on.WithAlpha(.16), 5, 1)
	lines := st.Lines
	if len(lines) == 0 {
		lines = []popover.TooltipLine{{Text: st.Text, Bounds: st.Bounds.Inset(geometry.Insets{Left: 8, Right: 8})}}
	}
	for _, l := range lines {
		canvas.DrawText(l.Text, l.Bounds, rowFont, on.WithAlpha(.92), false, widget.TextAlignLeft)
	}
}

// itemGrid puts buttons into columns, as many as fit the longest of some names,
// which may be in other grids too, so that the columns of all are in line.
type itemGrid struct {
	*primitives.BoxWidget
	names []string
}

func newItemGrid(names []string) *itemGrid {
	g := &itemGrid{primitives.Grid(1).Gap(itemGap), names}
	g.SetSelf(g)
	return g
}

const itemGap = 4

func (g *itemGrid) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	if c.MaxWidth < geometry.Infinity {
		widest := float32(0)
		for _, name := range g.names {
			widest = max(widest, render.TextWidth(ctx, name, rowFont, false))
		}
		g.Columns(max(1, min(3, int((c.MaxWidth+itemGap)/(widest+itemText+itemEnd+itemGap)))))
	}
	return g.BoxWidget.Layout(ctx, c)
}
