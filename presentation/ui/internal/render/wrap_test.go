package render

import (
	"reflect"
	"strings"
	"testing"
	"unicode"

	"github.com/trogonengine/canvas/text"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

var paragraphs = map[string]string{
	"latin":     "The quick brown fox jumps over the lazy dog, then naps.",
	"kerning":   "AV Wave To Ty AVAVAVAVAVAVAVAVAVAVAVAVAV WAWAWA",
	"overlong":  "see https://example.com/a/very/long/path/without/any/spaces ok",
	"rtl":       "السلام عليكم ورحمة الله وبركاته يا أصدقائي الأعزاء",
	"hebrew":    "שלום עולם, זהו משפט ארוך למדי שצריך להישבר",
	"mixed":     "Trogon 12 כתב 34 and العربية with English ملاحظات",
	"cjk":       "日本語のテキストには空白がありません",
	"combining": "e\u0301e\u0301e\u0301e\u0301e\u0301e\u0301e\u0301e\u0301e\u0301e\u0301",
	"newlines":  "one\n\ntwo three four five six seven eight nine\r\nten\relevent\n",
	"spaces":    "  two  leading   and    trailing spaces and more words   ",
}

// Every line must fit, and only white space at the breaks may be lost.
func TestBreakFitsAndKeepsTheText(t *testing.T) {
	stripped := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, s)
	}
	for name, s := range paragraphs {
		for _, style := range []widget.TextStyle{{FontSize: 14}, {FontSize: 21, Bold: true}, {FontSize: 14, Italic: true}} {
			m := NewTextMeasurer(nil, style)
			for _, width := range []float32{24, 60, 100, 155.5, 1000} {
				b := m.Break(s, width, 0)
				if b.Truncated {
					t.Errorf("%s at %v: truncated without a line limit", name, width)
				}
				if b.Width > width {
					t.Errorf("%s at %v: block is %v wide", name, width, b.Width)
				}
				for _, line := range b.Lines {
					if w := m.Width(line); w > width+widthSlack {
						t.Errorf("%s at %v: line %q is %v wide", name, width, line, w)
					}
				}
				if got, want := stripped(strings.Join(b.Lines, "")), stripped(s); got != want {
					t.Errorf("%s at %v: kept %q, want %q", name, width, got, want)
				}
			}
		}
	}
}

// Breaking again at the width of the result must change nothing: that is what
// happens when a widget is laid out in the box it asked for.
func TestBreakIsStable(t *testing.T) {
	m := NewTextMeasurer(nil, widget.TextStyle{FontSize: 14})
	for name, s := range paragraphs {
		for _, width := range []float32{60, 100, 155.5, 1000} {
			first := m.Break(s, width, 0)
			if again := m.Break(s, first.Width, 0); !reflect.DeepEqual(first, again) {
				t.Errorf("%s at %v: %q, then %q", name, width, first.Lines, again.Lines)
			}
		}
	}
}

func TestBreakLines(t *testing.T) {
	m := NewTextMeasurer(nil, widget.TextStyle{FontSize: 14})
	aaa := m.Width("aaa aaa")
	for _, tt := range []struct {
		name  string
		in    string
		width float32
		want  []string
	}{
		{"empty", "", 100, []string{""}},
		{"fits", "aaa aaa", aaa, []string{"aaa aaa"}},
		{"half a pixel short", "aaa aaa", aaa - 0.5, []string{"aaa aaa"}},
		{"at spaces", "aaa aaa aaa aaa aaa", aaa, []string{"aaa aaa", "aaa aaa", "aaa"}},
		{"spaces at the break", "aaa aaa   aaa", aaa, []string{"aaa aaa", "aaa"}},
		{"trailing spaces hang", "aaa aaa      ", aaa, []string{"aaa aaa"}},
		{"newlines", "a\nb\r\nc\rd", 100, []string{"a", "b", "c", "d"}},
		{"blank and final newline", "a\n\nb\n", 100, []string{"a", "", "b", ""}},
		{"no-break space", "aaa aaa\u00A0aaa", aaa, []string{"aaa", "aaa\u00A0aaa"}},
		{"zero width space", "aaaaa\u200Baaaaa", aaa, []string{"aaaaa", "aaaaa"}},
		{"zero width", "aaa aaa\nb", 0, []string{"aaa aaa", "b"}},
		{"negative width", "aaa aaa\nb", -5, []string{"aaa aaa", "b"}},
		{"unbounded width", "aaa aaa\nb", geometry.Infinity, []string{"aaa aaa", "b"}},
		{"one character per line", "ab c", 1, []string{"a", "b", "c"}},
		{"only spaces", "        ", 3, []string{" "}},
	} {
		if got := m.Break(tt.in, tt.width, 0).Lines; !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: Break(%q, %v) = %q, want %q", tt.name, tt.in, tt.width, got, tt.want)
		}
	}
}

