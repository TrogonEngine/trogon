package shape

import (
	"image"
	"image/color"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Align places the lines of a paragraph across its width.
type Align uint8

const (
	AlignStart  Align = iota // left in a left-to-right paragraph, right in a right-to-left one
	AlignCenter              // centred
	AlignEnd                 // right in a left-to-right paragraph, left in a right-to-left one
	AlignLeft
	AlignRight
)

// Ellipsis is the usual mark for [Options.Ellipsis].
const Ellipsis = "…"

// Options say how [Shaper.Paragraph] lays out text. They are compared
// whole to find a paragraph laid out before.
type Options struct {
	Font Font
	Size float64 // pixels
	// MaxWidth wraps lines longer than it at break opportunities (UAX #14:
	// after spaces and hyphens, between CJK characters) and a word longer
	// than a line between its graphemes. 0 does not wrap.
	MaxWidth float64
	// MaxLines keeps the first lines; 0 keeps all. When it drops text, the
	// last line ends with Ellipsis, shortened to fit MaxWidth.
	MaxLines int
	Ellipsis string
	// LineHeight is the distance from one baseline to the next as a
	// multiple of Size; 0 takes the line box of the font. Spacing is
	// added between lines, in pixels.
	LineHeight, Spacing float64
	Align               Align
	// Direction is the base direction of every paragraph of the text. With
	// DirAuto each one between hard breaks has its own.
	Direction Direction
}

// Paragraph is text laid out in lines. It is shared by the callers that lay
// out the same text with the same options: treat it as read-only.
type Paragraph struct {
	Lines []ParagraphLine
	// Width is that of the widest line, Height from the top of the first
	// line box to the bottom of the last.
	Width, Height float64
	// Truncated reports that MaxLines dropped text.
	Truncated bool
}

// ParagraphLine is one line of a [Paragraph].
type ParagraphLine struct {
	*Line
	// X is the left edge of the line and Baseline its baseline, from the
	// top left of the paragraph box: MaxWidth wide, or Width without it.
	X, Baseline float64
	// Start and End are the byte offsets in the paragraph's text of the
	// line's text, without the spaces at a wrap and the hard break. The
	// line's own offsets count from Start. Its text ends with the ellipsis
	// when the paragraph was truncated after it.
	Start, End int
}

// Paragraph lays out text in lines. Hard breaks are "\n", "\r\n", "\r",
// U+0085, U+001C to U+001E, U+2028 and U+2029. A tab is as wide as a space.
// The result is cached: laying out the same text with the same options again
// returns the same paragraph without allocating.
func (sh *Shaper) Paragraph(text string, o Options) *Paragraph {
	if o.MaxWidth < 0 || o.MaxWidth != o.MaxWidth {
		o.MaxWidth = 0
	}
	key := paraKey{text, o}
	fs := sh.fonts()
	// All only grow, so any change gives another sum.
	fontGen := func() uint64 { return fs.gen.Load() + uint64(sh.added.Load()) + sh.ext.found.Load() }
	cacheable := o.Size == o.Size && o.LineHeight == o.LineHeight && o.Spacing == o.Spacing
	if cacheable {
		if p := sh.ext.paras.get(key, fs, fontGen()); p != nil {
			return p
		}
	}
	// A later line can need a system font that also serves an earlier one.
	sh.mu.Lock()
	sh.init()
	sh.discover(text)
	sh.discover(o.Ellipsis)
	sh.mu.Unlock()
	// Read before the layout: a paragraph laid out while the fonts change is
	// then outdated.
	gen := fontGen()
	p := sh.paragraph(text, o)
	if cacheable {
		sh.ext.paras.put(key, p, fs, gen)
	}
	return p
}

// paraCacheSize is how many paragraphs a shaper keeps. A game UI lays out
// the same dialogue and labels every frame.
const paraCacheSize = 256

type paraKey struct {
	text string
	o    Options
}

// paraCache holds recent paragraphs. Any change of the fonts empties it.
type paraCache struct {
	mu  sync.Mutex
	src *Fonts
	gen uint64
	m   map[paraKey]*Paragraph
}

func (c *paraCache) get(k paraKey, src *Fonts, gen uint64) *Paragraph {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.src != src || c.gen != gen {
		return nil
	}
	return c.m[k]
}

func (c *paraCache) put(k paraKey, p *Paragraph, src *Fonts, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = make(map[paraKey]*Paragraph, paraCacheSize)
	}
	if c.src != src || c.gen != gen {
		clear(c.m)
		c.src, c.gen = src, gen
	}
	if len(c.m) >= paraCacheSize {
		for old := range c.m { // any one
			delete(c.m, old)
			break
		}
	}
	c.m[k] = p
}

