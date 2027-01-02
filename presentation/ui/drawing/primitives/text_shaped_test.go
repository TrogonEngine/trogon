package primitives_test

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// fakeShaper lays text out as a host's text module would: letters are half
// the size wide, or 0.8 of it in the family "Wide", and lines 1.25 of it high.
// It keeps what it laid out.
type fakeShaper struct {
	last    widget.ParagraphOptions
	calls   int
	renders int
	at      [2]float64 // of the last render
	kept    map[fakeKey]*fakeParagraph
}

type fakeKey struct {
	text string
	o    widget.ParagraphOptions
}

type fakeParagraph struct {
	sh        *fakeShaper
	lines     []string
	w, h      float64
	truncated bool
}

func (p *fakeParagraph) Size() (float64, float64) { return p.w, p.h }
func (p *fakeParagraph) Truncated() bool          { return p.truncated }
func (p *fakeParagraph) Lines() int               { return len(p.lines) }

func (p *fakeParagraph) Render(w, h int, x, y float64, c color.Color) *image.RGBA {
	p.sh.renders++
	p.sh.at = [2]float64{x, y}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if pt := image.Pt(int(x), int(y)); pt.In(img.Rect) {
		img.Set(pt.X, pt.Y, c)
	}
	return img
}

func (s *fakeShaper) Paragraph(text string, o widget.ParagraphOptions) widget.TextParagraph {
	s.last, s.calls = o, s.calls+1
	k := fakeKey{text, o}
	if p, ok := s.kept[k]; ok {
		return p
	}
	letter := o.Size / 2
	if o.Family == "Wide" {
		letter = o.Size * .8
	}
	width := func(l string) float64 { return float64(len([]rune(l))) * letter }
	p := &fakeParagraph{sh: s}
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			switch {
			case line == "":
				line = word
			case o.MaxWidth > 0 && width(line+" "+word) > o.MaxWidth:
				p.lines, line = append(p.lines, line), word
			default:
				line += " " + word
			}
		}
		p.lines = append(p.lines, line)
	}
	if o.MaxLines > 0 && len(p.lines) > o.MaxLines {
		p.lines, p.truncated = p.lines[:o.MaxLines], true
		p.lines[o.MaxLines-1] += o.Ellipsis
	}
	for _, l := range p.lines {
		p.w = max(p.w, width(l))
	}
	lh := o.Size * 1.25
	if o.LineHeight > 0 {
		lh = o.LineHeight * o.Size
	}
	p.h = float64(len(p.lines)) * lh
	if s.kept == nil {
		s.kept = map[fakeKey]*fakeParagraph{}
	}
	s.kept[k] = p
	return p
}

// Wrapped text takes the size of the paragraph the shaper laid out, and is
// painted as one picture of its bounds.
func TestTextShaperLayoutAndDraw(t *testing.T) {
	sh := &fakeShaper{}
	tw := primitives.Text("one two three four five six").FontSize(10).Shaper(sh)
	ctx, canvas := widget.NewContext(), &uitest.MockCanvas{}
	size := tw.Layout(ctx, geometry.Loose(geometry.Sz(50, 1000)))
	// 5 px letters: "one two" (35), "three four" (50), "five six" (40).
	if size != geometry.Sz(50, 3*12.5+.5) {
		t.Errorf("size %v, want 3 lines 50 wide", size)
	}
	if sh.last.MaxWidth != 50 || sh.last.Size != 10 || sh.last.Weight != 0 || sh.last.Direction != widget.LeftToRight {
		t.Errorf("options %+v", sh.last)
	}
	tw.SetBounds(geometry.NewRect(10, 20, 50, 40))
	tw.Draw(ctx, canvas)
	if len(canvas.Texts) != 0 || len(canvas.Images) != 1 {
		t.Fatalf("painted %d texts and %d pictures, want one picture", len(canvas.Texts), len(canvas.Images))
	}
	if img := canvas.Images[0]; img.At != geometry.Pt(10, 20) || img.Image.Bounds() != image.Rect(0, 0, 50, 40) {
		t.Errorf("picture %v at %v, want the bounds", img.Image.Bounds(), img.At)
	}
	// Nothing changed: the same picture, not painted again.
	tw.Layout(ctx, geometry.Loose(geometry.Sz(50, 1000)))
	tw.SetBounds(geometry.NewRect(10, 20, 50, 40))
	tw.Draw(ctx, canvas)
	if sh.renders != 1 || canvas.Images[1].Image != canvas.Images[0].Image {
		t.Errorf("%d renders for an unchanged text", sh.renders)
	}
	tw.Color(widget.ColorWhite)
	tw.Draw(ctx, canvas)
	if sh.renders != 2 {
		t.Error("a new color was not painted")
	}
}

