package ui

import (
	"image"
	"image/color"
	"math"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

// Hosts can opt into shaping independently. A nil shaper keeps toolkit text.
func needsShaping(sh ui.TextShaper, s string) bool {
	return sh != nil && sh.NeedsShaping(s)
}

// shapedText draws one line laid out by the installed shaper. Right-to-left
// paragraphs align to the right edge of the widget's width. In a field it
// also draws the caret and selection, scrolled to keep the caret visible.
type shapedText struct {
	widget.WidgetBase
	line          ui.TextLine
	fg            widget.Color
	width, height float32
	field         bool
	caret, anchor int
	selFg, selBg  widget.Color
	// preedit is an input method composition, underlined; noCaret hides
	// the caret.
	preedit [2]int
	noCaret bool
}

// shapedLabel lays out s at size. A width of zero uses the shaped width.
// Call it only when needsShaping(s) is true.
func shapedLabel(sh ui.TextShaper, s string, size float32, bold bool, fg widget.Color, width float32) *shapedText {
	l := sh.Layout(s, float64(size), bold)
	asc, desc, _, _ := l.Box()
	t := &shapedText{line: l, fg: fg, width: width, height: float32(math.Ceil(max(asc+desc, float64(size)*1.2)))}
	if width <= 0 {
		t.width = float32(math.Ceil(l.Width()))
	}
	t.SetVisible(true)
	return t
}

// label is one line of menu or HUD text. Text the toolkit cannot draw
// takes the shaped path, with the paragraph's start edge at the start of
// width; other text keeps the toolkit's widget.
func label(sh ui.TextShaper, s string, size float32, bold bool, fg widget.Color, width float32) widget.Widget {
	if needsShaping(sh, s) {
		return shapedLabel(sh, s, size, bold, fg, width)
	}
	t := primitives.Text(s).MaxLines(1).FontSize(size).Color(fg)
	if bold {
		t.Bold()
	}
	return t
}

// shapedField is the focused form of a text field: caret and anchor are
// byte offsets on grapheme boundaries, as cmd/editor keeps them.
func shapedField(sh ui.TextShaper, s string, caret, anchor int, size float32, width float32, fg, selFg widget.Color) *shapedText {
	t := shapedLabel(sh, s, size, false, fg, width)
	t.field, t.caret, t.anchor, t.selFg, t.selBg = true, caret, anchor, selFg, fg
	return t
}

func (t *shapedText) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	size := c.Constrain(geometry.Sz(t.width, t.height))
	t.SetBounds(geometry.FromPointSize(t.Position(), size))
	return size
}

func (t *shapedText) Event(widget.Context, event.Event) bool { return false }
func (t *shapedText) Children() []widget.Widget              { return nil }

func nrgba(c widget.Color) color.NRGBA {
	b := func(v float32) uint8 { return uint8(math.Round(float64(min(1, max(0, v)) * 255))) }
	return color.NRGBA{b(c.R), b(c.G), b(c.B), b(c.A)}
}

// origin returns the x of the line's left edge within a box of width w.
func (t *shapedText) origin(w float64) float64 {
	l := t.line
	if l.Width() <= w || !t.field {
		// Align to the paragraph's start edge. Text too long for a label
		// keeps its start and clips its end.
		if l.RTL() {
			return w - l.Width()
		}
		return 0
	}
	// Scroll a field so the caret stays inside.
	x := w/2 - l.CaretX(t.caret)
	return min(0, max(w-l.Width()-2, x))
}

// Draw centres Inter's line box in the bounds, as gogpu/ui does for its
// text, then lets taller Arabic and Hebrew marks overflow into the
// surrounding padding instead of clipping them.
func (t *shapedText) Draw(_ widget.Context, canvas widget.Canvas) {
	b := t.Bounds()
	w, h := int(math.Ceil(float64(b.Width()))), int(math.Ceil(float64(b.Height())))
	if w <= 0 || h <= 0 {
		return
	}
	asc, desc, inkAsc, inkDesc := t.line.Box()
	over := int(math.Ceil(max(0, inkAsc-asc, inkDesc-desc)))
	x := math.Round(t.origin(float64(w)))
	y := math.Round((float64(h)-(asc+desc))/2+asc) + float64(over)
	img := t.render(w, h+2*over, x, y)
	canvas.DrawImage(img, geometry.Pt(b.Min.X, b.Min.Y-float32(over)))
}

// render composes the glyphs, selection and caret into one image, so the
// canvas only composites it.
func (t *shapedText) render(w, h int, x, y float64) *image.RGBA {
	l := t.line
	img := l.Render(w, h, x, y, nrgba(t.fg))
	if !t.field {
		return img
	}
	a, b := min(t.caret, t.anchor), max(t.caret, t.anchor)
	if a != b {
		bg := nrgba(t.selBg)
		on := l.Render(w, h, x, y, nrgba(t.selFg))
		for _, iv := range l.Selection(a, b) {
			x0, x1 := max(0, int(math.Round(x+iv[0]))), min(w, int(math.Round(x+iv[1])))
			for py := range h {
				for px := x0; px < x1; px++ {
					// Selected glyphs over the selection colour.
					c := on.RGBAAt(px, py)
					k := 255 - uint32(c.A)
					img.SetRGBA(px, py, color.RGBA{
						uint8(uint32(c.R) + uint32(bg.R)*k/255),
						uint8(uint32(c.G) + uint32(bg.G)*k/255),
						uint8(uint32(c.B) + uint32(bg.B)*k/255),
						255,
					})
				}
			}
		}
		return img
	}
	c := nrgba(t.fg)
	asc, desc, _, _ := l.Box()
	if t.preedit[1] > t.preedit[0] {
		// Underline the composition 2 px below the baseline.
		for _, iv := range l.Selection(t.preedit[0], t.preedit[1]) {
			x0, x1 := max(0, int(math.Round(x+iv[0]))), min(w, int(math.Round(x+iv[1])))
			for py := int(y) + 2; py < min(h, int(y)+4); py++ {
				for px := x0; px < x1; px++ {
					img.SetRGBA(px, py, color.RGBA{c.R, c.G, c.B, 255})
				}
			}
		}
	}
	if t.noCaret {
		return img
	}
	cx := int(math.Round(x + l.CaretX(t.caret)))
	cx = min(w-2, max(0, cx))
	top, bottom := max(0, int(y-asc)), min(h, int(math.Ceil(y+desc)))
	for py := top; py < bottom; py++ {
		for px := cx; px < cx+2; px++ {
			img.SetRGBA(px, py, color.RGBA{c.R, c.G, c.B, 255})
		}
	}
	return img
}