// wrapper lays out one paragraph between hard breaks.
type wrapper struct {
	sh   *Shaper
	o    Options
	rtl  bool
	text string // the paragraph
	at   int    // its offset in the whole text
	full *Line  // the paragraph shaped as one line
	// mixed says that lines need the directions of the whole paragraph.
	mixed    bool
	whole    resolved // those directions, for the lines
	last     part     // the part that line laid out last, as lastLine
	lastLine *Line
	sum      []float64 // sum[i]: advance of full's graphemes before i
}

func (sh *Shaper) paragraph(text string, o Options) *Paragraph {
	p := &Paragraph{}
	var lines []ParagraphLine
	for at := 0; ; {
		end, next := hardBreak(text, at)
		w := wrapper{sh: sh, o: o, text: text[at:end], at: at}
		w.rtl = o.Direction.rtl(w.text)
		more := next >= 0
		var stop bool
		lines, stop = w.wrap(lines, more)
		if stop {
			p.Truncated = true
			break
		}
		if !more {
			break
		}
		at = next
	}
	// Place the lines.
	asc, desc, _, _ := lines[0].Box()
	lh := asc + desc
	if o.LineHeight > 0 {
		lh = o.LineHeight * o.Size
	}
	for _, l := range lines {
		p.Width = max(p.Width, l.Width())
	}
	box := p.Width
	if o.MaxWidth > 0 {
		box = o.MaxWidth
	}
	for i := range lines {
		l := &lines[i]
		l.Baseline = float64(i)*(lh+o.Spacing) + (lh-asc-desc)/2 + asc
		free := box - l.Width()
		switch a, rtl := o.Align, l.RTL(); {
		case a == AlignCenter:
			l.X = free / 2
		case a == AlignRight, a == AlignStart && rtl, a == AlignEnd && !rtl:
			l.X = free
		}
	}
	p.Height = float64(len(lines))*lh + float64(len(lines)-1)*o.Spacing
	p.Lines = lines
	return p
}

// hardBreak returns the end of the paragraph starting at at and the start
// of the next one, or -1.
func hardBreak(s string, at int) (end, next int) {
	i := strings.IndexAny(s[at:], "\n\r\x1c\x1d\x1e\u0085\u2028\u2029")
	if i < 0 {
		return len(s), -1
	}
	end = at + i
	_, n := utf8.DecodeRuneInString(s[end:])
	if strings.HasPrefix(s[end:], "\r\n") {
		n = 2
	}
	return end, end + n
}

// wrap appends the lines of w.text. more reports text after it. It
// reports whether MaxLines stopped it.
func (w *wrapper) wrap(lines []ParagraphLine, more bool) ([]ParagraphLine, bool) {
	o := w.o
	w.full = w.sh.layoutFont(w.text, o.Size, o.Font, dirOf(w.rtl))
	w.mixed = mixed(w.text, w.rtl)
	if o.MaxWidth <= 0 || w.full.Width() <= o.MaxWidth+rounding {
		return w.emit(lines, 0, len(w.text), more)
	}
	w.measure()
	breaks := append(LineBreaks(w.text), len(w.text))
	for start, k := 0, 0; start < len(w.text); {
		for breaks[k] <= start {
			k++
		}
		n := k // the line can end at each of breaks[k:n]
		for n < len(breaks) && w.width(start, w.trim(start, breaks[n])) <= o.MaxWidth+rounding {
			n++
		}
		for n > k && w.tooWide(start, w.trim(start, breaks[n-1]), "") {
			n--
		}
		var end int
		if n > k {
			end = breaks[n-1]
		} else {
			// A word longer than the line: cut it between graphemes.
			b := breaks[k]
			end = w.cut(start, w.trim(start, b), o.MaxWidth)
			if end == start {
				end = w.next(start)
			}
			for prev := w.prev(end); prev > start && w.tooWide(start, end, ""); prev = w.prev(end) {
				end = prev
			}
			if w.trim(end, b) == end {
				end = b // the spaces after its last grapheme hang here too
			}
		}
		var stop bool
		if lines, stop = w.emit(lines, start, end, more || end < len(w.text)); stop {
			return lines, true
		}
		start = end
	}
	return lines, false
}

// line lays out text[a:b] followed by tail.
func (w *wrapper) line(a, b int, tail string) *Line {
	if !w.mixed {
		return w.sh.layoutFont(w.text[a:b]+tail, w.o.Size, w.o.Font, dirOf(w.rtl))
	}
	// A line is measured, then used: keep the last one.
	if p := (part{w.text, a, b, tail}); w.lastLine == nil || p != w.last {
		w.last, w.lastLine = p, w.sh.layoutPart(p, &w.whole, w.o.Size, w.o.Font, w.rtl)
	}
	return w.lastLine
}

// rounding is how much wider than its box a line may be, in pixels. The same
// advances added in another order differ in their last bits, and a text must
// fit a box of the width it was measured at.
const rounding = 1e-3

