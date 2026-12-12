package ui

import (
	"image"
	"image/color"
	"math"
	"testing"
	"unicode/utf8"

	"github.com/gogpu/ui/offscreen"
	"github.com/gogpu/ui/primitives"
	"github.com/gogpu/ui/widget"

	"github.com/trogonengine/trogon/contracts/ui"
)

// fakeShaper lays out every rune as an 8 px cell. Its ink reaches 8 px
// above and 8 px below the line box, as Arabic marks do with Inter's box.
// The real shaper is tested in plugins/text/shape and, through this
// package, in cmd/game and cmd/editor.
type fakeShaper struct{ rtl bool }

type fakeLine struct {
	s   string
	rtl bool
}

const cell, fakeAsc, fakeDesc, fakeOver = 8.0, 10.0, 4.0, 8.0

func (f fakeShaper) NeedsShaping(s string) bool { return s != "" && s[0] == '!' }
func (f fakeShaper) Layout(s string, _ float64, _ bool) ui.TextLine {
	return fakeLine{s, f.rtl}
}

func (l fakeLine) Width() float64 { return cell * float64(utf8.RuneCountInString(l.s)) }
func (l fakeLine) RTL() bool      { return l.rtl }
func (l fakeLine) Box() (float64, float64, float64, float64) {
	return fakeAsc, fakeDesc, fakeAsc + fakeOver, fakeDesc + fakeOver
}
func (l fakeLine) CaretX(off int) float64 {
	x := cell * float64(utf8.RuneCountInString(l.s[:off]))
	if l.rtl {
		return l.Width() - x
	}
	return x
}
func (l fakeLine) Selection(a, b int) [][2]float64 {
	if a == b {
		return nil
	}
	p, q := l.CaretX(a), l.CaretX(b)
	return [][2]float64{{min(p, q), max(p, q)}}
}

// Render fills the middle 6 px of each cell over the whole ink height.
func (l fakeLine) Render(w, h int, x, y float64, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	r, g, b, a := c.RGBA()
	ink := color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)}
	for i := range utf8.RuneCountInString(l.s) {
		x0 := int(x + cell*float64(i) + 1)
		for py := int(y - fakeAsc - fakeOver); py < int(y+fakeDesc+fakeOver); py++ {
			for px := x0; px < x0+6; px++ {
				if image.Pt(px, py).In(img.Rect) {
					img.SetRGBA(px, py, ink)
				}
			}
		}
	}
	return img
}

func withShaper(t *testing.T, s ui.TextShaper) {
	t.Helper()
	SetShaper(s)
	t.Cleanup(func() { SetShaper(nil) })
}

var (
	fieldFg  = widget.Hex(0x58d8c9)
	fieldInk = widget.Hex(0x101418)
)

func same(a color.RGBA, b color.NRGBA) bool { return a.R == b.R && a.G == b.G && a.B == b.B }

// drawField renders a field as the inspector does and returns the image
// with the x of the line's left edge and its baseline.
func drawField(f *shapedText, w, h int) (img *image.RGBA, x, y float64) {
	x = math.Round(f.origin(float64(w)))
	y = math.Round((float64(h)-(fakeAsc+fakeDesc))/2 + fakeAsc)
	return f.render(w, h, x, y), x, y
}

