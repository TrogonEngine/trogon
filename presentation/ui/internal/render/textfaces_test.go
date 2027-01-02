package render

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/canvas/scene"
	"github.com/trogonengine/canvas/text"
	"github.com/trogonengine/trogon/presentation/text/fonts"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/theme/font"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func register(t testing.TB, family string, weight font.Weight, style font.Style, data []byte) {
	t.Helper()
	if err := GlobalFontRegistry().Register(family, weight, style, data); err != nil {
		t.Fatal(err)
	}
}

// registerFallbacks registers the families the fallback tests use. Their
// glyphs are Inter Bold's, so none is mistaken for one of the default font.
func registerFallbacks(t testing.TB) {
	t.Helper()
	register(t, "TestHebrew", font.Regular, font.Normal, FontWith(t, fonts.InterBold, HebrewChars))
	register(t, "TestKana", font.Regular, font.Normal, FontWith(t, fonts.InterBold, map[rune]rune{
		'あ': 'M', 'い': 'N', 'う': 'K', ' ': ' ', '1': '1', 'ש': 'Z',
	}))
	register(t, "TestMark", font.Regular, font.Normal, FontWith(t, fonts.InterBold, map[rune]rune{'x': 'x', 'ཱ': '.'}))
}

var testFonts = widget.TextFonts{Fallback: []string{"TestNotRegistered", "TestHebrew", "TestKana", "TestMark"}}

// describeRuns names the family of each run, "" for the default font.
func describeRuns(f textFaces, s string) []string {
	registry := GlobalFontRegistry()
	runs := f.runs(s)
	out := make([]string, 0, len(runs))
	for _, run := range runs {
		name := ""
		for _, family := range f.fallback {
			if registry.HasFamily(family) && run.face.Source() == registry.Resolve(family, f.weight, f.slant) {
				name = strings.TrimPrefix(family, "Test")
				break
			}
		}
		out = append(out, fmt.Sprintf("%s:%s", name, run.text))
	}
	return out
}

func TestRunsPickAFaceForEveryCluster(t *testing.T) {
	registerFallbacks(t)
	for _, tt := range []struct {
		name, s string
		fonts   widget.TextFonts
		want    []string
	}{
		{"own family has it all", "Save 12", testFonts, []string{":Save 12"}},
		{"no fallback", "Save שלום", widget.TextFonts{}, []string{":Save שלום"}},
		{"fallback not registered", "Save שלום", widget.TextFonts{Fallback: []string{"TestNotRegistered"}}, []string{":Save שלום"}},
		{"after own family", "Save שלום", testFonts, []string{":Save ", "Hebrew:שלום"}},
		{"two fallbacks", "שלום あい", testFonts, []string{"Hebrew:שלום", ": ", "Kana:あい"}},
		{"list order", "ש", widget.TextFonts{Fallback: []string{"TestKana", "TestHebrew"}}, []string{"Kana:ש"}},
		{"space within a phrase", "あ い", testFonts, []string{"Kana:あ い"}},
		{"digit between left-to-right words", "あ1い", testFonts, []string{"Kana:あ", ":1", "Kana:い"}},
		{"digits between right-to-left words", "שלום, 12 עולם", testFonts, []string{"Hebrew:שלום, 12 עולם"}},
		{"neutral the fallback lacks", "שלום! עולם", testFonts, []string{"Hebrew:שלום", ":! ", "Hebrew:עולם"}},
		{"trailing neutrals", "שלום 12", testFonts, []string{"Hebrew:שלום", ": 12"}},
		{"mark stays with its base", "לָa", testFonts, []string{"Hebrew:לָ", ":a"}},
		{"cluster needs one face for all", "xཱ", testFonts, []string{"Mark:xཱ"}},
		{"base decides if no face has the cluster", "שཱ", testFonts, []string{"Hebrew:שཱ"}},
		{"direction marks need no glyph", "\u200fשלום\u200f", testFonts, []string{":\u200f", "Hebrew:שלום\u200f"}},
		{"joiner before its base", "a\u200dש", testFonts, []string{":a\u200dש"}},
		{"embedded font by name", "aש", widget.TextFonts{Family: "TestHebrew", Fallback: []string{"Inter"}}, []string{"Inter:a", ":ש"}},
		{"embedded font not implied", "aש", widget.TextFonts{Family: "TestHebrew", Fallback: []string{"TestKana"}}, []string{":aש"}},
		{"missing everywhere", "aᚠb", testFonts, []string{":aᚠb"}},
		{"missing everywhere, mixed", "ᚠש", testFonts, []string{":ᚠ", "Hebrew:ש"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := describeRuns(resolveTextFaces(widget.TextStyle{FontSize: 14}, tt.fonts), tt.s)
			if !slices.Equal(got, tt.want) {
				t.Errorf("runs(%q) = %q, want %q", tt.s, got, tt.want)
			}
		})
	}
}

