package ui

import (
	"bytes"
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

// TestShapedFieldPreedit underlines an input method composition and hides
// the caret when the input method shows none (U7a, M4a.16).
func TestShapedFieldPreedit(t *testing.T) {
	sh := fakeShaper{}
	const s = "!abcd" // the preedit is "ab", bytes 1 to 3
	const w, h = 100, 28
	f := shapedField(sh, s, 4, 4, 14, w, fieldFg, fieldInk)
	f.preedit = [2]int{1, 3}
	img, x, y := drawField(f, w, h)
	under := int(y) + 2
	for _, c := range []float64{1, 2} {
		for _, dx := range []float64{0, 7} { // gaps between fake glyphs
			px := int(math.Round(x + cell*c + dx))
			if got := img.RGBAAt(px, under); !same(got, nrgba(fieldFg)) {
				t.Fatalf("no underline at cell %v+%v: %v", c, dx, got)
			}
		}
	}
	if got := img.RGBAAt(int(math.Round(x+cell*3)), under); got.A != 0 {
		t.Fatalf("underline past the preedit: %v", got)
	}
	caret := int(math.Round(x + f.line.CaretX(4)))
	if img.RGBAAt(caret, int(y)-5).A == 0 {
		t.Fatal("caret missing")
	}
	f.noCaret = true
	img, _, _ = drawField(f, w, h)
	if c := img.RGBAAt(caret, int(y)-5); c.A != 0 {
		t.Fatalf("hidden caret drawn: %v", c)
	}
	if !same(img.RGBAAt(int(math.Round(x+cell)), under), nrgba(fieldFg)) {
		t.Fatal("underline lost with the caret hidden")
	}
}

// TestFieldPanelPreedit draws a composing field through the shaper even
// when its text would not need shaping.
func TestFieldPanelPreedit(t *testing.T) {
	fields := &ui.FieldPanel{Editing: true, Caret: 3, Anchor: 3, Rows: []ui.FieldLine{{Label: "Name", Value: "abc"}}}
	p := ui.Editor{Width: 1280, Height: 800, Fields: fields, Shaper: fakeShaper{}}
	plain := EditorOverlay(p)
	fields.Preedit, fields.NoCaret = [2]int{1, 3}, true
	composed := EditorOverlay(p)
	if bytes.Equal(plain.Pix, composed.Pix) {
		t.Fatal("the composition did not change the field")
	}
}