func TestTextShaperOptions(t *testing.T) {
	for _, tc := range []struct {
		name string
		text *primitives.TextWidget
		want widget.ParagraphOptions
	}{
		{"face", primitives.Text("Ahoy").FontSize(20).FontFamily("Harbor").Weight(300).Italic().LineHeight(1.5).Align(widget.TextAlignCenter),
			widget.ParagraphOptions{Family: "Harbor", Weight: 300, Italic: true, Size: 20, MaxWidth: 100, LineHeight: 1.5, Align: widget.TextAlignCenter, Direction: widget.LeftToRight}},
		{"bold", primitives.Text("Ahoy").Bold(), widget.ParagraphOptions{Weight: 700, Size: 14, MaxWidth: 100, Direction: widget.LeftToRight}},
		{"bold weight", primitives.Text("Ahoy").Weight(700), widget.ParagraphOptions{Weight: 700, Size: 14, MaxWidth: 100, Direction: widget.LeftToRight}},
		{"regular weight", primitives.Text("Ahoy").Bold().Weight(400), widget.ParagraphOptions{Size: 14, MaxWidth: 100, Direction: widget.LeftToRight}},
		{"lines", primitives.Text("Ahoy").MaxLines(2).Ellipsis(), widget.ParagraphOptions{Size: 14, MaxWidth: 100, MaxLines: 2, Ellipsis: "…", Direction: widget.LeftToRight}},
		{"one line", primitives.Text("Ahoy").MaxLines(1), widget.ParagraphOptions{Size: 14, MaxLines: 1, Direction: widget.LeftToRight}},
		{"one line with dots", primitives.Text("Ahoy").MaxLines(1).Ellipsis(), widget.ParagraphOptions{Size: 14, MaxWidth: 100, MaxLines: 1, Ellipsis: "…", Direction: widget.LeftToRight}},
		{"no wrap", primitives.Text("Ahoy").Wrap(false), widget.ParagraphOptions{Size: 14, Direction: widget.LeftToRight}},
		{"no wrap with dots", primitives.Text("Ahoy").Wrap(false).Ellipsis(), widget.ParagraphOptions{Size: 14, MaxWidth: 100, MaxLines: 1, Ellipsis: "…", Direction: widget.LeftToRight}},
		{"lines without wrap", primitives.Text("A\nB").Wrap(false).Ellipsis(), widget.ParagraphOptions{Size: 14, Ellipsis: "…", Direction: widget.LeftToRight}},
		{"right to left", primitives.Text("שלום"), widget.ParagraphOptions{Size: 14, MaxWidth: 100, Direction: widget.RightToLeft}},
	} {
		sh := &fakeShaper{}
		tc.text.Shaper(sh).Layout(widget.NewContext(), geometry.Loose(geometry.Sz(100, 1000)))
		if sh.last != tc.want {
			t.Errorf("%s: options\n%+v, want\n%+v", tc.name, sh.last, tc.want)
		}
	}
}