func TestNeedsGlyph(t *testing.T) {
	for r, want := range map[rune]bool{
		'a': true, ' ': true, 'ÿ': true, 'א': true, '؀': true, // Arabic number sign
		'\t': false, '\n': false, '­': false, '‍': false, '‏': false, '️': false,
	} {
		if got := needsGlyph(r); got != want {
			t.Errorf("needsGlyph(%U) = %v, want %v", r, got, want)
		}
	}
}

func TestIsRightToLeft(t *testing.T) {
	for r, want := range map[rune]bool{'a': false, 'あ': false, 'ש': true, 'ع': true, 'ﷺ': true, 'ﻻ': true, '𐤀': true, '𞤀': true} {
		if got := isRightToLeft(r); got != want {
			t.Errorf("isRightToLeft(%q) = %v, want %v", r, got, want)
		}
	}
}

// textCanvas is what Canvas and SceneCanvas have in common.
type textCanvas interface {
	widget.Canvas
	widget.StyledTextDrawer
	widget.TextCaretPositioner
	widget.TextFontSetter
}

// paint draws on a canvas of the given kind and returns the pixels.
func paint(recorded bool, draw func(textCanvas)) *image.RGBA {
	direct := newTestCanvas(300, 60)
	direct.Clear(widget.ColorWhite)
	if recorded {
		sc := scene.NewScene()
		draw(NewSceneCanvas(sc, 300, 60))
		direct.ReplayScene(sc)
	} else {
		draw(direct)
	}
	return ToRGBA(direct.Context().Image())
}

// inkColumns returns the leftmost column with ink and the one after the last.
func inkColumns(img *image.RGBA) (left, right int) {
	left, right = -1, 0
	for x := range img.Bounds().Dx() {
		for y := range img.Bounds().Dy() {
			if img.RGBAAt(x, y).R < 200 {
				if left < 0 {
					left = x
				}
				right = x + 1
				break
			}
		}
	}
	return left, right
}

func eachCanvas(t *testing.T, test func(t *testing.T, recorded bool)) {
	t.Run("Canvas", func(t *testing.T) { test(t, false) })
	t.Run("SceneCanvas", func(t *testing.T) { test(t, true) })
}

// The fallback glyph is the one that gets painted: the test font paints ש with
// Inter Bold's W, so the two pictures match.
func TestFallbackGlyphIsPainted(t *testing.T) {
	registerFallbacks(t)
	box := geometry.NewRect(10, 10, 280, 40)
	eachCanvas(t, func(t *testing.T, recorded bool) {
		draw := func(s string, bold bool, fonts widget.TextFonts) *image.RGBA {
			return paint(recorded, func(c textCanvas) {
				c.SetTextFonts(fonts)
				c.DrawText(s, box, 24, widget.ColorBlack, bold, widget.TextAlignLeft)
			})
		}
		want := draw("W", true, widget.TextFonts{})
		if got := draw("ש", false, testFonts); !slices.Equal(got.Pix, want.Pix) {
			t.Error("the fallback family's glyph was not painted")
		}
		missing := draw("ש", false, widget.TextFonts{})
		if slices.Equal(missing.Pix, want.Pix) {
			t.Error("the glyph was found without a fallback")
		}
		// A character no family has shows as the missing glyph it always was.
		if got := draw("ᚠ", false, testFonts); !slices.Equal(got.Pix, draw("ᚠ", false, widget.TextFonts{}).Pix) {
			t.Error("a glyph missing everywhere changed")
		}
	})
}

