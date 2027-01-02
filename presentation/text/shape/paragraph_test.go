package shape

import (
	"image/color"
	"slices"
	"strings"
	"testing"
)

const testSize = 16

func width(sh *Shaper, s string) float64 { return sh.LayoutFont(s, testSize, Font{}).Width() }

// texts returns the source text of each line.
func texts(p *Paragraph, s string) []string {
	var out []string
	for _, l := range p.Lines {
		out = append(out, s[l.Start:l.End])
	}
	return out
}

func TestParagraphWrapsAtSpacesAndHyphens(t *testing.T) {
	sh := new(Shaper)
	for _, c := range []struct {
		text, fits string
		want       []string
	}{
		{"the tide comes in", "comes in", []string{"the tide", "comes in"}},
		{"the tide comes in", "the tide", []string{"the tide", "comes", "in"}},
		{"the tide comes in", "the tide comes", []string{"the tide comes", "in"}},
		{"well-known", "well-know", []string{"well-", "known"}},
		// Several spaces hang at the end of the line.
		{"one    two", "one", []string{"one", "two"}},
	} {
		p := sh.Paragraph(c.text, Options{Size: testSize, MaxWidth: width(sh, c.fits) + 0.5})
		if got := texts(p, c.text); !slices.Equal(got, c.want) {
			t.Errorf("%q in the width of %q: lines %q, want %q", c.text, c.fits, got, c.want)
			continue
		}
		for i, l := range p.Lines {
			if l.Text() != c.want[i] {
				t.Errorf("%q: line %d shaped %q", c.text, i, l.Text())
			}
		}
	}
	// Text that fits keeps one line, the same as a single-line layout.
	p := sh.Paragraph("short", Options{Size: testSize, MaxWidth: 500})
	if len(p.Lines) != 1 || !near(p.Width, width(sh, "short")) {
		t.Errorf("short text: %d lines, width %g", len(p.Lines), p.Width)
	}
}

func TestParagraphBreaksLongWords(t *testing.T) {
	sh := new(Shaper)
	const word = "Llanfairpwllgwyngyll"
	max := width(sh, "Llanf") + 0.5
	p := sh.Paragraph("at "+word+" now", Options{Size: testSize, MaxWidth: max})
	got := texts(p, "at "+word+" now")
	if got[0] != "at" || got[len(got)-1] != "now" || strings.Join(got[1:len(got)-1], "") != word {
		t.Fatalf("lines %q", got)
	}
	for _, l := range p.Lines {
		if l.Width() > max {
			t.Errorf("line %q is %g wide, more than %g", l.Text(), l.Width(), max)
		}
	}
	// A width below one grapheme still takes one per line.
	// Narrower than a letter: one on each line, and no line for the spaces.
	for text, want := range map[string][]string{
		"a b":      {"a", "b"},
		"ab  c d":  {"a", "b", "c", "d"},
		"ab ":      {"a", "b"},
		"a\n\nb c": {"a", "", "b", "c"},
	} {
		for _, lines := range []int{0, len(want)} {
			p := sh.Paragraph(text, Options{Size: testSize, MaxWidth: 1, MaxLines: lines, Ellipsis: Ellipsis})
			if got := texts(p, text); !slices.Equal(got, want) || p.Truncated {
				t.Errorf("%q in at most %d narrow lines: %q, truncated %v", text, lines, got, p.Truncated)
			}
		}
	}
	p = sh.Paragraph("abc", Options{Size: testSize, MaxWidth: 1})
	if got := texts(p, "abc"); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("narrow lines %q", got)
	}
	// Combining marks stay with their base.
	p = sh.Paragraph("e\u0301e\u0301e\u0301", Options{Size: testSize, MaxWidth: 1})
	if len(p.Lines) != 3 || p.Lines[0].Text() != "e\u0301" {
		t.Errorf("graphemes split: %q", texts(p, "e\u0301e\u0301e\u0301"))
	}
}

