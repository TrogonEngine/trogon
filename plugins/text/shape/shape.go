// Package shape lays out one line of text with go-text/typesetting:
// bidirectional reordering (UAX #9), OpenType shaping (Arabic joining, mark
// positioning), font fallback and caret stops at extended grapheme cluster
// boundaries (UAX #29). It rasterizes through gg's glyph outlines, so the
// result composites onto gogpu/ui canvases.
//
// gogpu/ui's own text path neither shapes nor reorders (decision 0021,
// docs/upstream/U8-measure.md, ui#286). Callers route only the strings for
// which [NeedsShaping] is true here, so Latin text keeps its existing pixels.
package shape

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"slices"
	"sync"
	"unicode"

	"github.com/go-text/typesetting/bidi"
	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/segmenter"
	"github.com/go-text/typesetting/shaping"
	"github.com/gogpu/gg"
	ggtext "github.com/gogpu/gg/text"
	"golang.org/x/image/math/fixed"
	xbidi "golang.org/x/text/unicode/bidi"

	"github.com/trogonengine/core/contracts/ui"
	"github.com/trogonengine/trogon/assets/fonts"
)

// NeedsShaping reports whether s contains right-to-left text, bidi
// controls, combining marks or an Indic script: text that gg's per-rune
// drawing and measurement get wrong.
func NeedsShaping(s string) bool {
	for _, r := range s {
		if r < 0x300 {
			continue
		}
		switch {
		case isCJK(r):
			// Inter has no CJK glyphs; the shaper falls back to a system
			// CJK font (cjk.go).
			return true
		case unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc),
			r == 0x061c, r == 0x200d, r == 0x200e, r == 0x200f,
			r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069,
			r >= 0x0900 && r <= 0x0dff:
			return true
		}
		p, _ := xbidi.LookupRune(r)
		if c := p.Class(); c == xbidi.R || c == xbidi.AL || c == xbidi.AN {
			return true
		}
	}
	return false
}

// BaseRTL reports whether the paragraph direction of s is right to left:
// its first strong character outside an isolate is R or AL (UAX #9 P2, P3).
func BaseRTL(s string) bool {
	isolate := 0
	for _, r := range s {
		p, _ := xbidi.LookupRune(r)
		switch p.Class() {
		case xbidi.LRI, xbidi.RLI, xbidi.FSI:
			isolate++
		case xbidi.PDI:
			isolate = max(0, isolate-1)
		case xbidi.L:
			if isolate == 0 {
				return false
			}
		case xbidi.R, xbidi.AL:
			if isolate == 0 {
				return true
			}
		}
	}
	return false
}

// Graphemes returns the byte offsets of the extended grapheme cluster
// boundaries of s, starting with 0 and ending with len(s). Invalid UTF-8
// falls back to code point boundaries.
func Graphemes(s string) []int {
	out := []int{0}
	if s == "" {
		return out
	}
	var seg segmenter.Segmenter
	if seg.InitWithString(s) != nil {
		for i := range s {
			if i > 0 {
				out = append(out, i)
			}
		}
		return append(out, len(s))
	}
	it := seg.GraphemeIterator()
	for it.Next() {
		g := it.Grapheme()
		out = append(out, g.OffsetInBytes+g.LengthInBytes)
	}
	return out
}

// Next returns the first grapheme boundary of s after byte offset i, or
// len(s).
func Next(s string, i int) int {
	for _, b := range Graphemes(s) {
		if b > i {
			return b
		}
	}
	return len(s)
}

// Prev returns the last grapheme boundary of s before byte offset i, or 0.
func Prev(s string, i int) int {
	prev := 0
	for _, b := range Graphemes(s) {
		if b >= i {
			break
		}
		prev = b
	}
	return prev
}

// Shaper implements contracts/ui.TextShaper with this package.
// The zero value is ready to use. Each host owns its font cache and
// layout scratch space. Do not copy a Shaper after its first use.
type Shaper struct {
	mu         sync.Mutex
	families   [2]*family
	cjkChecked bool
	shaper     shaping.HarfbuzzShaper
	seg        shaping.Segmenter
	para       bidi.Paragraph
}

func (*Shaper) NeedsShaping(s string) bool { return NeedsShaping(s) }