// What layout reserves is what either canvas paints, in alignment, caret
// stops and ink, for runs of several fonts.
func TestMeasureMatchesPaintAcrossFonts(t *testing.T) {
	registerFallbacks(t)
	register(t, "TestBoldFamily", font.Regular, font.Normal, fonts.InterBold)
	ctx := widget.NewContext()
	for _, fonts := range []widget.TextFonts{testFonts, {Family: "TestBoldFamily", Fallback: testFonts.Fallback}} {
		ctx.SetThemeProvider(fontTheme{fonts})
		for _, s := range []string{"Save", "Wave שלום HH", "שלום עולם", "あい AV いあ 12", "xᚠx", "לָ, לָ"} {
			for _, style := range []widget.TextStyle{{FontSize: 14}, {FontSize: 24, Bold: true}, {FontSize: 18, Italic: true}} {
				measured := NewTextMeasurer(ctx, style).Width(s)
				var widest float32
				eachCanvas(t, func(t *testing.T, recorded bool) {
					style := style
					style.Align = widget.TextAlignRight
					style.Color = widget.ColorBlack
					var width float32
					var stops []float32
					img := paint(recorded, func(c textCanvas) {
						c.SetTextFonts(fonts)
						width = c.MeasureStyledText(s, style)
						stops = c.CaretOffsets(s, style.FontSize, style.Bold)
						c.DrawStyledText(s, geometry.NewRect(0, 0, 300, 60), style)
					})
					widest = max(widest, width)
					if width > measured {
						t.Errorf("%q %+v paints %v wide, measured %v", s, style, width, measured)
					}
					left, right := inkColumns(img)
					if left < int(300-width)-2 || right > 301 || right < 290 {
						t.Errorf("%q %+v ink spans %d to %d, want it in the last %v px", s, style, left, right, width)
					}
					if len(stops) != len([]rune(s))+1 || !slices.IsSorted(stops) {
						t.Errorf("%q caret stops %v", s, stops)
					}
					if end := stops[len(stops)-1]; recorded && !style.Italic && (end-width > 0.01 || width-end > 0.01) {
						t.Errorf("%q last caret stop %v, painted width %v", s, end, width)
					}
				})
				if measured > widest+0.01 {
					t.Errorf("%q %+v measured %v, painted at most %v", s, style, measured, widest)
				}
			}
		}
	}
}

// fontTheme is a theme that only chooses fonts.
type fontTheme struct{ fonts widget.TextFonts }

func (fontTheme) IsDark() bool                  { return false }
func (fontTheme) OnSurface() widget.Color       { return widget.ColorBlack }
func (t fontTheme) TextFonts() widget.TextFonts { return t.fonts }

// Weight and style select among the faces of the family and of the fallbacks,
// and the painted glyphs are that face's.
func TestWeightAndItalicSelectTheFace(t *testing.T) {
	faces := []struct {
		weight font.Weight
		style  font.Style
		glyph  rune // what the face paints for 'a' and, as a fallback, 'ש'
	}{
		{font.Regular, font.Normal, 'R'}, {font.Bold, font.Normal, 'B'},
		{font.Regular, font.Italic, 'I'}, {font.Bold, font.Italic, 'X'},
	}
	for _, f := range faces {
		register(t, "TestFaces", f.weight, f.style, FontWith(t, fonts.InterRegular, map[rune]rune{'a': f.glyph}))
		register(t, "TestFallbackFaces", f.weight, f.style, FontWith(t, fonts.InterRegular, map[rune]rune{'ש': f.glyph}))
	}
	box := geometry.NewRect(10, 10, 280, 40)
	family := widget.TextFonts{Family: "TestFaces", Fallback: []string{"TestFallbackFaces"}}
	eachCanvas(t, func(t *testing.T, recorded bool) {
		for _, f := range faces {
			style := widget.TextStyle{FontSize: 24, Bold: f.weight == font.Bold, Italic: f.style == font.Italic, Color: widget.ColorBlack}
			want := paint(recorded, func(c textCanvas) {
				c.DrawText(string(f.glyph), box, 24, widget.ColorBlack, false, widget.TextAlignLeft)
			})
			for _, s := range []string{"a", "ש"} {
				got := paint(recorded, func(c textCanvas) {
					c.SetTextFonts(family)
					c.DrawStyledText(s, box, style)
				})
				if !slices.Equal(got.Pix, want.Pix) {
					t.Errorf("%q in %v %v is not painted as %q", s, f.weight, f.style, f.glyph)
				}
			}
		}
	})
}