// An Arabic letter at a cut takes its final form, which can be much wider
// than the joined one in the whole text.
func TestParagraphCutArabicFits(t *testing.T) {
	sh := new(Shaper)
	for _, s := range []string{"مستوى الصوت والموسيقى", "ابدأ لعبة جديدة", "الإعدادات المتقدمة", "well-known AV-To. Settings"} {
		for _, o := range []Options{{}, {MaxLines: 1, Ellipsis: Ellipsis}, {MaxLines: 2, Ellipsis: Ellipsis}} {
			o.Size = testSize
			for o.MaxWidth = 28; o.MaxWidth < width(sh, s); o.MaxWidth++ {
				p := sh.Paragraph(s, o)
				for _, l := range p.Lines {
					if l.Width() > o.MaxWidth+0.01 && len(Graphemes(l.Text())) > 1 {
						t.Errorf("%q at most %d lines: %q is %g wide, more than %g", s, o.MaxLines, l.Text(), l.Width(), o.MaxWidth)
					}
				}
				if got := strings.ReplaceAll(strings.Join(texts(p, s), ""), " ", ""); o.MaxLines == 0 && got != strings.ReplaceAll(s, " ", "") {
					t.Errorf("%q in %g: lines %q lose text", s, o.MaxWidth, texts(p, s))
				}
			}
		}
	}
}

// A space and the mark on it are one grapheme, so no line starts between them.
func TestParagraphKeepsMarkOnSpace(t *testing.T) {
	const s = "ab \u0301cd\u00a0ef"
	if b := LineBreaks(s); len(b) != 0 {
		t.Errorf("breaks inside a grapheme: %v", b)
	}
	sh := new(Shaper)
	for w := 1.0; w < 80; w++ {
		for lines := range 4 {
			p := sh.Paragraph(s, Options{Size: testSize, MaxWidth: w, MaxLines: lines, Ellipsis: Ellipsis})
			for _, l := range p.Lines {
				if _, ok := slices.BinarySearch(Graphemes(s), l.Start); !ok {
					t.Fatalf("width %g: a line starts inside a grapheme, at %d", w, l.Start)
				}
			}
		}
	}
}

func TestParagraphBreaksCJKPerCharacter(t *testing.T) {
	sh := new(Shaper)
	const s = "日本語のテキストを折り返す"
	max := width(sh, "日本語") + 0.5
	p := sh.Paragraph(s, Options{Size: testSize, MaxWidth: max})
	got := texts(p, s)
	if strings.Join(got, "") != s || len(got) < 3 {
		t.Fatalf("lines %q", got)
	}
	breaks := LineBreaks(s)
	for i, l := range p.Lines[1:] {
		if !slices.Contains(breaks, l.Start) {
			t.Errorf("line %d starts at %d, not a break opportunity %v", i+1, l.Start, breaks)
		}
	}
	for _, l := range p.Lines {
		if l.Width() > max {
			t.Errorf("line %q is %g wide, more than %g", l.Text(), l.Width(), max)
		}
	}
	// Small kana do not start a line (UAX #14 class CJ is treated as NS).
	if got[0] != "日本語" {
		t.Errorf("first line %q, want 日本語", got[0])
	}
}

func TestParagraphHardBreaks(t *testing.T) {
	sh := new(Shaper)
	const s = "a\nbb\r\nc\rd\u2028e\u2029f\u0085g\x1ch\x1di\x1ej"
	p := sh.Paragraph(s, Options{Size: testSize})
	if got := texts(p, s); !slices.Equal(got, []string{"a", "bb", "c", "d", "e", "f", "g", "h", "i", "j"}) {
		t.Errorf("lines %q", got)
	}
	// A break at the end starts an empty line; empty text is one empty line.
	for text, n := range map[string]int{"a\n": 2, "": 1, "\n\n": 3} {
		p := sh.Paragraph(text, Options{Size: testSize})
		if len(p.Lines) != n || p.Lines[n-1].Width() != 0 {
			t.Errorf("%q: %d lines, want %d", text, len(p.Lines), n)
		}
	}
	// Each paragraph has its own direction, unless the options give one.
	p = sh.Paragraph("שלום עולם\nhello", Options{Size: testSize})
	if !p.Lines[0].RTL() || p.Lines[1].RTL() {
		t.Error("directions per paragraph")
	}
	p = sh.Paragraph("שלום עולם\nhello", Options{Size: testSize, Direction: DirRTL})
	if !p.Lines[1].RTL() {
		t.Error("DirRTL did not apply to the Latin paragraph")
	}
	p = sh.Paragraph("שלום", Options{Size: testSize, Direction: DirLTR})
	if p.Lines[0].RTL() {
		t.Error("DirLTR did not apply")
	}
}

