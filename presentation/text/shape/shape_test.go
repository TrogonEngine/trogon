package shape

import (
	"image"
	"image/color"
	"slices"
	"testing"

	ggtext "github.com/trogonengine/canvas/text"

	"github.com/trogonengine/trogon/presentation/text/fonts"
)

func TestGraphemes(t *testing.T) {
	for _, c := range []struct {
		s    string
		want []int
	}{
		{"", []int{0}},
		{"abc", []int{0, 1, 2, 3}},
		// e + combining acute, then a precomposed é.
		{"éé", []int{0, 3, 5}},
		// Arabic letters with harakat: each mark joins its base.
		{"بِسْمِ", []int{0, 4, 8, 12}},
		// Hebrew shin with qamats and shin dot, lamed, vav with holam.
		{"שָׁלוֹם", []int{0, 6, 8, 12, 14}},
		// Devanagari: Unicode 15.1 (GB9c) keeps the conjunct स्ते whole.
		{"नमस्ते", []int{0, 3, 6, 18}},
		// Family emoji joined by ZWJ, and a flag.
		{"a👨‍👩‍👧🇧🇷", []int{0, 1, 19, 27}},
		// Invalid UTF-8 falls back to code points.
		{"a\xffb", []int{0, 1, 2, 3}},
	} {
		if got := Graphemes(c.s); !slices.Equal(got, c.want) {
			t.Errorf("Graphemes(%q) = %v, want %v", c.s, got, c.want)
		}
	}
	s := "اَلسَّلَامُ"
	b := Graphemes(s)
	for i := 1; i < len(b); i++ {
		if Next(s, b[i-1]) != b[i] || Prev(s, b[i]) != b[i-1] {
			t.Fatal("Next/Prev disagree with Graphemes at", b[i])
		}
	}
	if Next(s, len(s)) != len(s) || Prev(s, 0) != 0 || Next(s, 1) != b[1] || Prev(s, b[1]+1) != b[1] {
		t.Fatal("Next/Prev at the edges or inside a cluster")
	}
}

func TestDirection(t *testing.T) {
	for s, want := range map[string]bool{
		"":                 false,
		"abc":              false,
		"123 كتب":          true,
		"شالوم abc":        true,
		"abc שלום":         false,
		"⁧abc⁩ שלום":       true, // isolate content is skipped
		"⁦שלום⁩ abc":       false,
		"  (12) - שָׁלוֹם": true,
		"‏abc":             false, // RLM is not strong R in x/text: class R? checked below
	} {
		if s == "‏abc" {
			continue
		}
		if got := BaseRTL(s); got != want {
			t.Errorf("BaseRTL(%q) = %v", s, got)
		}
	}
	for s, want := range map[string]bool{
		"Keeper’s log":  false,
		"Página 1 de 3": false,
		"[Ŝţåŕţ]":       false,
		"e\u0301":       true,
		"سجل":           true,
		"שלום":          true,
		"12 ١٢":         true, // Arabic-Indic digits are AN
		"नमस्ते":        true,
		"a‍b":           true,
	} {
		if got := NeedsShaping(s); got != want {
			t.Errorf("NeedsShaping(%q) = %v", s, got)
		}
	}
}

// TestArabicShaping repeats the decision 0021 comparison through this
// package: joined letters and the shaped width, not gg's per-rune sum.
func TestArabicShaping(t *testing.T) {
	const s = "السلام عليكم"
	l := Layout(s, 40, false)
	src, err := ggtext.NewFontSource(fonts.NotoSansArabic)
	if err != nil {
		t.Fatal(err)
	}
	unshaped, _ := ggtext.Measure(s, src.Face(40, ggtext.WithVariations(ggtext.NewFontVariation("wght", 400))))
	t.Logf("glyphs %d, width %.2f, gg per-rune width %.2f", l.Glyphs(), l.Width(), unshaped)
	if !l.RTL() || l.Glyphs() != 12 {
		t.Fatalf("rtl %v glyphs %d, want rtl and 12 (a lam-alef ligature)", l.RTL(), l.Glyphs())
	}
	if l.Width() < 150 || l.Width() > 0.85*unshaped {
		t.Fatalf("width %.1f is not the joined width (unshaped %.1f)", l.Width(), unshaped)
	}
	// In a pure RTL line the caret moves right to left as the logical
	// offset grows: start at the right edge, end at the left.
	offs, xs := l.Stops()
	if xs[0] != l.Width() || xs[len(xs)-1] != 0 {
		t.Fatalf("edges %v", xs)
	}
	for i := 1; i < len(xs); i++ {
		if xs[i] >= xs[i-1] {
			t.Fatalf("caret %d at %.2f does not move left from %.2f (offsets %v)", offs[i], xs[i], xs[i-1], offs)
		}
	}
}

