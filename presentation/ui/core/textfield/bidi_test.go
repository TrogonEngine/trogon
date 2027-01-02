package textfield_test

import (
	"math"
	"testing"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/trogon/presentation/text/fonts"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/fonttest"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/theme/font"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// capturePainter paints as the default painter and keeps the last state.
type capturePainter struct {
	textfield.DefaultPainter
	state textfield.PaintState
}

func (p *capturePainter) PaintTextField(canvas widget.Canvas, st *textfield.PaintState) {
	p.state = *st
	p.state.SelectionRects = append([]geometry.Rect(nil), st.SelectionRects...)
	p.DefaultPainter.PaintTextField(canvas, st)
}

// scriptCanvas returns a canvas whose fonts cover Hebrew and Arabic: Inter
// Bold's Latin letters stand in for theirs.
func scriptCanvas(t *testing.T) *render.Canvas {
	t.Helper()
	registry := render.GlobalFontRegistry()
	for family, chars := range map[string]map[rune]rune{"TestHebrew": fonttest.Hebrew, "TestArabic": fonttest.Arabic} {
		if err := registry.Register(family, font.Regular, font.Normal, fonttest.With(t, fonts.InterBold, chars)); err != nil {
			t.Fatal(err)
		}
	}
	c := render.NewCanvas(gg.NewContext(320, 60), 320, 60)
	c.SetTextFonts(widget.TextFonts{Fallback: []string{"TestHebrew", "TestArabic"}})
	return c
}

// scriptField returns a focused field with text and the painter that keeps
// what it painted.
func scriptField(text string, opts ...textfield.Option) (*textfield.Widget, *capturePainter, widget.Context) {
	p := &capturePainter{}
	tf, ctx := focusedField(append([]textfield.Option{textfield.InitialValue(text), textfield.PainterOpt(p)}, opts...)...)
	return tf, p, ctx
}

// selectRange selects from rune from to rune to of a left-to-right field with
// the keyboard.
func selectRange(tf *textfield.Widget, ctx widget.Context, from, to int) {
	pressKey(tf, ctx, event.KeyHome, event.ModNone)
	for range from {
		pressKey(tf, ctx, event.KeyRight, event.ModNone)
	}
	for range to - from {
		pressKey(tf, ctx, event.KeyRight, event.ModShift)
	}
}

func near(a, b float32) bool { return a-b < 0.5 && b-a < 0.5 }

// A Hebrew or Arabic field shows its text from the right edge, and the caret
// after the last letter is at the text's left end.
func TestRightToLeftFieldStartsAtTheRight(t *testing.T) {
	canvas := scriptCanvas(t)
	for _, text := range []string{"שלום", "سلام"} {
		tf, p, ctx := scriptField(text)
		tf.Draw(ctx, canvas)
		st := p.state
		if !near(st.TextRect.Max.X, st.ContentRect.Max.X) || st.TextRect.Min.X <= st.ContentRect.Min.X+50 {
			t.Errorf("%q: text in %v, content %v", text, st.TextRect, st.ContentRect)
		}
		if !near(st.CursorRect.Min.X, st.TextRect.Min.X) {
			t.Errorf("%q: caret at the end is at %v, text starts at %v", text, st.CursorRect.Min.X, st.TextRect.Min.X)
		}
		pressKey(tf, ctx, event.KeyHome, event.ModNone)
		tf.Draw(ctx, canvas)
		if x := p.state.CursorRect.Min.X; !near(x, st.ContentRect.Max.X) && !near(x+p.state.CursorRect.Width(), st.ContentRect.Max.X) {
			t.Errorf("%q: caret at the start is at %v, want the right edge %v", text, x, st.ContentRect.Max.X)
		}
	}
}

// Typing Hebrew and Arabic adds letters in the order they are written, and
// each new letter shows left of the one before, where the caret goes.
func TestTypeRightToLeft(t *testing.T) {
	canvas := scriptCanvas(t)
	for _, word := range []string{"שלום", "سلام"} {
		tf, p, ctx := scriptField("")
		var last float32
		for i, r := range word {
			typeRune(tf, ctx, r)
			tf.Draw(ctx, canvas)
			x := p.state.CursorRect.Min.X
			if i > 0 && x >= last {
				t.Errorf("%q: after letter %d the caret is at %v, before at %v", word, i, x, last)
			}
			last = x
		}
		if tf.Text() != word {
			t.Errorf("text %q, want %q", tf.Text(), word)
		}
		pressKey(tf, ctx, event.KeyBackspace, event.ModNone)
		if want := string([]rune(word)[:3]); tf.Text() != want {
			t.Errorf("after backspace %q, want %q", tf.Text(), want)
		}
	}
}

// In a right-to-left paragraph the left arrow key moves on through the text,
// which is to the left on the screen.
func TestArrowKeysFollowTheParagraph(t *testing.T) {
	canvas := scriptCanvas(t)
	tf, p, ctx := scriptField("שלום")
	pressKey(tf, ctx, event.KeyHome, event.ModNone)
	tf.Draw(ctx, canvas)
	start := p.state.CursorRect.Min.X
	pressKey(tf, ctx, event.KeyLeft, event.ModNone)
	tf.Draw(ctx, canvas)
	if pos := tf.CursorPosition(); pos != 1 {
		t.Errorf("left arrow moved the caret to %d, want 1", pos)
	}
	if x := p.state.CursorRect.Min.X; x >= start {
		t.Errorf("left arrow moved the caret from %v to %v", start, x)
	}
	pressKey(tf, ctx, event.KeyRight, event.ModNone)
	if pos := tf.CursorPosition(); pos != 0 {
		t.Errorf("right arrow moved the caret to %d, want 0", pos)
	}

	// A Latin paragraph keeps the usual keys.
	tf, _, ctx = scriptField("abc שלום")
	pressKey(tf, ctx, event.KeyHome, event.ModNone)
	pressKey(tf, ctx, event.KeyRight, event.ModNone)
	if pos := tf.CursorPosition(); pos != 1 {
		t.Errorf("right arrow in a Latin paragraph moved the caret to %d, want 1", pos)
	}
}

// A selection across the edge of a Hebrew word in Latin text is two
// rectangles: "c " at the left of the word, and its first letter at its
// right end.
func TestSelectionAcrossDirections(t *testing.T) {
	canvas := scriptCanvas(t)
	tf, p, ctx := scriptField("abc שלום def")
	selectRange(tf, ctx, 2, 5) // "c ש"
	tf.Draw(ctx, canvas)
	rects := p.state.SelectionRects
	if len(rects) != 2 {
		t.Fatalf("selection rects %v, want 2", rects)
	}
	boxes, _, _ := canvas.RuneBoxes("abc שלום def", widget.TextStyle{FontSize: p.state.FontSize})
	base := float32(math.Round(float64(p.state.TextRect.Min.X)))
	if !near(rects[0].Min.X, base+boxes[2].Left) || !near(rects[0].Max.X, base+boxes[3].Right) {
		t.Errorf("first rect %v, want c and the space at %v", rects[0], boxes[2:4])
	}
	// ש is the rightmost letter of the word, before the space after it.
	if !near(rects[1].Min.X, base+boxes[4].Left) || !near(rects[1].Max.X, base+boxes[8].Left) {
		t.Errorf("second rect %v, want ש at %v", rects[1], boxes[4])
	}
	if u := p.state.SelectionRect; !near(u.Min.X, rects[0].Min.X) || !near(u.Max.X, rects[1].Max.X) {
		t.Errorf("SelectionRect %v does not hold %v", u, rects)
	}

	// A selection inside one run is one rectangle.
	selectRange(tf, ctx, 4, 6)
	tf.Draw(ctx, canvas)
	if len(p.state.SelectionRects) != 1 {
		t.Errorf("selection rects %v, want 1", p.state.SelectionRects)
	}
}

// A field set to right to left lays out Latin text from the right as well.
func TestFieldDirectionOption(t *testing.T) {
	canvas := scriptCanvas(t)
	tf, p, ctx := scriptField("abc", textfield.DirectionOpt(widget.RightToLeft))
	tf.Draw(ctx, canvas)
	if st := p.state; !near(st.TextRect.Max.X, st.ContentRect.Max.X) || st.Direction != widget.RightToLeft {
		t.Errorf("text in %v, content %v, direction %v", st.TextRect, st.ContentRect, st.Direction)
	}
}