func (sh *Shaper) Layout(s string, size float64, bold bool) ui.TextLine {
	return sh.layout(s, size, bold)
}

// Line is one shaped line. X coordinates start at the left edge of the
// line's visual extent, whatever its direction. The line box (ascent,
// descent) is Inter's, which gogpu/ui centres its own text with; the ink
// extent also covers the fallback faces, whose marks reach further.
type Line struct {
	width, ascent, descent float64
	inkAscent, inkDescent  float64
	rtl                    bool
	text                   string
	runs                   []glyphRun
	units                  []unit
}

// Width is the advance of the whole line.
func (l *Line) Width() float64 { return l.width }

// RTL reports a right-to-left paragraph direction.
func (l *Line) RTL() bool { return l.rtl }

// Box returns the line box and ink ascent and descent.
func (l *Line) Box() (ascent, descent, inkAscent, inkDescent float64) {
	return l.ascent, l.descent, l.inkAscent, l.inkDescent
}

type glyphRun struct {
	face   ggtext.Face
	glyphs []ggtext.ShapedGlyph
}

// unit is one grapheme cluster in logical order.
type unit struct {
	start, end int // bytes
	x0, x1     float64
	rtl        bool
	level      bidi.Level
}

type face struct {
	gt    *font.Face
	src   *ggtext.FontSource
	vary  []ggtext.FontVariation
	sizes map[float64]ggtext.Face
}

func (f *face) at(size float64) ggtext.Face {
	if g, ok := f.sizes[size]; ok {
		return g
	}
	var opts []ggtext.FaceOption
	if f.vary != nil {
		opts = append(opts, ggtext.WithVariations(f.vary...))
	}
	g := f.src.Face(size, opts...)
	f.sizes[size] = g
	return g
}

// family is the fallback chain. It implements shaping.Fontmap; a mark
// stays with the face of its base when that face covers it.
type family struct {
	faces []*face
	last  *font.Face
}

func (f *family) ResolveFace(r rune) *font.Face {
	if f.last != nil && unicode.In(r, unicode.Mn, unicode.Me) {
		if _, ok := f.last.NominalGlyph(r); ok {
			return f.last
		}
	}
	f.last = f.faces[0].gt
	for _, x := range f.faces {
		if _, ok := x.gt.NominalGlyph(r); ok {
			f.last = x.gt
			break
		}
	}
	return f.last
}

func (f *family) lookup(gt *font.Face) *face {
	for _, x := range f.faces {
		if x.gt == gt {
			return x
		}
	}
	return f.faces[0]
}

func load(data []byte, weight float32) *face {
	gt, err := font.ParseTTF(bytes.NewReader(data))
	if err != nil {
		panic("shape: embedded font: " + err.Error())
	}
	src, err := ggtext.NewFontSource(data)
	if err != nil {
		panic("shape: embedded font: " + err.Error())
	}
	f := &face{gt: gt, src: src, sizes: map[float64]ggtext.Face{}}
	if weight != 0 {
		gt.SetVariations([]font.Variation{{Tag: ot.MustNewTag("wght"), Value: weight}})
		f.vary = []ggtext.FontVariation{ggtext.NewFontVariation("wght", weight)}
	}
	return f
}

func loadFamilies() [2]*family {
	var out [2]*family
	for i, w := range []float32{400, 700} {
		latin := fonts.InterRegular
		if i == 1 {
			latin = fonts.InterBold
		}
		out[i] = &family{faces: []*face{load(latin, 0), load(fonts.NotoSansArabic, w), load(fonts.NotoSansHebrew, w)}}
	}
	return out
}

func f26(v fixed.Int26_6) float64 { return float64(v) / 64 }

// Layout shapes s as one line at the given pixel size.
func Layout(s string, size float64, bold bool) *Line {
	return new(Shaper).layout(s, size, bold)
}