// A bounded height keeps the lines that fit, and the text says it was cut.
func TestTextShaperHeightAndCut(t *testing.T) {
	sh := &fakeShaper{}
	tw := primitives.Text("one two three four five six").FontSize(10).Shaper(sh)
	ctx := widget.NewContext()
	if size := tw.Layout(ctx, geometry.Loose(geometry.Sz(50, 26))); size.Height != 25 || sh.last.MaxLines != 2 {
		t.Errorf("size %v with %d lines, want the 2 that fit", size, sh.last.MaxLines)
	}
	if len(tw.LayoutProblems()) != 1 {
		t.Error("the cut text is not a problem")
	}
	tw.Ellipsis()
	tw.Layout(ctx, geometry.Loose(geometry.Sz(50, 26)))
	if len(tw.LayoutProblems()) != 0 {
		t.Error("text that ends in dots is a problem")
	}
	// A line that does not wrap and is wider than the widget is cut too.
	tw = primitives.Text("one two three").FontSize(10).Wrap(false).Shaper(sh)
	if size := tw.Layout(ctx, geometry.Loose(geometry.Sz(30, 100))); size.Width != 30 || len(tw.LayoutProblems()) != 1 {
		t.Errorf("size %v, problems %v", size, tw.LayoutProblems())
	}
}

// A line that does not wrap is placed in the bounds by its alignment.
func TestTextShaperAlignsUnwrappedLines(t *testing.T) {
	for _, tc := range []struct {
		align widget.TextAlign
		text  string
		x     int
	}{
		{widget.TextAlignLeft, "ab", 0}, {widget.TextAlignCenter, "ab", 40}, {widget.TextAlignRight, "ab", 80},
		{widget.TextAlignStart, "ab", 0}, {widget.TextAlignStart, "אב", 80}, {widget.TextAlignEnd, "ab", 80},
	} {
		sh := &fakeShaper{}
		tw := primitives.Text(tc.text).FontSize(20).Wrap(false).Align(tc.align).Shaper(sh)
		ctx, canvas := widget.NewContext(), &uitest.MockCanvas{}
		tw.Layout(ctx, geometry.Tight(geometry.Sz(100, 25)))
		tw.Draw(ctx, canvas)
		img := canvas.Images[0].Image.(*image.RGBA)
		if img.RGBAAt(tc.x, 0).A == 0 {
			t.Errorf("align %d %q: not drawn from x %d", tc.align, tc.text, tc.x)
		}
	}
}

// A text laid out in more room than its bounds keep is painted as it was laid
// out, moved to the edge it is aligned to; one that does not fit its bounds is
// laid out again for them.
func TestTextShaperDrawsInItsBounds(t *testing.T) {
	for _, tc := range []struct {
		align widget.TextAlign
		x     float64
	}{{widget.TextAlignLeft, 0}, {widget.TextAlignCenter, -125}, {widget.TextAlignRight, -250}, {widget.TextAlignEnd, -250}} {
		sh := &fakeShaper{}
		tw := primitives.Text("ab cd").FontSize(20).Align(tc.align).Shaper(sh)
		ctx := widget.NewContext()
		if size := tw.Layout(ctx, geometry.Loose(geometry.Sz(300, 100))); size != geometry.Sz(50, 25) {
			t.Fatalf("size %v", size)
		}
		tw.Draw(ctx, &uitest.MockCanvas{})
		if len(sh.kept) != 1 || sh.at != [2]float64{tc.x, 0} {
			t.Errorf("align %d: %d layouts, painted at %v, want x %g", tc.align, len(sh.kept), sh.at, tc.x)
		}
	}
	sh := &fakeShaper{}
	tw := primitives.Text("ab cd").FontSize(20).Shaper(sh)
	ctx := widget.NewContext()
	tw.Layout(ctx, geometry.Loose(geometry.Sz(300, 100)))
	tw.SetBounds(geometry.NewRect(0, 0, 30, 50))
	tw.Draw(ctx, &uitest.MockCanvas{})
	if sh.last.MaxWidth != 30 || sh.kept[fakeKey{"ab cd", sh.last}].Lines() != 2 {
		t.Errorf("narrow bounds: laid out %+v", sh.last)
	}
}

