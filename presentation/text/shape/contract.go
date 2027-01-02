package shape

import (
	"image"
	"image/color"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

// Fonts is the registry of contracts/ui: a game can register its fonts
// through the contract.
var _ ui.TextFonts = (*Fonts)(nil)

// FontShaper returns sh as a contracts/ui.FontShaper: the same shaper, with
// its fonts and caches, whose LayoutFont and Paragraph take the contract's
// types. It allocates nothing, and neither does a paragraph laid out before.
func (sh *Shaper) FontShaper() ui.FontShaper { return (*fontShaper)(sh) }

type fontShaper Shaper

func (f *fontShaper) NeedsShaping(s string) bool { return (*Shaper)(f).NeedsShaping(s) }

func (f *fontShaper) Layout(s string, size float64, bold bool) ui.TextLine {
	return (*Shaper)(f).layout(s, size, bold)
}

func (f *fontShaper) LayoutFont(s string, size float64, font ui.TextFont) ui.TextLine {
	return (*Shaper)(f).LayoutFont(s, size, fontOf(font))
}

func (f *fontShaper) Paragraph(s string, o ui.TextOptions) ui.TextParagraph {
	return paragraphView{(*Shaper)(f).Paragraph(s, Options{
		Font:       fontOf(o.Font),
		Size:       o.Size,
		MaxWidth:   o.MaxWidth,
		MaxLines:   o.MaxLines,
		Ellipsis:   o.Ellipsis,
		LineHeight: o.LineHeight,
		Spacing:    o.Spacing,
		Align:      alignOf(o.Align),
		Direction:  directionOf(o.Direction),
	})}
}

func fontOf(f ui.TextFont) Font { return Font{Family: f.Family, Weight: f.Weight, Italic: f.Italic} }

func alignOf(a ui.TextAlign) Align {
	switch a {
	case ui.TextAlignCenter:
		return AlignCenter
	case ui.TextAlignEnd:
		return AlignEnd
	case ui.TextAlignLeft:
		return AlignLeft
	case ui.TextAlignRight:
		return AlignRight
	}
	return AlignStart
}

func directionOf(d ui.TextDirection) Direction {
	switch d {
	case ui.TextDirLTR:
		return DirLTR
	case ui.TextDirRTL:
		return DirRTL
	}
	return DirAuto
}

// paragraphView is a [Paragraph] as a contracts/ui.TextParagraph. A
// struct of one pointer goes into an interface without an allocation.
type paragraphView struct{ p *Paragraph }

func (v paragraphView) Size() (width, height float64) { return v.p.Width, v.p.Height }
func (v paragraphView) Truncated() bool               { return v.p.Truncated }
func (v paragraphView) Lines() int                    { return len(v.p.Lines) }

func (v paragraphView) Line(i int) ui.TextParagraphLine {
	l := v.p.Lines[i]
	return ui.TextParagraphLine{Line: l.Line, X: l.X, Baseline: l.Baseline, Start: l.Start, End: l.End}
}

func (v paragraphView) Render(w, h int, x, y float64, c color.Color) *image.RGBA {
	return v.p.Render(w, h, x, y, c)
}
