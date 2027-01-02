package primitives

import (
	"image"
	"image/color"
	"math"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// shapedEllipsis ends a paragraph that a host's shaper cut off.
const shapedEllipsis = "…"

// Shaper lays the text out and paints it with s instead of the canvas, in
// the fonts the host registered with s: [TextWidget.FontFamily] and
// [TextWidget.Weight] name those. A text with effects keeps the canvas's text,
// which its effects are made for. Nil goes back to the canvas.
//
// The text is painted as a picture of its bounds, made again only when the
// paragraph, its color or its place in the bounds changes.
func (t *TextWidget) Shaper(s widget.ParagraphShaper) *TextWidget {
	if s != t.shaper {
		t.shaper = s
		t.shaped = shapedPicture{}
		t.SetNeedsRedraw(true)
		t.MarkNeedsLayout()
	}
	return t
}

// usesShaper reports whether the text goes through the host's shaper.
func (t *TextWidget) usesShaper() bool {
	return t.shaper != nil && t.effects == nil && t.effectsFn == nil && t.effectsSignal == nil
}

// shapedPicture is a paragraph painted, with what it was painted for.
type shapedPicture struct {
	para  widget.TextParagraph
	w, h  int
	x, y  float64
	color color.NRGBA
	img   *image.RGBA
}

// paragraphOptions returns the options text is laid out with in width, and
// whether it wraps.
func (t *TextWidget) paragraphOptions(text string, width float32) widget.ParagraphOptions {
	s := t.textStyle()
	o := widget.ParagraphOptions{
		Family:    s.FontFamily,
		Weight:    s.Weight,
		Italic:    s.Italic,
		Size:      float64(s.FontSize),
		MaxLines:  t.style.MaxLines,
		Align:     t.style.Align,
		Direction: t.laidOut.dir,
	}
	if o.Weight == 0 && s.Bold {
		o.Weight = 700
	}
	if t.lineHeightExplicit {
		o.LineHeight = float64(t.style.LineHeight)
	}
	ellipsis := t.style.Overflow == TextOverflowEllipsis
	if ellipsis {
		o.Ellipsis = shapedEllipsis
	}
	bounded := width > 0 && width < geometry.Infinity
	switch {
	case !bounded:
	case !t.style.NoWrap && t.style.MaxLines != 1:
		o.MaxWidth = float64(width)
	case ellipsis && (t.style.MaxLines == 1 || !hasHardBreak(text)):
		// One line that ends in dots where the width does.
		o.MaxWidth, o.MaxLines = float64(width), 1
	}
	return o
}

func hasHardBreak(s string) bool {
	for _, r := range s {
		switch r {
		case '\n', '\r', '\u2028', '\u2029':
			return true
		}
	}
	return false
}

// paragraph lays text out in the available size: wrapped at its width, with
// the lines that fit its height.
func (t *TextWidget) paragraph(text string, available geometry.Size) (widget.TextParagraph, widget.ParagraphOptions) {
	o := t.paragraphOptions(text, available.Width)
	p := t.shaper.Paragraph(text, o)
	if n := p.Lines(); n > 1 && available.Height < geometry.Infinity {
		_, h := p.Size()
		// Tolerate half a pixel lost to a parent's rounding, as the
		// canvas's text does.
		rows := max(1, int((float64(available.Height)+.5)/(h/float64(n))))
		if rows < n && (o.MaxLines <= 0 || rows < o.MaxLines) {
			o.MaxLines = rows
			p = t.shaper.Paragraph(text, o)
		}
	}
	return p, o
}

// shapeAt is breakAt through the host's shaper.
func (t *TextWidget) shapeAt(ctx widget.Context, text string, available geometry.Size) {
	p, o := t.paragraph(text, available)
	w, _ := p.Size()
	cut := p.Truncated() && o.Ellipsis == ""
	if o.MaxWidth == 0 && available.Width < geometry.Infinity && w > float64(available.Width)+.5 {
		cut = true // a line that does not wrap is cut off
	}
	t.laidOut = textLayout{
		text: text, style: t.style, dir: t.laidOut.dir, fonts: widget.TextFontsOf(ctx),
		short: p.Truncated(), cut: cut, para: p, paraWidth: o.MaxWidth,
	}
}

// drawShaped paints the paragraph laid out, or one laid out again for the
// bounds if it does not fit them.
func (t *TextWidget) drawShaped(ctx widget.Context, canvas widget.Canvas, text string, bounds geometry.Rect) {
	p, box := t.laidOut.para, t.laidOut.paraWidth
	pw, ph := p.Size()
	bw, bh := float64(bounds.Width()), float64(bounds.Height())
	if pw > bw+.5 || ph > bh+.5 {
		var o widget.ParagraphOptions
		p, o = t.paragraph(text, bounds.Size())
		pw, ph = p.Size()
		t.laidOut.para, t.laidOut.paraWidth, box = p, o.MaxWidth, o.MaxWidth
	}
	if box == 0 {
		box = pw // the paragraph's box is its widest line
	}
	// The lines stand in a box as wide as the paragraph was laid out for:
	// move it to the edge of the bounds that the text is aligned to.
	x := 0.0
	switch t.style.Align.Resolve(t.laidOut.dir == widget.RightToLeft) {
	case widget.TextAlignCenter:
		x = math.Round((bw - box) / 2)
	case widget.TextAlignRight:
		x = math.Round(bw - box)
	}
	w, h := int(math.Ceil(bw)), int(math.Ceil(bh))
	y := max(0, math.Round((float64(h)-ph)/2))
	r, g, b, a := t.resolveColor(ctx).RGBA8()
	c := color.NRGBA{R: r, G: g, B: b, A: a}
	pic := &t.shaped
	if pic.img == nil || !sameParagraph(pic.para, p) || pic.w != w || pic.h != h || pic.x != x || pic.y != y || pic.color != c {
		*pic = shapedPicture{para: p, w: w, h: h, x: x, y: y, color: c, img: p.Render(w, h, x, y, c)}
	}
	canvas.DrawImage(pic.img, bounds.Min)
}

// sameParagraph reports whether a and b are the same paragraph. One whose
// type cannot be compared is never the same.
func sameParagraph(a, b widget.TextParagraph) (same bool) {
	defer func() {
		if recover() != nil {
			same = false
		}
	}()
	return a == b
}