// The font family decides the layout: a wider one wraps sooner.
func TestTextShaperFamilySwitch(t *testing.T) {
	sh := &fakeShaper{}
	tw := primitives.Text("one two three").FontSize(10).Shaper(sh)
	ctx := widget.NewContext()
	c := geometry.Loose(geometry.Sz(70, 1000))
	if size := tw.Layout(ctx, c); size.Height != 13 {
		t.Fatalf("plain: %v, want one line", size)
	}
	tw.FontFamily("Wide")
	if tw.IsLayoutCacheValid() {
		t.Error("a new family does not lay the text out again")
	}
	if size := tw.Layout(ctx, c); size.Height != 25 || sh.last.Family != "Wide" {
		t.Errorf("wide: %v in %q, want two lines", size, sh.last.Family)
	}
}

// A text that gets smaller to fit asks the shaper for the smaller sizes.
func TestTextShaperMinFontSize(t *testing.T) {
	sh := &fakeShaper{}
	tw := primitives.Text("lighthouse").FontSize(20).MinFontSize(8).MaxLines(1).Shaper(sh)
	tw.Layout(widget.NewContext(), geometry.Loose(geometry.Sz(60, 100)))
	// Ten letters of size/2 fit 60 at 12.
	if got := tw.FittedFontSize(); got != 12 {
		t.Errorf("fitted size %v, want 12", got)
	}
}

// Effects are made for the canvas's text, so a text with effects keeps it, and
// so does a text whose shaper is taken away.
func TestTextShaperLeavesEffectsAndNil(t *testing.T) {
	sh := &fakeShaper{}
	ctx := widget.NewContext()
	tw := primitives.Text("glow").Shaper(sh).Effects(textfx.Shadow{Y: 2})
	tw.Layout(ctx, geometry.Loose(geometry.Sz(100, 100)))
	if sh.calls != 0 {
		t.Error("a text with effects went to the shaper")
	}
	tw = primitives.Text("plain").Shaper(sh)
	canvas := &uitest.MockCanvas{}
	tw.Layout(ctx, geometry.Loose(geometry.Sz(100, 100)))
	tw.Shaper(nil).Draw(ctx, canvas)
	if len(canvas.Texts) != 1 || len(canvas.Images) != 0 {
		t.Errorf("without a shaper: %d texts, %d pictures", len(canvas.Texts), len(canvas.Images))
	}
}

// uncomparable is a paragraph whose type cannot be compared.
type uncomparable struct {
	*fakeParagraph
	_ []int
}

type uncomparableShaper struct{ fakeShaper }

func (s *uncomparableShaper) Paragraph(text string, o widget.ParagraphOptions) widget.TextParagraph {
	return uncomparable{fakeParagraph: s.fakeShaper.Paragraph(text, o).(*fakeParagraph)}
}

// A paragraph that cannot be compared is painted every time, not a panic.
func TestTextShaperUncomparableParagraph(t *testing.T) {
	sh := &uncomparableShaper{}
	tw := primitives.Text("ink").Shaper(sh)
	ctx, canvas := widget.NewContext(), &uitest.MockCanvas{}
	tw.Layout(ctx, geometry.Loose(geometry.Sz(100, 100)))
	tw.Draw(ctx, canvas)
	tw.Draw(ctx, canvas)
	if sh.renders != 2 {
		t.Errorf("%d renders, want 2", sh.renders)
	}
}

// An unchanged text costs no allocation per frame.
func TestTextShaperFrameAllocatesNothing(t *testing.T) {
	sh := &fakeShaper{}
	tw := primitives.Text(paragraph).FontSize(16).Shaper(sh)
	ctx, canvas := widget.NewContext(), &quietCanvas{}
	c := geometry.Loose(geometry.Sz(150, 1000))
	frame := func() {
		tw.Layout(ctx, c)
		tw.Draw(ctx, canvas)
	}
	frame()
	if n := testing.AllocsPerRun(100, frame); n != 0 {
		t.Errorf("%v allocations per frame", n)
	}
}