// tooWide reports whether the line text[a:b] with tail is wider than
// MaxWidth. The advances of the full line only estimate that: a letter at a
// cut loses its neighbour, and an Arabic one then takes another, often wider
// form.
func (w *wrapper) tooWide(a, b int, tail string) bool {
	return w.line(a, b, tail).Width() > w.o.MaxWidth+rounding
}

// emit appends the line text[a:b], trimmed, and reports whether that line
// was the last one MaxLines allows while more text follows.
func (w *wrapper) emit(lines []ParagraphLine, a, b int, more bool) ([]ParagraphLine, bool) {
	o := w.o
	e := w.trim(a, b)
	last := more && o.MaxLines > 0 && len(lines)+1 >= o.MaxLines
	var l *Line
	switch {
	case last && o.Ellipsis != "":
		// The final line may use part of the next word. An earlier word
		// break must not hide graphemes that fit before the ellipsis.
		l, e = w.ellipsize(a, w.trim(a, len(w.text)))
	case a == 0 && e == len(w.text):
		l = w.full
	default:
		l = w.line(a, e, "")
	}
	return append(lines, ParagraphLine{Line: l, Start: w.at + a, End: w.at + e}), last
}

// ellipsize shapes text[a:e] followed by the ellipsis, dropping graphemes
// from its end until it fits. It returns the end of the text it kept.
func (w *wrapper) ellipsize(a, e int) (*Line, int) {
	o := w.o
	if o.MaxWidth > 0 {
		w.measure()
		room := o.MaxWidth - w.sh.layoutFont(o.Ellipsis, o.Size, o.Font, dirOf(w.rtl)).Width()
		end := e
		if w.width(a, e) > room+rounding {
			e = w.trim(a, w.cut(a, e, room))
		}
		for e > a && w.tooWide(a, e, o.Ellipsis) {
			e = w.trim(a, w.prev(e))
		}
		// The ellipsis can also move closer to the letter before it than the
		// advances say.
		for n := e; n < end; {
			prev := n
			n = w.next(n)
			if w.trim(prev, n) < n {
				continue // no gap before the ellipsis
			}
			if w.tooWide(a, n, o.Ellipsis) {
				break
			}
			e = n
		}
	}
	return w.line(a, e, o.Ellipsis), e
}

// measure sums the advances of the full line's graphemes.
func (w *wrapper) measure() {
	if w.sum != nil {
		return
	}
	w.sum = make([]float64, len(w.full.units)+1)
	for i, u := range w.full.units {
		w.sum[i+1] = w.sum[i] + (u.x1 - u.x0)
	}
}

// unit returns the index of the grapheme of the full line starting at byte
// offset i, or the number of graphemes at the end.
func (w *wrapper) unit(i int) int {
	u := w.full.units
	return sort.Search(len(u), func(k int) bool { return u[k].start >= i })
}

// width is the advance of text[a:b] measured on the full line.
func (w *wrapper) width(a, b int) float64 {
	return w.sum[w.unit(b)] - w.sum[w.unit(a)]
}

// cut returns the end of the longest run of whole graphemes from a,
// before e, that fits room by the advances of the full line.
func (w *wrapper) cut(a, e int, room float64) int {
	ua, ue := w.unit(a), w.unit(e)
	k := ua
	for k < ue && w.sum[k+1]-w.sum[ua] <= room+rounding {
		k++
	}
	return w.start(k)
}

// next returns the end of the grapheme starting at byte offset i.
func (w *wrapper) next(i int) int { return w.start(w.unit(i) + 1) }

// prev returns the start of the grapheme before byte offset i > 0.
func (w *wrapper) prev(i int) int { return w.start(w.unit(i) - 1) }

// start returns the byte offset of grapheme k, or the end of the text.
func (w *wrapper) start(k int) int {
	if k >= len(w.full.units) {
		return len(w.text)
	}
	return w.full.units[k].start
}

// trim returns b moved back over the spaces that end text[a:b]: they hang
// past the end of a wrapped line.
func (w *wrapper) trim(a, b int) int {
	for b > a {
		r, n := utf8.DecodeLastRuneInString(w.text[a:b])
		if !breakingSpace(r) {
			break
		}
		b -= n
	}
	return b
}

func breakingSpace(r rune) bool {
	switch r {
	case 0xa0, 0x2007, 0x202f: // no-break spaces
		return false
	case '\t':
		return true
	}
	return unicode.Is(unicode.Zs, r)
}

func dirOf(rtl bool) Direction {
	if rtl {
		return DirRTL
	}
	return DirLTR
}

// Render draws the paragraph into a new w × h image with the top left of
// its box at x, y. Glyphs outside the image are clipped.
func (p *Paragraph) Render(w, h int, x, y float64, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, max(0, w), max(0, h)))
	if w <= 0 || h <= 0 {
		return img
	}
	g := newPainter(img.Pix, w, h, c)
	for _, l := range p.Lines {
		for _, r := range l.runs {
			g.draw(r, x+l.X, y+l.Baseline)
		}
	}
	return img
}
