package ui

import (
	"image"
	"image/draw"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/widget"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

// EditorPainter retains the fixed-size hierarchy font across wheel events.
// The bounded cache covers printable ASCII and the truncation mark. Other
// scripts pass through the regular whole-label layout and shaping path.
type EditorPainter struct {
	glyph     [2][96]glyphCell
	labels    labelBatch
	labLabels labelBatch
	masks     [nSymbols][]iconLayer
}
type glyphCell struct {
	img        *image.RGBA
	x, advance int
}

func (cache *EditorPainter) cell(ch rune, style int) glyphCell {
	index := ch - ' '
	if ch == '…' {
		index = 95
	}
	cell := &cache.glyph[style][index]
	if cell.img == nil {
		cache.loadAlphabet(style)
	}
	return *cell
}

// Build an alphabet in one offscreen pass instead of creating one
// renderer per character on the first scroll through an unfamiliar name.
func (cache *EditorPainter) loadAlphabet(style int) {
	bg, fg := widget.Hex(rail), widget.Hex(typeBright)
	if style == 1 {
		bg, fg = widget.Hex(selected), widget.Hex(typeBright)
	}
	var rows [96]widget.Widget
	for i := range rows {
		ch := rune(' ' + i)
		if i == 95 {
			ch = '…'
		}
		rows[i] = primitives.HBox(primitives.Text(string(ch)).FontSize(14).Color(fg)).Width(32).Height(ui.EditorRow).PaddingXY(8, 6).Background(bg)
	}
	r := offscreen.NewRenderer(32, 96*ui.EditorRow, offscreen.WithBackground(bg))
	r.Render(primitives.VBox(rows[:]...))
	for i := range rows {
		img := r.Image().SubImage(image.Rect(0, i*ui.EditorRow, 32, (i+1)*ui.EditorRow)).(*image.RGBA)
		img.Rect = image.Rect(0, 0, 32, ui.EditorRow)
		cell := &cache.glyph[style][i]
		lo, hi := 32, 0
		for y := range ui.EditorRow {
			for x := range 32 {
				if img.RGBAAt(x, y) != img.RGBAAt(0, 0) {
					lo, hi = min(lo, x), max(hi, x+1)
				}
			}
		}
		if hi == 0 {
			lo, hi = 0, 3
		}
		*cell = glyphCell{img, lo, max(4, hi-lo+1)}
	}
}

func (cache *EditorPainter) rows(dst *image.RGBA, p ui.Editor, start, end int) {
	l, _, _ := p.Dock.Sizes(p.Width, p.Height)
	for i := start; i < end; i++ {
		y := ui.HierarchyFirst + i*ui.EditorRow
		rect := image.Rect(0, y, l-1, y+ui.EditorRow)
		label := trimEditor(strings.TrimPrefix(p.Rows[i], "[H] "), max(4, (l-80)/8))
		simple := true
		for _, ch := range label {
			if ch != '…' && (ch < ' ' || ch > '~') {
				simple = false
				break
			}
		}
		if !simple {
			r := offscreen.NewRenderer(l, ui.EditorRow, offscreen.WithBackground(widget.Hex(rail)))
			r.Render(hierarchyRow(p, i, label, l))
			draw.Draw(dst, rect, r.Image(), image.Point{}, draw.Src)
			cache.rowSymbols(dst, p, i, l, y)
			continue
		}
		style := 0
		if i == p.Selected || i < len(p.Marked) && p.Marked[i] {
			style = 1
		}
		blank := cache.cell(' ', style)
		draw.Draw(dst, rect, image.NewUniform(blank.img.RGBAAt(0, 0)), image.Point{}, draw.Src)
		cache.rowSymbols(dst, p, i, l, y)
		x := 40
		for _, ch := range label {
			g := cache.cell(ch, style)
			if x+g.advance > l-39 {
				break
			}
			draw.Draw(dst, image.Rect(x, y, x+g.advance, y+ui.EditorRow), g.img, image.Pt(g.x, 0), draw.Src)
			x += g.advance
		}
	}
}

func (cache *EditorPainter) rowSymbols(dst *image.RGBA, p ui.Editor, i, l, y int) {
	k := ui.EntityNode
	if i < len(p.Icons) {
		k = p.Icons[i]
	}
	s, c := typeIcon(k)
	v, fg := eye, uint32(typeQuiet)
	if i == p.Selected || i < len(p.Marked) && p.Marked[i] {
		fg = cyan
	}
	if i < len(p.Hidden) && p.Hidden[i] {
		v, fg = closedEye, orange
	}
	cache.icon(dst, s, 23, y+ui.EditorRow/2, c)
	cache.icon(dst, v, l-23, y+ui.EditorRow/2, fg)
}