func TestFamilyChoice(t *testing.T) {
	// Capture the embedded source after its lazy initialization, even when this test runs first.
	ensureDefaultFonts()
	if defaultRegular == nil {
		t.Fatal("embedded regular font failed to load")
	}
	register(t, "TestChoice", font.Regular, font.Normal, fonts.InterBold)
	chosen := GlobalFontRegistry().Resolve("TestChoice", font.Regular, font.Normal)
	inter := GlobalFontRegistry().Resolve("Inter", font.Regular, font.Normal)
	for _, tt := range []struct {
		name  string
		style widget.TextStyle
		fonts widget.TextFonts
		want  *text.FontSource
	}{
		{"theme family", widget.TextStyle{}, widget.TextFonts{Family: "TestChoice"}, chosen},
		{"style family wins", widget.TextStyle{FontFamily: "Inter"}, widget.TextFonts{Family: "TestChoice"}, inter},
		{"missing family", widget.TextStyle{}, widget.TextFonts{Family: "TestNotRegistered"}, inter},
		{"missing family keeps its fallback out of the way", widget.TextStyle{}, widget.TextFonts{Family: "TestNotRegistered", Fallback: []string{"TestChoice"}}, inter},
		{"italic without a family", widget.TextStyle{Italic: true}, widget.TextFonts{}, inter},
		{"neither", widget.TextStyle{}, widget.TextFonts{}, defaultRegular},
	} {
		tt.style.FontSize = 14
		if got := resolveTextFaces(tt.style, tt.fonts).face.Source(); got != tt.want {
			t.Errorf("%s: resolved %q", tt.name, got.Name())
		}
	}
}

// wideShaper spaces glyphs out and reverses their order, as a shaper does with
// right-to-left text, and records what it is asked to shape.
type wideShaper struct {
	advance float64
	calls   *[]string
}

func (s wideShaper) Shape(str string, face text.Face) []text.ShapedGlyph {
	if s.calls != nil {
		*s.calls = append(*s.calls, str)
	}
	runes := []rune(str)
	out := make([]text.ShapedGlyph, len(runes))
	for i := range runes {
		cluster := len(runes) - 1 - i
		out[i] = text.ShapedGlyph{
			GID:      text.GlyphID(face.Source().Parsed().GlyphIndex(runes[cluster])),
			Cluster:  cluster,
			X:        float64(i) * s.advance,
			XAdvance: s.advance,
		}
	}
	return out
}

func installShaper(t *testing.T, s text.Shaper) {
	old := text.GetShaper()
	t.Cleanup(func() { text.SetShaper(old) })
	text.SetShaper(s)
}

// With a custom shaper both canvases paint its glyphs, so the direct one no
// longer disagrees with the measured width.
func TestCustomShaperIsPainted(t *testing.T) {
	registerFallbacks(t)
	var calls []string
	installShaper(t, wideShaper{advance: 30, calls: &calls})

	eachCanvas(t, func(t *testing.T, recorded bool) {
		var width float32
		draw := func(s string) *image.RGBA {
			return paint(recorded, func(c textCanvas) {
				c.SetTextFonts(testFonts)
				width = c.MeasureText(s, 14, false)
				c.DrawText(s, geometry.NewRect(0, 0, 300, 60), 14, widget.ColorBlack, false, widget.TextAlignLeft)
			})
		}
		img := draw("iiiii")
		if width != 150 {
			t.Errorf("MeasureText = %v, want 5 advances of 30", width)
		}
		if left, right := inkColumns(img); left > 5 || right < 120 || right > 150 {
			t.Errorf("ink spans %d to %d, want the shaped positions 0 to 150", left, right)
		}

		// A right-to-left phrase reaches the shaper whole, though the space is
		// in the theme's font too, and the next run starts after it.
		calls = nil
		img = draw("שלום עולםi")
		if width != 300 {
			t.Errorf("MeasureText = %v, want 300", width)
		}
		for _, call := range calls {
			if call != "שלום עולם" && call != "i" {
				t.Errorf("shaper was given %q", call)
			}
		}
		if left, right := inkColumns(img); left > 5 || right < 270 {
			t.Errorf("ink spans %d to %d, want 0 to past 270", left, right)
		}
	})
}

func TestCustomShaperReportsDamage(t *testing.T) {
	installShaper(t, wideShaper{advance: 30})
	c := newTestCanvas(300, 60)
	c.Context().SetDamageTracking(true)
	c.Context().ResetFrameDamage()
	c.DrawText("ii", geometry.NewRect(100, 0, 200, 60), 14, widget.ColorBlack, false, widget.TextAlignLeft)
	if got := c.Context().FrameDamageUnion(); got.Min.X > 100 || got.Max.X < 160 || got.Dy() < 14 {
		t.Errorf("damage %v does not cover the text from 100 to 160", got)
	}
}