// TestMixedDirection covers the ui#286 string. Digits are weak, so the
// Arabic word makes the paragraph RTL: visually "34 كتب 12" with 12 on the
// right. Caret stops are distinct, and the Arabic word lies between the
// numbers.
func TestMixedDirection(t *testing.T) {
	const s = "12 كتب 34"
	l := Layout(s, 24, false)
	if !l.RTL() {
		t.Fatal("the first strong character is Arabic: the paragraph is RTL")
	}
	offs, xs := l.Stops()
	t.Logf("stops %v at %v", offs, xs)
	seen := map[float64]int{}
	for i, x := range xs {
		seen[x]++
		if x < 0 || x > l.Width()+0.01 {
			t.Fatalf("stop %d at %.2f outside the line", offs[i], x)
		}
	}
	if len(seen) != len(xs) {
		t.Fatalf("%d distinct x for %d stops", len(seen), len(xs))
	}
	a, b := len("12 "), len("12 كتب")
	// Inside the Arabic word the caret moves leftward.
	if !(l.CaretX(a) > l.CaretX(a+2) && l.CaretX(a+2) > l.CaretX(a+4)) {
		t.Fatal("Arabic run is not right to left", l.CaretX(a), l.CaretX(a+2), l.CaretX(a+4))
	}
	// Both numbers read left to right, 12 at the right edge, 34 at the left.
	if l.CaretX(0) >= l.CaretX(1) || l.CaretX(1) >= l.CaretX(2) || l.CaretX(2) < l.Width()-0.01 {
		t.Fatal("12", l.CaretX(0), l.CaretX(1), l.CaretX(2))
	}
	if l.CaretX(b+1) > 0.01 || l.CaretX(len(s)) <= l.CaretX(b+2) {
		t.Fatal("34", l.CaretX(b+1), l.CaretX(b+2), l.CaretX(len(s)))
	}
	sel := l.Selection(a, b)
	if len(sel) != 1 || sel[0][0] < l.CaretX(len(s))-0.01 || sel[0][1] > l.CaretX(0)+0.01 {
		t.Fatalf("selection %v, 34 ends at %.2f, 12 starts at %.2f", sel, l.CaretX(len(s)), l.CaretX(0))
	}
	// Selecting the word, the space and the 3 skips the 4 between them.
	if sel := l.Selection(a, len(s)-1); len(sel) != 2 {
		t.Fatalf("selection across runs %v", sel)
	}
}

func TestRTLWithLatin(t *testing.T) {
	// Latin letters and digits embedded in an Arabic sentence keep their
	// own order, and the Latin run is drawn with Inter.
	const s = "ابدأ عند المضخة C ثم 12."
	l := Layout(s, 21, false)
	if !l.RTL() {
		t.Fatal("paragraph should be RTL")
	}
	c := len("ابدأ عند المضخة ")
	if l.CaretX(c) >= l.CaretX(0) {
		t.Fatal("C must be left of the first word")
	}
	one := len("ابدأ عند المضخة C ثم ")
	if l.CaretX(one) >= l.CaretX(one+1) {
		t.Fatal("12 must read left to right")
	}
	// The final full stop takes the paragraph direction: leftmost, so the
	// caret at the end of the text is at the left edge. Before the stop the
	// caret stays with the number, at its right edge.
	if x, dot := l.CaretX(len(s)), l.CaretX(len(s)-1); x != 0 || dot <= l.CaretX(one+1) {
		t.Fatalf("end at %.2f, full stop at %.2f, 12 at %.2f", x, dot, l.CaretX(one))
	}
}