func (sh *Shaper) layout(s string, size float64, bold bool) *Line {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if sh.families[0] == nil {
		sh.families = loadFamilies()
	}
	// Discover fallback fonts once per shaper and only for CJK text.
	if !sh.cjkChecked {
		for _, r := range s {
			if !isCJK(r) {
				continue
			}
			for _, data := range cjkFonts() {
				for _, family := range sh.families {
					family.faces = append(family.faces, load(data, 0))
				}
			}
			sh.cjkChecked = true
			break
		}
	}
	fam := sh.families[0]
	if bold {
		fam = sh.families[1]
	}
	l := &Line{text: s, rtl: BaseRTL(s)}
	m := fam.faces[0].at(size).Metrics()
	l.ascent, l.descent = m.Ascent, m.Descent
	l.inkAscent, l.inkDescent = m.Ascent, m.Descent
	if s == "" {
		return l
	}
	runes := []rune(s)
	offset := make([]int, 0, len(runes)+1)
	for i := range s {
		offset = append(offset, i)
	}
	offset = append(offset, len(s))

	// One grapheme index per rune.
	bounds := Graphemes(s)
	grapheme := make([]int, len(runes))
	g := 0
	for i := range runes {
		for g+1 < len(bounds)-1 && bounds[g+1] <= offset[i] {
			g++
		}
		grapheme[i] = g
	}
	l.units = make([]unit, len(bounds)-1)
	for i := range l.units {
		l.units[i] = unit{start: bounds[i], end: bounds[i+1], x0: math.Inf(1), x1: math.Inf(-1)}
	}

	dir, def := di.DirectionLTR, bidi.LeftToRight
	if l.rtl {
		dir, def = di.DirectionRTL, bidi.RightToLeft
	}
	levels := make([]bidi.Level, len(runes))
	runs := sh.para.Segment(runes, def)
	for i := range runs.NumRuns() {
		r := runs.Run(i)
		for k := r.Start; k < r.End; k++ {
			levels[k] = r.Level
		}
	}
	fam.last = nil
	inputs := sh.seg.Split(shaping.Input{Text: runes, RunEnd: len(runes), Direction: dir, Size: fixed.Int26_6(math.Round(size * 64))}, fam)
	type shaped struct {
		out        shaping.Output
		start, end int
		level      bidi.Level
	}
	out := make([]shaped, len(inputs))
	for i, in := range inputs {
		out[i] = shaped{sh.shaper.Shape(in), in.RunStart, in.RunEnd, levels[in.RunStart]}
		lb := out[i].out.LineBounds
		l.inkAscent = max(l.inkAscent, f26(lb.Ascent))
		l.inkDescent = max(l.inkDescent, math.Abs(f26(lb.Descent)))
	}

	// UAX #9 L2: from the highest level down to the lowest odd level,
	// reverse every maximal sequence of runs at that level or higher.
	order := make([]int, len(out))
	var high, lowOdd bidi.Level = 0, math.MaxInt8
	for i, r := range out {
		order[i] = i
		high = max(high, r.level)
		if r.level%2 == 1 {
			lowOdd = min(lowOdd, r.level)
		}
	}
	for lv := high; lv >= lowOdd && lv > 0; lv-- {
		for i := 0; i < len(order); {
			if out[order[i]].level < lv {
				i++
				continue
			}
			j := i
			for j < len(order) && out[order[j]].level >= lv {
				j++
			}
			slices.Reverse(order[i:j])
			i = j
		}
	}

	x := 0.0
	for _, idx := range order {
		r := out[idx]
		fc := fam.lookup(r.out.Face).at(size)
		rtl := r.level%2 == 1
		span := map[int][2]float64{}
		glyphs := make([]ggtext.ShapedGlyph, 0, len(r.out.Glyphs))
		for _, gl := range r.out.Glyphs {
			adv := f26(gl.XAdvance)
			glyphs = append(glyphs, ggtext.ShapedGlyph{GID: ggtext.GlyphID(gl.GlyphID), Face: fc, Cluster: gl.ClusterIndex, X: x + f26(gl.XOffset), Y: -f26(gl.YOffset), XAdvance: adv})
			s, ok := span[gl.ClusterIndex]
			if !ok {
				s = [2]float64{x, x + adv}
			}
			span[gl.ClusterIndex] = [2]float64{min(s[0], x), max(s[1], x+adv)}
			x += adv
		}
		l.runs = append(l.runs, glyphRun{fc, glyphs})
		// A cluster covering several graphemes (a ligature) shares its
		// width among them in reading order.
		starts := make([]int, 0, len(span))
		for c := range span {
			starts = append(starts, c)
		}
		slices.Sort(starts)
		for k, cs := range starts {
			ce := r.end
			if k+1 < len(starts) {
				ce = starts[k+1]
			}
			first, last := grapheme[cs], grapheme[ce-1]
			n := float64(last - first + 1)
			x0, x1 := span[cs][0], span[cs][1]
			w := (x1 - x0) / n
			for gi := first; gi <= last; gi++ {
				a := x0 + w*float64(gi-first)
				if rtl {
					a = x1 - w*float64(gi-first+1)
				}
				u := &l.units[gi]
				u.x0, u.x1, u.rtl, u.level = min(u.x0, a), max(u.x1, a+w), rtl, r.level
			}
		}
	}
	l.width = x
	for i := range l.units {
		if u := &l.units[i]; math.IsInf(u.x0, 1) {
			e := 0.0
			if i > 0 {
				e = l.units[i-1].trailing()
			}
			u.x0, u.x1, u.rtl = e, e, l.rtl
			if l.rtl {
				u.level = 1
			}
		}
	}
	return l
}