// A wrapped line of a right-to-left paragraph stays right to left even when
// it starts with a Latin word.
func TestParagraphWrapKeepsDirection(t *testing.T) {
	sh := new(Shaper)
	const s = "מים Harbour Lights"
	p := sh.Paragraph(s, Options{Size: testSize, MaxWidth: width(sh, "Harbour") + 1})
	if len(p.Lines) != 3 {
		t.Fatalf("lines %q", texts(p, s))
	}
	for _, l := range p.Lines {
		if !l.RTL() {
			t.Errorf("line %q is not right to left", l.Text())
		}
	}
}

// UAX #9 resolves the directions on the whole paragraph, so the characters of
// a wrapped line keep the order they have in the unwrapped text.
func TestParagraphWrapKeepsOrder(t *testing.T) {
	sh := new(Shaper)
	for _, s := range []string{
		"אבג Hello, world! דהו", // the comma belongs to the English words
		"שלום Mission 12 complete עולם",
		"Guild \u2067שלום abc עולם ab\u2069 won", // the isolate goes on in the next line
		"Pay \u202b12, 34 שקל, 56\u202c now",
		"see \u202eabc def ghi\u202c end",
		"mission one, two",
	} {
		full := sh.LayoutFont(s, testSize, Font{})
		x := map[int]float64{}
		for _, u := range full.units {
			x[u.start] = u.x0
		}
		for _, o := range []Options{{}, {MaxLines: 2, Ellipsis: Ellipsis}} {
			o.Size = testSize
			for o.MaxWidth = 30; o.MaxWidth < full.Width(); o.MaxWidth++ {
				for _, l := range sh.Paragraph(s, o).Lines {
					var kept []unit
					for _, u := range l.units {
						if l.Start+u.end <= l.End && u.x1 > u.x0 {
							kept = append(kept, u)
						}
					}
					for i := range max(0, len(kept)-1) {
						a, b := kept[i], kept[i+1]
						if (a.x0 < b.x0) != (x[l.Start+a.start] < x[l.Start+b.start]) {
							t.Fatalf("%+q in %g: %q and %q change places in the line %+q", s, o.MaxWidth, l.text[a.start:a.end], l.text[b.start:b.end], l.text)
						}
					}
					if l.End-l.Start < len(l.text) && len(kept) > 0 {
						mark := l.units[len(l.units)-1]
						if l.RTL() && mark.x0 > 0.01 || !l.RTL() && mark.x1 < l.Width()-0.01 {
							t.Fatalf("%+q in %g: the ellipsis is not at the end of the line %+q", s, o.MaxWidth, l.text)
						}
					}
				}
			}
		}
	}
	// Spaces that end a line take the base direction (UAX #9 L1), here the
	// one before the end of the isolate.
	const s = "abc \u2067שלום \u2069\u3000\u3000\u3000\u3000won"
	l := sh.Paragraph(s, Options{Size: testSize, MaxWidth: width(sh, "abc שלום ") + 1}).Lines[0]
	space := l.units[len(l.units)-2]
	if l.text[space.start:space.end] != " " || !near(space.x1, l.Width()) {
		t.Errorf("line %+q, %g wide: its last space ends at %g", l.text, l.Width(), space.x1)
	}
}

func TestParagraphAlignment(t *testing.T) {
	sh := new(Shaper)
	const box = 300.0
	for _, c := range []struct {
		text  string
		align Align
		at    func(w float64) float64
	}{
		{"left", AlignStart, func(float64) float64 { return 0 }},
		{"centre", AlignCenter, func(w float64) float64 { return (box - w) / 2 }},
		{"end", AlignEnd, func(w float64) float64 { return box - w }},
		{"left", AlignLeft, func(float64) float64 { return 0 }},
		{"right", AlignRight, func(w float64) float64 { return box - w }},
		{"שלום", AlignStart, func(w float64) float64 { return box - w }},
		{"שלום", AlignEnd, func(float64) float64 { return 0 }},
		{"שלום", AlignLeft, func(float64) float64 { return 0 }},
	} {
		p := sh.Paragraph(c.text, Options{Size: testSize, MaxWidth: box, Align: c.align})
		l := p.Lines[0]
		if want := c.at(l.Width()); !near(l.X, want) {
			t.Errorf("%q aligned %d: x %g, want %g", c.text, c.align, l.X, want)
		}
	}
	// Without a width, lines align in the widest one.
	p := sh.Paragraph("a\nwide line", Options{Size: testSize, Align: AlignEnd})
	if !near(p.Lines[0].X+p.Lines[0].Width(), p.Width) || p.Lines[1].X != 0 {
		t.Errorf("end alignment without MaxWidth: %+v", p.Lines)
	}
}