func TestBreakKeepsGraphemeClusters(t *testing.T) {
	m := NewTextMeasurer(nil, widget.TextStyle{FontSize: 14})
	for name, clusters := range map[string][]string{
		"combining marks":   {"e\u0301", "o\u0302\u0323", "x"},
		"emoji sequences":   {"👩\u200D👩\u200D👧", "👍🏽", "❤\uFE0F", "x"},
		"tag flag":          {"🏴\U000E0067\U000E0062\U000E007F", "x"},
		"flags":             {"🇧🇷", "🇵🇹", "🇯🇵"},
		"flags after text":  {"x", "🇧🇷", "🇵🇹"},
		"precomposed":       {"한", "국", "어"},
		"hangul jamo":       {"\u1112\u1161\u11AB", "\u1100\u116E\u11A8"},
		"devanagari":        {"क्षि", "ति", "ज"},
		"arabic with marks": {"مَ", "ر", "حَ"},
		"halfwidth kana":    {"ｶﾞ", "ｷ"},
	} {
		// One pixel is too narrow for anything, so each cluster gets a line.
		if got := m.Break(strings.Join(clusters, ""), 1, 0).Lines; !reflect.DeepEqual(got, clusters) {
			t.Errorf("%s: lines %q, want %q", name, got, clusters)
		}
	}
}

func TestBreakMaxLines(t *testing.T) {
	m := NewTextMeasurer(nil, widget.TextStyle{FontSize: 14})
	width := m.Width("aaa aaa")
	for _, tt := range []struct {
		name      string
		in        string
		maxLines  int
		want      []string
		truncated bool
	}{
		{"enough", "aaa aaa aaa", 2, []string{"aaa aaa", "aaa"}, false},
		{"wrapped lines cut", "aaa aaa aaa aaa aaa", 2, []string{"aaa aaa", "aaa aaa"}, true},
		{"newlines cut", "a\nb\nc", 2, []string{"a", "b"}, true},
		{"single line does not wrap", "aaa aaa aaa", 1, []string{"aaa aaa aaa"}, true},
		{"single line that fits", "aaa", 1, []string{"aaa"}, false},
		{"trailing spaces are not more text", "aaa aaa aaa aaa   ", 2, []string{"aaa aaa", "aaa aaa"}, false},
	} {
		b := m.Break(tt.in, width, tt.maxLines)
		if !reflect.DeepEqual(b.Lines, tt.want) || b.Truncated != tt.truncated {
			t.Errorf("%s: %q truncated=%v, want %q truncated=%v", tt.name, b.Lines, b.Truncated, tt.want, tt.truncated)
		}
	}
}

func TestEllipsize(t *testing.T) {
	m := NewTextMeasurer(nil, widget.TextStyle{FontSize: 14})
	for _, tt := range []struct {
		name  string
		in    string
		width float32
		want  string
	}{
		{"room to spare", "abc", 500, "abc..."},
		{"unbounded", "abc", 0, "abc..."},
		{"cut", "abcdef", m.Width("abc..."), "abc..."},
		{"no space before the dots", "abc def", m.Width("abc ..."), "abc..."},
		{"whole clusters", "abe\u0301", m.Width("abe..."), "abe\u0301..."},
		{"cluster does not fit", "ab👍🏽", m.Width("ab...") + 3, "ab..."},
		{"too narrow", "abc", 2, "..."},
	} {
		if got := m.Ellipsize(tt.in, tt.width); got != tt.want {
			t.Errorf("%s: Ellipsize(%q, %v) = %q, want %q", tt.name, tt.in, tt.width, got, tt.want)
		}
	}
}

// joiningShaper stands in for a real right-to-left shaper: it returns glyphs
// in visual order, and a letter is narrower when another one follows it. The
// last letter of a line therefore grows when the line is broken after it.
type joiningShaper struct{}

func (joiningShaper) Shape(s string, _ text.Face) []text.ShapedGlyph {
	runes := []rune(s)
	glyphs := make([]text.ShapedGlyph, len(runes))
	for i, r := range runes {
		g := text.ShapedGlyph{GID: text.GlyphID(i + 1), Cluster: i, XAdvance: 10}
		if i+1 < len(runes) && unicode.IsLetter(r) && unicode.IsLetter(runes[i+1]) {
			g.XAdvance = 6
		}
		glyphs[len(runes)-1-i] = g
	}
	return glyphs
}

func TestBreakMeasuresEachLineAsShaped(t *testing.T) {
	old := text.GetShaper()
	t.Cleanup(func() { text.SetShaper(old) })
	text.SetShaper(joiningShaper{})

	m := NewTextMeasurer(nil, widget.TextStyle{FontSize: 14})
	// Ten letters advance 6*9+10 = 64. Four fit in 30: 6*3+10 = 28, although
	// the first five take 30 in the unbroken word.
	got := m.Break("سسسسسسسسسس", 30, 0)
	if want := []string{"سسسس", "سسسس", "سس"}; !reflect.DeepEqual(got.Lines, want) {
		t.Errorf("lines = %q, want %q", got.Lines, want)
	}
	// Words keep their logical order: the first one read is on line one.
	got = m.Break("سلام عليكم", 40, 0)
	if want := []string{"سلام", "عليكم"}; !reflect.DeepEqual(got.Lines, want) {
		t.Errorf("lines = %q, want %q", got.Lines, want)
	}
}

func TestBreakWithoutAFace(t *testing.T) {
	m := TextMeasurer{textFaces{size: 10}} // 5 px per rune
	if got, want := m.Break("aaa bbb", 20, 0).Lines, []string{"aaa", "bbb"}; !reflect.DeepEqual(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

func BenchmarkBreak(b *testing.B) {
	m := NewTextMeasurer(nil, widget.TextStyle{FontSize: 14})
	s := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 100)
	for b.Loop() {
		m.Break(s, 400, 0)
	}
}
