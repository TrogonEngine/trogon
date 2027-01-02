package screen

import (
	"image"
	"image/color"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// lineShaper lays text out in lines of 10 letters, each half the size wide.
type lineShaper struct{ last widget.ParagraphOptions }

type shapedLines struct{ n, size float64 }

func (l shapedLines) Size() (float64, float64) { return 5 * l.size, l.n * l.size }
func (l shapedLines) Truncated() bool          { return false }
func (l shapedLines) Lines() int               { return int(l.n) }
func (l shapedLines) Render(w, h int, _, _ float64, _ color.Color) *image.RGBA {
	return image.NewRGBA(image.Rect(0, 0, w, h))
}

func (s *lineShaper) Paragraph(text string, o widget.ParagraphOptions) widget.TextParagraph {
	s.last = o
	return shapedLines{float64((len(text) + 9) / 10), o.Size}
}

func TestTextFontProperties(t *testing.T) {
	sh := &lineShaper{}
	v := load(t, Options{Shaper: sh}, "a.screen", `Column {
    Text { id: title; text: "The lighthouse at dawn"; font: "Harbor"; weight: 300; italic: true; size: 20; maxLines: 3; ellipsis: true }
    Text { id: one; text: "x"; wrap: false }
    Text { id: plain; text: "x" }
}`)
	title := v.Widget("title").(*primitives.TextWidget)
	s := title.Style()
	if s.FontFamily != "Harbor" || s.Weight != 300 || !s.Italic || s.MaxLines != 3 || s.Overflow != primitives.TextOverflowEllipsis || s.NoWrap {
		t.Errorf("title style %+v", s)
	}
	if !v.Widget("one").(*primitives.TextWidget).Style().NoWrap || v.Widget("plain").(*primitives.TextWidget).Style().NoWrap {
		t.Error("wrap: false is not NoWrap, or the default is")
	}
	// The screen's shaper lays the texts out: 22 letters are 3 lines of 20.
	size := widget.LayoutChild(title, widget.NewContext(), geometry.Loose(geometry.Sz(400, 400)))
	if size != geometry.Sz(100, 60) {
		t.Errorf("title is %v, want the paragraph's 100 × 60", size)
	}
	if o := sh.last; o.Family != "Harbor" || o.Weight != 300 || !o.Italic || o.MaxWidth != 400 || o.MaxLines != 3 || o.Ellipsis == "" {
		t.Errorf("shaper options %+v", o)
	}
}