func TestDrawTextEdges(t *testing.T) {
	blank := paint(false, func(textCanvas) {})
	eachCanvas(t, func(t *testing.T, recorded bool) {
		img := paint(recorded, func(c textCanvas) {
			c.DrawText("", geometry.NewRect(0, 0, 100, 20), 14, widget.ColorBlack, false, widget.TextAlignLeft)
			c.DrawText("off", geometry.NewRect(900, 900, 100, 20), 14, widget.ColorBlack, false, widget.TextAlignLeft)
			if recorded {
				c.DrawText("flat", geometry.NewRect(0, 0, 100, 0), 14, widget.ColorBlack, false, widget.TextAlignLeft)
			}
			if w := c.MeasureText("", 14, false); w != 0 {
				t.Errorf("MeasureText of empty text = %v", w)
			}
			if got := c.CaretOffsets("", 14, false); len(got) != 1 || got[0] != 0 {
				t.Errorf("CaretOffsets of empty text = %v", got)
			}
		})
		if !slices.Equal(img.Pix, blank.Pix) {
			t.Error("drawing nothing left ink")
		}
	})
}

func TestCaretOffsetsAcrossFonts(t *testing.T) {
	registerFallbacks(t)
	f := resolveTextFaces(widget.TextStyle{FontSize: 20}, testFonts)
	got := f.caretOffsets("AVש")
	head := resolveTextFaces(widget.TextStyle{FontSize: 20}, widget.TextFonts{}).caretOffsets("AV")
	if !slices.Equal(got[:3], head) {
		t.Errorf("stops before the fallback glyph = %v, want %v", got[:3], head)
	}
	wide := resolveTextFaces(widget.TextStyle{FontSize: 20, Bold: true}, widget.TextFonts{}).caretOffsets("W")[1]
	if d := got[3] - got[2] - wide; d > 0.01 || d < -0.01 {
		t.Errorf("fallback glyph is %v wide, want %v", got[3]-got[2], wide)
	}
}

func BenchmarkRunsWithFallback(b *testing.B) {
	registerFallbacks(b)
	for _, s := range []string{"Save all files", "Save שלום עולם"} {
		b.Run(s, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				resolveTextFaces(widget.TextStyle{FontSize: 14}, testFonts).runs(s)
			}
		})
	}
}

// A CSS weight picks the family's face of that weight, or the closest one, and
// wins over Bold.
func TestWeightPicksTheFace(t *testing.T) {
	for _, w := range []font.Weight{font.Light, font.Regular, font.Black} {
		register(t, "TestWeights", w, font.Normal, FontWith(t, fonts.InterRegular, map[rune]rune{'a': 'a'}))
	}
	registry := GlobalFontRegistry()
	for _, tc := range []struct {
		style widget.TextStyle
		want  font.Weight
	}{
		{widget.TextStyle{FontFamily: "TestWeights", Weight: 300, Bold: true}, font.Light},
		{widget.TextStyle{FontFamily: "TestWeights", Weight: 850}, font.Black},
		{widget.TextStyle{FontFamily: "TestWeights", Weight: 5000}, font.Black},
		{widget.TextStyle{FontFamily: "TestWeights", Bold: true}, font.Black},
	} {
		f := resolveTextFaces(tc.style, widget.TextFonts{})
		if f.face == nil || f.face.Source() != registry.Resolve("TestWeights", tc.want, font.Normal) {
			t.Errorf("%+v: not the %v face", tc.style, tc.want)
		}
	}
	// The embedded font has regular and bold: weight 700 is the bold face, and
	// 800 the registered Inter's closest, its bold.
	if f := resolveTextFaces(widget.TextStyle{FontSize: 20, Weight: 700}, widget.TextFonts{}); f.face == nil ||
		f.face.Source() != resolveTextFaces(widget.TextStyle{FontSize: 20, Bold: true}, widget.TextFonts{}).face.Source() {
		t.Error("weight 700 is not the embedded bold face")
	}
	if f := resolveTextFaces(widget.TextStyle{FontSize: 20, Weight: 800}, widget.TextFonts{}); f.face == nil ||
		f.face.Source() != registry.Resolve(defaultFontFamily, font.Bold, font.Normal) {
		t.Error("weight 800 is not Inter's bold face")
	}
}