func TestParagraphEllipsis(t *testing.T) {
	sh := new(Shaper)
	const s = "the storm passed before dawn and the ferry came back"
	max := width(sh, "the storm passed") + 0.5
	o := Options{Size: testSize, MaxWidth: max, MaxLines: 2, Ellipsis: Ellipsis}
	p := sh.Paragraph(s, o)
	if len(p.Lines) != 2 || !p.Truncated {
		t.Fatalf("%d lines, truncated %t", len(p.Lines), p.Truncated)
	}
	last := p.Lines[1]
	if !strings.HasSuffix(last.Text(), Ellipsis) || last.Width() > max {
		t.Errorf("last line %q, %g wide in %g", last.Text(), last.Width(), max)
	}
	if s[last.Start:last.End]+Ellipsis != last.Text() {
		t.Errorf("last line %q does not show the text %d to %d", last.Text(), last.Start, last.End)
	}
	// One line: the ellipsis replaces what does not fit.
	o.MaxLines = 1
	p = sh.Paragraph(s, o)
	want := "the storm passed"
	for width(sh, want+Ellipsis) > max {
		want = want[:len(want)-1]
	}
	if got := p.Lines[0].Text(); len(p.Lines) != 1 || got != want+Ellipsis || p.Lines[0].Width() > max {
		t.Errorf("one line: %q, want %q", got, want+Ellipsis)
	}
	o.MaxWidth = width(sh, "the storm…") + 0.5
	if got := sh.Paragraph(s, o).Lines[0].Text(); got != "the storm…" {
		t.Errorf("shortened line %q", got)
	}
	o.MaxWidth = width(sh, "th") // not even "t…" fits
	if got := sh.Paragraph(s, o).Lines[0].Text(); got != Ellipsis {
		t.Errorf("no room: %q", got)
	}
	// Hard breaks are cut too, and without a width nothing is shortened.
	p = sh.Paragraph("first\nsecond\nthird", Options{Size: testSize, MaxLines: 2, Ellipsis: Ellipsis})
	if got := []string{p.Lines[0].Text(), p.Lines[1].Text()}; !slices.Equal(got, []string{"first", "second…"}) || !p.Truncated {
		t.Errorf("hard breaks: %q", got)
	}
	// Without an ellipsis the text is cut; text that fits is not marked.
	p = sh.Paragraph("first\nsecond\nthird", Options{Size: testSize, MaxLines: 2})
	if p.Lines[1].Text() != "second" || !p.Truncated {
		t.Errorf("cut: %q", p.Lines[1].Text())
	}
	p = sh.Paragraph("first\nsecond", Options{Size: testSize, MaxLines: 2, Ellipsis: Ellipsis})
	if p.Lines[1].Text() != "second" || p.Truncated {
		t.Errorf("fitting text marked: %q", p.Lines[1].Text())
	}
}

func TestParagraphMeasure(t *testing.T) {
	sh := new(Shaper)
	p := sh.Paragraph("one\nthree", Options{Size: testSize})
	asc, desc, _, _ := p.Lines[0].Box()
	if !near(p.Width, width(sh, "three")) || !near(p.Height, 2*(asc+desc)) {
		t.Errorf("size %g × %g, want %g × %g", p.Width, p.Height, width(sh, "three"), 2*(asc+desc))
	}
	if !near(p.Lines[0].Baseline, asc) || !near(p.Lines[1].Baseline, 2*asc+desc) {
		t.Errorf("baselines %g, %g", p.Lines[0].Baseline, p.Lines[1].Baseline)
	}
	// Line height 1.5 em with 4 px spacing; the line box sits in the middle.
	p = sh.Paragraph("one\ntwo\nthree", Options{Size: testSize, LineHeight: 1.5, Spacing: 4})
	lh := 1.5 * testSize
	if !near(p.Height, 3*lh+2*4) {
		t.Errorf("height %g, want %g", p.Height, 3*lh+8)
	}
	for i, l := range p.Lines {
		if want := float64(i)*(lh+4) + (lh-asc-desc)/2 + asc; !near(l.Baseline, want) {
			t.Errorf("line %d baseline %g, want %g", i, l.Baseline, want)
		}
	}
}