func TestShapedFieldCaret(t *testing.T) {
	for _, rtl := range []bool{false, true} {
		withShaper(t, fakeShaper{rtl})
		const s = "!abא"
		const w, h = 100, 28
		for _, off := range []int{0, 1, 2, 3, len(s)} {
			f := shapedField(s, off, off, 14, w, fieldFg, fieldInk)
			img, x, y := drawField(f, w, h)
			// A caret at the field's right edge is drawn just inside it,
			// over the last glyph; any other caret falls in a gap between
			// the fake glyphs, empty without a caret.
			edge := int(math.Round(x + f.line.CaretX(off)))
			want := min(w-2, max(0, edge))
			label := shapedLabel(s, 14, false, fieldFg, w)
			plain := label.render(w, h, x, y)
			for py := int(y - fakeAsc); py < int(y+fakeDesc); py++ {
				if c := img.RGBAAt(want, py); c.A != 255 || !same(c, nrgba(fieldFg)) {
					t.Fatalf("rtl %v offset %d: no caret at %d,%d", rtl, off, want, py)
				}
				if want == edge && plain.RGBAAt(want, py).A != 0 {
					t.Fatalf("rtl %v offset %d: column %d is not a gap", rtl, off, want)
				}
			}
		}
		// RTL text starts at the right edge of the field, LTR at the left.
		f := shapedField(s, 0, 0, 14, w, fieldFg, fieldInk)
		if got, want := f.origin(w), map[bool]float64{false: 0, true: w - f.line.Width()}[rtl]; got != want {
			t.Fatalf("rtl %v: origin %.1f, want %.1f", rtl, got, want)
		}
	}
}

func TestShapedFieldScroll(t *testing.T) {
	withShaper(t, fakeShaper{})
	s := "!" + string(make([]byte, 39)) // 40 cells, 320 px
	for _, off := range []int{0, 20, 40} {
		f := shapedField(s, off, off, 14, 100, fieldFg, fieldInk)
		x := f.origin(100) + f.line.CaretX(off)
		if x < 0 || x > 100 {
			t.Fatalf("caret at offset %d drawn at %.1f, outside the field", off, x)
		}
	}
}

func TestShapedFieldSelection(t *testing.T) {
	withShaper(t, fakeShaper{true})
	const s = "!abcd"
	const w, h = 100, 28
	f := shapedField(s, 4, 2, 14, w, fieldFg, fieldInk)
	img, x, _ := drawField(f, w, h)
	sel := f.line.Selection(2, 4)
	x0, x1 := int(math.Round(x+sel[0][0])), int(math.Round(x+sel[0][1]))
	for px := range w {
		inside := px >= x0 && px < x1
		glyph := (px-int(x))%8 >= 1 && (px-int(x))%8 < 7 && px >= int(x)
		// The fake ink fills its columns top to bottom; between glyphs the
		// top row shows the selection background or nothing.
		if top := img.RGBAAt(px, 0); !glyph && inside != (top.A == 255 && same(top, nrgba(fieldFg))) {
			t.Fatalf("x %d: inside %v, background %v", px, inside, top)
		}
		mid := img.RGBAAt(px, h/2)
		if inside && glyph && !same(mid, nrgba(fieldInk)) {
			t.Fatalf("x %d: selected glyph drawn %v", px, mid)
		}
		if !inside && glyph && !same(mid, nrgba(fieldFg)) {
			t.Fatalf("x %d: glyph drawn %v", px, mid)
		}
	}
}

// TestShapedOverflow puts a line whose ink is taller than the line box in a
// row with 6 px padding, as the book and inspector do. Its ink is drawn in
// full, overflowing into the padding instead of being clipped.
func TestShapedOverflow(t *testing.T) {
	withShaper(t, fakeShaper{})
	row := primitives.HBox(shapedLabel("!ab", 21, false, fieldInk, 40)).Height(40).PaddingXY(0, 6)
	r := offscreen.NewRenderer(40, 40, offscreen.WithBackground(widget.Hex(0xffffff)))
	r.Render(row)
	img := r.Image()
	lo, hi := 40, -1
	for y := range 40 {
		if img.RGBAAt(4, y).R < 128 {
			lo, hi = min(lo, y), max(hi, y)
		}
	}
	if got, want := hi-lo+1, int(fakeAsc+fakeDesc+2*fakeOver); got != want {
		t.Fatalf("ink spans %d px (%d..%d), want %d", got, lo, hi, want)
	}
}

func TestNoShaper(t *testing.T) {
	SetShaper(nil)
	if needsShaping("!שלום") {
		t.Fatal("no shaper installed, but text routed to it")
	}
	withShaper(t, fakeShaper{})
	if !needsShaping("!x") || needsShaping("x") {
		t.Fatal("shaper not consulted")
	}
}
