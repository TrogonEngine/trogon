package textmetrics

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// boxCanvas lays every text out with the same boxes.
type boxCanvas struct {
	widget.Canvas
	boxes []widget.RuneBox
	width float32
	rtl   bool
}

func (c boxCanvas) RuneBoxes(string, widget.TextStyle) ([]widget.RuneBox, float32, bool) {
	return c.boxes, c.width, c.rtl
}

// "abc אבג" in a left-to-right paragraph, each letter 10 wide: the Hebrew
// word is shown as גבא.
var mixed = boxCanvas{boxes: []widget.RuneBox{
	{Left: 0, Right: 10}, {Left: 10, Right: 20}, {Left: 20, Right: 30}, {Left: 30, Right: 40},
	{Left: 60, Right: 70, RTL: true}, {Left: 50, Right: 60, RTL: true}, {Left: 40, Right: 50, RTL: true},
}, width: 70}

const mixedText = "abc אבג"

func TestBidiCaret(t *testing.T) {
	m := &Metrics{Canvas: mixed, FontSize: 14}
	for pos, want := range map[int]float32{
		0: 0,  // before a
		3: 30, // before the space
		4: 40, // after the space, where Latin text goes on
		5: 60, // between א and ב
		6: 50, // between ב and ג
		7: 40, // after ג, the end
	} {
		if got := m.CaretOffset(mixedText, pos); got != want {
			t.Errorf("caret %d at %v, want %v", pos, got, want)
		}
	}
	if w := m.TextWidth(mixedText); w != 70 {
		t.Errorf("width %v", w)
	}
	if m.IsRTL(mixedText) {
		t.Error("the paragraph is right to left")
	}
}

func TestBidiHitTest(t *testing.T) {
	m := &Metrics{Canvas: mixed, FontSize: 14}
	content := geometry.NewRect(0, 0, 200, 20)
	for x, want := range map[float32]int{
		-5: 0, // left of everything
		4:  0, // left half of a
		6:  1,
		33: 3,
		66: 4, // right half of א, which starts at its right
		62: 5, // left half of א
		43: 7, // left half of ג, the last letter
		75: 4, // right of the line, after the space before א
	} {
		if got := m.RuneIndexFromX(content, mixedText, x); got != want {
			t.Errorf("x %v hits %d, want %d", x, got, want)
		}
	}
}

func TestBidiSelectionRects(t *testing.T) {
	m := &Metrics{Canvas: mixed, FontSize: 14}
	content := geometry.NewRect(0, 0, 200, 20)
	rects := m.SelectionRects(content, mixedText, 2, 5, nil)
	if len(rects) != 2 || rects[0].Min.X != 20 || rects[0].Max.X != 40 || rects[1].Min.X != 60 || rects[1].Max.X != 70 {
		t.Errorf("selection of c, space and א is %v", rects)
	}
	if r := m.SelectionRect(content, mixedText, 2, 5); r.Min.X != 20 || r.Max.X != 70 {
		t.Errorf("SelectionRect %v", r)
	}
	rects = m.SelectionRects(content, mixedText, 3, 7, rects)
	if len(rects) != 1 || rects[0].Min.X != 30 || rects[0].Max.X != 70 {
		t.Errorf("selection of the space and the word is %v", rects)
	}
}

// A right-to-left paragraph with a Latin word: "אב cd", shown as "cd בא".
func TestBidiCaretRightToLeftParagraph(t *testing.T) {
	c := boxCanvas{boxes: []widget.RuneBox{
		{Left: 40, Right: 50, RTL: true}, {Left: 30, Right: 40, RTL: true}, {Left: 20, Right: 30, RTL: true},
		{Left: 0, Right: 10}, {Left: 10, Right: 20},
	}, width: 50, rtl: true}
	m := &Metrics{Canvas: c, FontSize: 14}
	const s = "אב cd"
	for pos, want := range map[int]float32{0: 50, 1: 40, 2: 30, 3: 20, 4: 10, 5: 20} {
		if got := m.CaretOffset(s, pos); got != want {
			t.Errorf("caret %d at %v, want %v", pos, got, want)
		}
	}
	if !m.IsRTL(s) {
		t.Error("the paragraph is left to right")
	}
}