func TestParagraphCache(t *testing.T) {
	sh := new(Shaper)
	o := Options{Size: testSize, MaxWidth: 120, Align: AlignCenter}
	p := sh.Paragraph(dialogueText, o)
	if sh.Paragraph(dialogueText, o) != p {
		t.Fatal("the same paragraph was laid out again")
	}
	if n := testing.AllocsPerRun(100, func() { sh.Paragraph(dialogueText, o) }); n != 0 {
		t.Errorf("cached layout allocates %g times", n)
	}
	o.MaxWidth = 121
	if sh.Paragraph(dialogueText, o) == p {
		t.Error("other options returned the cached paragraph")
	}
	// The cache is bounded.
	for i := range paraCacheSize + 10 {
		sh.Paragraph(strings.Repeat("x", i), o)
	}
	if n := len(sh.ext.paras.m); n > paraCacheSize {
		t.Errorf("%d paragraphs cached", n)
	}
	// NaN options are laid out but never cached.
	o.Size = nan()
	sh.Paragraph("nan", o)
	// A negative or NaN width does not wrap.
	if p := sh.Paragraph("a b c", Options{Size: testSize, MaxWidth: -1}); len(p.Lines) != 1 {
		t.Error("negative width wrapped")
	}
}

func nan() float64 { z := 0.0; return z / z }

func TestParagraphRender(t *testing.T) {
	sh := new(Shaper)
	p := sh.Paragraph("Harbour\nLights", Options{Size: testSize, Align: AlignCenter})
	img := p.Render(int(p.Width)+4, int(p.Height)+4, 2, 2, color.Black)
	rows := map[bool]bool{} // ink in the top and bottom half
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if img.RGBAAt(x, y).A != 0 {
				rows[y < img.Rect.Dy()/2] = true
			}
		}
	}
	if !rows[true] || !rows[false] {
		t.Errorf("ink in the top half %t, bottom half %t", rows[true], rows[false])
	}
	if img := p.Render(0, 5, 0, 0, color.Black); img.Rect.Dx() != 0 {
		t.Error("empty render")
	}
}

// No-break spaces do not hang at the end of a line; tabs and ideographic
// spaces do.
func TestBreakingSpace(t *testing.T) {
	for r, want := range map[rune]bool{' ': true, '\t': true, '\u3000': true, '\u00a0': false, '\u202f': false, 'x': false} {
		if breakingSpace(r) != want {
			t.Errorf("breakingSpace(%U) = %t", r, !want)
		}
	}
}

// A paragraph fits a box of the width it was measured at: the advances of
// the full line add up in another order than those of one line.
func TestParagraphAtItsOwnWidth(t *testing.T) {
	const s = "The harbour master wants to see you before the tide turns"
	var sh Shaper
	for _, size := range []float64{12, 13.2, 14.4, 15.6, 16.8, 19.2} {
		for w := 80.0; w < 400; w++ {
			for _, o := range []Options{{Size: size, MaxWidth: w}, {Size: size, MaxWidth: w, MaxLines: 2, Ellipsis: Ellipsis}} {
				p := sh.paragraph(s, o)
				o.MaxWidth = p.Width
				q := sh.paragraph(s, o)
				if len(q.Lines) != len(p.Lines) {
					t.Fatalf("size %v: %d lines at %v, %d at their width %v", size, len(p.Lines), w, len(q.Lines), p.Width)
				}
				for i := range p.Lines {
					if p.Lines[i].Text() != q.Lines[i].Text() {
						t.Fatalf("size %v, line %d: %q at %v, %q at %v", size, i, p.Lines[i].Text(), w, q.Lines[i].Text(), p.Width)
					}
				}
			}
		}
		// A box as wide as the longest word keeps it whole.
		words := strings.Fields(s)
		widest := 0.0
		for _, word := range words {
			widest = max(widest, sh.layoutFont(word, size, Font{}, DirLTR).Width())
		}
		for _, l := range sh.paragraph(s, Options{Size: size, MaxWidth: widest}).Lines {
			for _, word := range strings.Fields(l.Text()) {
				if !slices.Contains(words, word) {
					t.Errorf("size %v: a box as wide as the longest word splits one: %q", size, word)
				}
			}
		}
	}
}