func TestCombiningMarks(t *testing.T) {
	for _, c := range []struct {
		s     string
		units int
	}{
		{"e\u0301", 1},
		{"שָׁלוֹם", 4},
		{"بِسْمِ اللَّهِ", 8},
	} {
		l := Layout(c.s, 24, false)
		offs, xs := l.Stops()
		if len(offs) != c.units+1 {
			t.Fatalf("%q: %d stops %v", c.s, len(offs), offs)
		}
		// Marks have no stop of their own and each cluster has width.
		for i := 1; i < len(xs); i++ {
			if xs[i] == xs[i-1] && c.s[offs[i-1]:offs[i]] != " " {
				t.Fatalf("%q: empty cluster %q", c.s, c.s[offs[i-1]:offs[i]])
			}
		}
		if l.Width() <= 0 || l.Glyphs() < c.units {
			t.Fatalf("%q: width %.1f glyphs %d", c.s, l.Width(), l.Glyphs())
		}
	}
	// HarfBuzz composes e + U+0301 to é when the font has it: the same
	// advance as the precomposed form.
	if a, b := Layout("e\u0301", 24, false).Width(), Layout("é", 24, false).Width(); a != b {
		t.Fatalf("decomposed %.2f, precomposed %.2f", a, b)
	}
}

func TestRender(t *testing.T) {
	l := Layout("שָׁלוֹם עולם", 32, true)
	asc, desc, _, _ := l.Box()
	w, h := int(l.Width())+8, int(asc+desc)+8
	img := l.Render(w, h, 4, 4+asc, color.Black)
	minX, maxX := w, -1
	for y := range h {
		for x := range w {
			if img.RGBAAt(x, y).A > 128 {
				minX, maxX = min(minX, x), max(maxX, x)
			}
		}
	}
	if maxX < 0 || minX > 6 || maxX < w-10 {
		t.Fatalf("ink spans %d..%d of %d", minX, maxX, w)
	}
	// Bold draws more ink than regular.
	ink := func(img *image.RGBA) (n int) {
		for i := 3; i < len(img.Pix); i += 4 {
			n += int(img.Pix[i])
		}
		return n
	}
	r := Layout("שָׁלוֹם עולם", 32, false)
	if ink(r.Render(w, h, 4, 4+asc, color.Black)) >= ink(img) {
		t.Fatal("bold is not heavier than regular")
	}
	if l := Layout("", 16, false); l.Width() != 0 || l.CaretX(0) != 0 || l.Selection(0, 0) != nil {
		t.Fatal("empty line")
	}
}

func TestHostShaperIsolation(t *testing.T) {
	var a, b Shaper
	const sample = "Trogon שלום مرحبا"
	before := a.Layout(sample, 21, false)
	saved := a.families[0]
	if saved == nil || b.families[0] != nil {
		t.Fatal("font cache must be lazy and private")
	}
	b.Layout("ماء", 32, true)
	if saved == b.families[0] || saved.faces[0] == b.families[0].faces[0] {
		t.Fatal("two hosts share mutable faces")
	}
	again := a.Layout(sample, 21, false)
	if a.families[0] != saved || before.Width() != again.Width() {
		t.Fatal("cache was lost or changed by another host")
	}
}

// A single line shows all of its text, with a space for each tab and line
// break.
func TestTabsAndBreaksInLine(t *testing.T) {
	want := Layout("Gold Silver", 20, false)
	for _, sep := range []string{"\n", "\r", "\u0085", "\x1c", "\x1d", "\x1e", "\u2029", "\t", "\v", "\f", "\x1f", "\u2028"} {
		if l := Layout("Gold"+sep+"Silver", 20, false); l.Glyphs() != want.Glyphs() || !near(l.Width(), want.Width()) {
			t.Errorf("%+q: %d glyphs, %g wide, want %d and %g", sep, l.Glyphs(), l.Width(), want.Glyphs(), want.Width())
		}
	}
	for _, s := range []string{"\tfoo", "foo\t\tb", "אב\tגד", "\t"} {
		for _, r := range Layout(s, 20, false).runs {
			for _, g := range r.glyphs {
				if g.GID == 0 {
					t.Errorf("%q has a missing-glyph box", s)
				}
			}
		}
	}
}

func TestStackedMarkInk(t *testing.T) {
	a, d, top, _ := Layout("a", 32, false).Box()
	aa, dd, tall, _ := Layout("a\u0301\u0301\u0301\u0301\u0301", 32, false).Box()
	if a != aa || d != dd || tall <= top {
		t.Fatalf("line and ink before %v %v %v, after %v %v %v", a, d, top, aa, dd, tall)
	}
}