func (u unit) leading() float64 {
	if u.rtl {
		return u.x1
	}
	return u.x0
}

func (u unit) trailing() float64 {
	if u.rtl {
		return u.x0
	}
	return u.x1
}

// Text returns the laid-out string.
func (l *Line) Text() string { return l.text }

// Glyphs returns the number of shaped glyphs.
func (l *Line) Glyphs() int {
	n := 0
	for _, r := range l.runs {
		n += len(r.glyphs)
	}
	return n
}

// Stops returns the grapheme boundaries in logical order with the caret x
// at each, as [CaretX] places it.
func (l *Line) Stops() (offsets []int, xs []float64) {
	offsets = append(offsets, 0)
	for _, u := range l.units {
		offsets = append(offsets, u.end)
	}
	for _, o := range offsets {
		xs = append(xs, l.CaretX(o))
	}
	return offsets, xs
}

// CaretX returns the x of a caret at byte offset off. Between two
// graphemes of the same direction that is their shared edge. Where the
// direction changes the two edges are apart, and the caret takes the edge
// of the more deeply embedded run (the higher bidi level), whose other edge
// the neighbouring offsets do not reach. The paragraph start and end count
// as the paragraph level.
func (l *Line) CaretX(off int) float64 {
	if len(l.units) == 0 {
		return 0
	}
	for k, u := range l.units {
		if off >= u.end {
			continue
		}
		if k > 0 && off >= u.start && l.units[k-1].level > u.level {
			return l.units[k-1].trailing()
		}
		return u.leading()
	}
	return l.units[len(l.units)-1].trailing()
}

// Selection returns the visual x intervals covered by the graphemes in
// the logical byte range [a, b), left to right. A selection crossing a
// direction change can have several intervals.
func (l *Line) Selection(a, b int) [][2]float64 {
	var out [][2]float64
	for _, u := range l.units {
		if u.start >= a && u.end <= b && u.x1 > u.x0 {
			out = append(out, [2]float64{u.x0, u.x1})
		}
	}
	slices.SortFunc(out, func(p, q [2]float64) int {
		if p[0] < q[0] {
			return -1
		}
		if p[0] > q[0] {
			return 1
		}
		return 0
	})
	merged := out[:0]
	for _, iv := range out {
		if n := len(merged); n > 0 && iv[0] <= merged[n-1][1]+0.5 {
			merged[n-1][1] = max(merged[n-1][1], iv[1])
			continue
		}
		merged = append(merged, iv)
	}
	return merged
}

// Render draws the line into a new w × h image with its left edge at x and
// its baseline at y. Glyphs outside the image are clipped.
func (l *Line) Render(w, h int, x, y float64, c color.Color) *image.RGBA {
	if w <= 0 || h <= 0 {
		return image.NewRGBA(image.Rect(0, 0, max(0, w), max(0, h)))
	}
	dc := gg.NewContext(w, h)
	// Vector mode skips gg's glyph-mask accelerators, so the result does
	// not depend on a GPU registered by the host.
	dc.SetTextMode(gg.TextModeVector)
	dc.SetColor(c)
	for _, r := range l.runs {
		dc.DrawShapedGlyphs(r.glyphs, r.face, x, y)
	}
	return dc.Image().(*image.RGBA)
}
