package render

import (
	"testing"

	"github.com/trogonengine/canvas/scene"
	"github.com/trogonengine/canvas/text"
	"github.com/trogonengine/trogon/presentation/text/fonts"
	"github.com/trogonengine/trogon/presentation/ui/theme/font"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

var measureSamples = []string{
	"Save", "AV Wave To Ty", "Hello, GoGPU!", "WWWW", "iiii",
	"Größe", "日本語", "السلام عليكم", "12 كتب 34", "fi ffl", "a\tb",
}

// Width must hold the text whichever canvas paints it, and not by much more:
// the old per-rune estimates were off by up to 85%.
func TestTextMeasurerHoldsWhatEitherCanvasPaints(t *testing.T) {
	direct := newTestCanvas(400, 60)
	recorded := NewSceneCanvas(scene.NewScene(), 400, 60)
	for _, style := range []widget.TextStyle{
		{FontSize: 12},
		{FontSize: 14},
		{FontSize: 14, Bold: true},
		{FontSize: 24, Italic: true},
		{FontSize: 14, FontFamily: "Inter"},
	} {
		m := NewTextMeasurer(nil, style)
		for _, s := range measureSamples {
			w := m.Width(s)
			a, b := direct.MeasureStyledText(s, style), recorded.MeasureStyledText(s, style)
			if !style.Italic && style.FontFamily == "" {
				a, b = direct.MeasureText(s, style.FontSize, style.Bold), recorded.MeasureText(s, style.FontSize, style.Bold)
			}
			if w < a || w < b {
				t.Errorf("%+v Width(%q) = %v, painted %v and %v", style, s, w, a, b)
			}
			if w > max(a, b)+0.01 {
				t.Errorf("%+v Width(%q) = %v, widest paint is only %v", style, s, w, max(a, b))
			}
		}
	}
}

// The recorded scene holds the shaped run, so the width used to align it must
// be that run's advance, which is also where the last caret stop sits.
func TestSceneCanvasMeasuresTheRecordedRun(t *testing.T) {
	c := NewSceneCanvas(scene.NewScene(), 400, 60)
	for _, s := range measureSamples {
		offsets := c.CaretOffsets(s, 14, false)
		want := offsets[len(offsets)-1]
		if got := c.MeasureText(s, 14, false); got-want > 0.01 || want-got > 0.01 {
			t.Errorf("MeasureText(%q) = %v, recorded run ends at %v", s, got, want)
		}
		if got := c.MeasureStyledText(s, widget.TextStyle{FontSize: 14}); got-want > 0.01 || want-got > 0.01 {
			t.Errorf("MeasureStyledText(%q) = %v, recorded run ends at %v", s, got, want)
		}
	}
}

// An Arabic shaper joins letters into fewer, narrower glyphs than the runes'
// own advances add up to. text.Measure would not notice (gogpu/gg#577).
func TestTextMeasurerUsesTheInstalledShaper(t *testing.T) {
	m := NewTextMeasurer(nil, widget.TextStyle{FontSize: 40})
	const s = "السلام عليكم"
	unshaped := m.Width(s)

	old := text.GetShaper()
	t.Cleanup(func() { text.SetShaper(old) })
	text.SetShaper(visualShaper{
		{GID: 1, Cluster: 7, XAdvance: 90},
		{GID: 2, Cluster: 0, XAdvance: 123},
	})
	if got := m.Width(s); got != 213 {
		t.Errorf("Width = %v, want the shaped advance 213 (unshaped %v)", got, unshaped)
	}
}

func TestTextMeasurerLineHeight(t *testing.T) {
	for _, tt := range []struct{ size, want float32 }{{14, 17}, {24, 29}, {40, 48}} {
		m := NewTextMeasurer(nil, widget.TextStyle{FontSize: tt.size})
		if got := m.LineHeight(); got != tt.want {
			t.Errorf("LineHeight at %v = %v, want %v", tt.size, got, tt.want)
		}
		metrics := m.face.Metrics()
		if natural := metrics.Ascent + metrics.Descent + metrics.LineGap; float64(tt.want)-natural > 0.5 || natural-float64(tt.want) > 0.5 {
			t.Errorf("LineHeight at %v = %v, font asks for %v", tt.size, tt.want, natural)
		}
	}
}

func TestTextMeasurerRegisteredFamily(t *testing.T) {
	if err := GlobalFontRegistry().Register("MeasureBold", font.Regular, font.Normal, fonts.InterBold); err != nil {
		t.Fatal(err)
	}
	got := NewTextMeasurer(nil, widget.TextStyle{FontFamily: "MeasureBold", FontSize: 14}).Width("Wave")
	if want := TextWidth(nil, "Wave", 14, true); got != want {
		t.Errorf("registered family Width = %v, want its own font's %v", got, want)
	}
}

func TestTextMeasurerWithoutAFace(t *testing.T) {
	m := TextMeasurer{textFaces{size: 10}}
	if got := m.Width("café"); got != 20 {
		t.Errorf("Width = %v, want 20", got)
	}
	if got := m.LineHeight(); got != 12 {
		t.Errorf("LineHeight = %v, want 12", got)
	}
	if got := m.Width(""); got != 0 {
		t.Errorf("Width of empty text = %v, want 0", got)
	}
}

// Widths are kept, but a font registered later is measured with: the family
// was resolved to Inter before, and is its own font now.
func TestTextMeasurerKeepsWidthsUntilAFontIsRegistered(t *testing.T) {
	style := widget.TextStyle{FontFamily: "MeasureLater", FontSize: 14}
	m := NewTextMeasurer(nil, style)
	before := m.Width("Wave")
	if allocs := testing.AllocsPerRun(10, func() { m.Width("Wave") }); allocs > 0 {
		t.Errorf("measuring a kept width allocates %v times", allocs)
	}
	if err := GlobalFontRegistry().Register("MeasureLater", font.Regular, font.Normal, fonts.InterBold); err != nil {
		t.Fatal(err)
	}
	after := NewTextMeasurer(nil, style).Width("Wave")
	if want := TextWidth(nil, "Wave", 14, true); after != want || after == before {
		t.Errorf("Width = %v before and %v after the font, want %v", before, after, want)
	}
}
