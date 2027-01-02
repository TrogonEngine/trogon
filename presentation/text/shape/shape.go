// Package shape lays out text with go-text/typesetting, one line at a
// time or wrapped in a [Paragraph], in the embedded faces or a game's own
// ([Fonts]):
// bidirectional reordering (UAX #9), OpenType shaping (Arabic joining, mark
// positioning), font fallback and caret stops at extended grapheme cluster
// boundaries (UAX #29). It rasterizes through gg's glyph outlines, so the
// result composites onto gogpu/ui canvases.
//
// Callers can use [NeedsShaping] to keep their existing drawing path
// for simple Latin text.
package shape

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
	"weak"

	"github.com/go-text/typesetting/bidi"
	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/segmenter"
	"github.com/go-text/typesetting/shaping"
	ggtext "github.com/trogonengine/canvas/text"
	"golang.org/x/image/math/fixed"
	xbidi "golang.org/x/text/unicode/bidi"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
	"github.com/trogonengine/trogon/presentation/text/fonts"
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
		case isEmoji(r):
			return true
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
	if ascii(s) {
		// Only CR LF is longer than one character (GB3).
		out = slices.Grow(out, len(s))
		for i := 1; i <= len(s); i++ {
			if i == len(s) || s[i-1] != '\r' || s[i] != '\n' {
				out = append(out, i)
			}
		}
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

func ascii(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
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
// The zero value is ready to use. Each host owns its faces, its layout
// scratch space and a cache of recent lines; the parsed font files are
// shared by every shaper in the process. A Shaper is safe for concurrent
// use. Do not copy a Shaper after its first use.
type Shaper struct {
	// Fonts holds the game's font families. Nil means [DefaultFonts]. Set
	// it before the first layout.
	Fonts *Fonts
	ext   fontState // registered faces and paragraphs (register.go)

	mu           sync.Mutex
	families     [2]*family
	added        atomic.Int64 // faces added with AddFamily, after the embedded ones
	cjkChecked   bool
	emojiChecked bool
	seg          shaping.Segmenter
	para         bidi.Paragraph
	lines        lru[lineKey, *Line]
}

// lineKey names a line in a shaper's cache. The font set is the shaper's,
// and changing it empties the cache.
type lineKey struct {
	text string
	size float64
	font Font
	dir  Direction
}

// lineCacheSize is how many recent lines a Shaper keeps. Hosts lay out the
// same labels every frame.
const lineCacheSize = 512

// NeedsShaping reports whether s must take the shaped path: always while
// the shaper's fonts have a default family, which the UI's own text path
// does not know.
func (sh *Shaper) NeedsShaping(s string) bool {
	return NeedsShaping(s) || sh.fonts().Default() != ""
}

func (sh *Shaper) Layout(s string, size float64, bold bool) ui.TextLine {
	return sh.layout(s, size, bold)
}

// LayoutFont shapes s as one line in font f at the given pixel size. Tabs
// and line breaks in s are as wide as a space.
func (sh *Shaper) LayoutFont(s string, size float64, f Font) *Line {
	return sh.layoutFont(s, size, f, DirAuto)
}

// Line is one shaped line. X coordinates start at the left edge of the
// line's visual extent, whatever its direction. The line box (ascent,
// descent) is that of the font's first face: Inter's, which gogpu/ui
// centres its own text with, unless a game font was asked for. The ink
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
	weight float32 // of the faces that have a weight axis
	faces  []*face
	last   *font.Face
	emoji  *face
	// shaper caches HarfBuzz fonts by their parsed font, which both weights
	// share, so each weight has its own.
	shaper shaping.HarfbuzzShaper
}

func (f *family) ResolveFace(r rune) *font.Face {
	// A CJK font may also cover some pictographs. Prefer the joining face
	// independent of which script first triggered discovery.
	if f.emoji != nil && isEmoji(r) {
		if _, ok := f.emoji.gt.NominalGlyph(r); ok {
			f.last = f.emoji.gt
			return f.last
		}
	}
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
	if f.emoji != nil && f.emoji.gt == gt {
		return f.emoji
	}
	for _, x := range f.faces {
		if x.gt == gt {
			return x
		}
	}
	return f.faces[0]
}

// parsed is one font file, parsed once and shared by every Shaper:
// go-text's Font and gg's FontSource are safe for concurrent use. The faces
// made from it cache glyph lookups and belong to one shaper.
type parsed struct {
	font *font.Font
	src  *ggtext.FontSource
	wght bool // has a weight axis
}

func parseFont(data []byte) (*parsed, error) {
	ld, err := ot.NewLoader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	ft, err := font.NewFont(ld)
	if err != nil {
		return nil, err
	}
	src, err := ggtext.NewFontSource(data)
	if err != nil {
		return nil, err
	}
	wght := slices.ContainsFunc(src.VariationAxes(), func(a ggtext.VariationAxis) bool {
		return a.Tag == [4]byte{'w', 'g', 'h', 't'}
	})
	return &parsed{font: ft, src: src, wght: wght}, nil
}

func mustParse(data []byte) *parsed {
	p, err := parseFont(data)
	if err != nil {
		panic("shape: embedded font: " + err.Error())
	}
	return p
}

// face returns a new face of p. A font without a weight axis is drawn as it
// is. One with it may default to its thinnest instance.
func (p *parsed) face(weight float32) *face {
	f := &face{gt: font.NewFace(p.font), src: p.src, sizes: map[float64]ggtext.Face{}}
	if weight != 0 && p.wght {
		f.gt.SetVariations([]font.Variation{{Tag: ot.MustNewTag("wght"), Value: weight}})
		f.vary = []ggtext.FontVariation{ggtext.NewFontVariation("wght", weight)}
	}
	return f
}

// embedded parses the fonts in package fonts once per process.
var embedded = sync.OnceValue(func() (out struct{ latin, scripts []*parsed }) {
	out.latin = []*parsed{mustParse(fonts.InterRegular), mustParse(fonts.InterBold)}
	for _, data := range [][]byte{fonts.NotoSansArabic, fonts.NotoSansHebrew, fonts.NotoSansDevanagari} {
		out.scripts = append(out.scripts, mustParse(data))
	}
	return out
})

// systemCJK finds and parses the system CJK fonts once per process. Both
// weights share them.
var systemCJK = sync.OnceValue(func() []*parsed {
	var out []*parsed
	for _, data := range cjkFonts() {
		if p, err := parseFont(data); err == nil {
			out = append(out, p)
		}
	}
	return out
})

// sharedEmoji finds and parses the system emoji font once per process.
var sharedEmoji = sync.OnceValue(systemEmoji)

func loadFamilies() [2]*family {
	fonts := embedded()
	var out [2]*family
	for i, w := range []float32{400, 700} {
		faces := []*face{fonts.latin[i].face(0)}
		for _, p := range fonts.scripts {
			faces = append(faces, p.face(w))
		}
		out[i] = &family{weight: w, faces: faces}
	}
	return out
}

// shapeSize is the size, in pixels, that text is shaped at before it is
// scaled. The shaper rounds its size up to a whole pixel, which would space
// 11.25 px glyphs for 12 px.
const shapeSize = 1024

// std serves the package-level [Layout].
var std Shaper

// Layout shapes s as one line at the given pixel size with a shaper shared
// by the process. The result may be shared with other callers; it is
// read-only.
func Layout(s string, size float64, bold bool) *Line {
	return std.layout(s, size, bold)
}

// AddFamily adds a font family to the shaper's fallback chain. The shaper
// tries it for runes that the embedded faces lack, before the system CJK
// fonts; families added earlier come first. A font with a weight axis is
// drawn at 400 or 700. Bold may be nil: the regular font then serves both
// weights.
// The data must stay unchanged while the shaper is in use.
func (sh *Shaper) AddFamily(regular, bold []byte) error {
	reg, err := parseFont(regular)
	if err != nil {
		return err
	}
	b := reg
	if bold != nil {
		if b, err = parseFont(bold); err != nil {
			return err
		}
	}
	sh.mu.Lock()
	defer sh.mu.Unlock()
	sh.init()
	at := 1 + len(embedded().scripts) + int(sh.added.Load())
	for i, p := range []*parsed{reg, b} {
		fam := sh.families[i]
		fam.faces = slices.Insert(fam.faces, at, p.face(fam.weight))
	}
	sh.added.Add(1) // drops the paragraphs
	sh.lines.clear()
	return nil
}

func (sh *Shaper) init() {
	if sh.families[0] == nil {
		sh.families = loadFamilies()
		sh.lines.max = lineCacheSize
	}
}

func (sh *Shaper) layout(s string, size float64, bold bool) *Line {
	f := Font{Weight: 400}
	if bold {
		f.Weight = 700
	}
	return sh.layoutFont(s, size, f, DirAuto)
}

func (sh *Shaper) layoutFont(s string, size float64, f Font, base Direction) *Line {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	sh.init()
	sh.renew()
	key := lineKey{s, size, Font{f.Family, f.weight(), f.Italic}, base}
	if l, ok := sh.lines.get(key); ok {
		return l
	}
	l := sh.shape(s, size, f, base.rtl(s), nil, nil)
	if size == size { // a NaN key would never be found again
		sh.lines.put(key, l, 1)
	}
	return l
}

// layoutPart lays out a part of a paragraph as one line. It reads the
// direction of every character off the whole paragraph, so the line is not
// kept under its own text. whole is shared by the lines of one paragraph.
func (sh *Shaper) layoutPart(p part, whole *resolved, size float64, f Font, rtl bool) *Line {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	sh.init()
	sh.renew()
	return sh.shape(p.text[p.start:p.end]+p.tail, size, f, rtl, &p, whole)
}

// discover looks for the system fonts that s needs, once per shaper and
// script. New faces can change the shaping of cached lines. Call it with sh.mu
// held.
func (sh *Shaper) discover(s string) {
	if !sh.cjkChecked {
		for _, r := range s {
			if !isCJK(r) {
				continue
			}
			for _, p := range systemCJK() {
				for _, family := range sh.families {
					family.faces = append(family.faces, p.face(family.weight))
				}
			}
			sh.cjkChecked = true
			sh.ext.found.Add(1) // drops the paragraphs
			sh.lines.clear()
			break
		}
	}
	if !sh.emojiChecked {
		for _, r := range s {
			if !isEmoji(r) {
				continue
			}
			sh.emojiChecked = true
			if p := sharedEmoji(); p != nil {
				// Both weights use the same unvaried fallback under sh.mu.
				emoji := p.face(0)
				for _, family := range sh.families {
					family.emoji = emoji
				}
				sh.lines.clear()
			}
			break
		}
	}
}

// shape lays out s. of names the paragraph that s is a part of and whole has
// its runs, or both are nil.
func (sh *Shaper) shape(s string, size float64, f Font, rtl bool, of *part, whole *resolved) *Line {
	sh.discover(s)
	fam := sh.chain(f)
	l := &Line{text: s, rtl: rtl}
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

	f26 := func(v fixed.Int26_6) float64 { return float64(v) / 64 * size / shapeSize }
	var runs []run
	if of != nil {
		runs = sh.splitPart(of, whole, runes, rtl, fam)
	} else {
		runs = sh.split(runes, rtl, fam)
	}
	blankControls(runes)
	type shaped struct {
		out        shaping.Output
		start, end int
		level      bidi.Level
	}
	out := make([]shaped, len(runs))
	for i, r := range runs {
		out[i] = shaped{fam.shaper.Shape(r.Input), r.RunStart, r.RunEnd, r.level}
		lb, ink := out[i].out.LineBounds, out[i].out.GlyphBounds
		l.inkAscent = max(l.inkAscent, f26(lb.Ascent), f26(ink.Ascent))
		l.inkDescent = max(l.inkDescent, math.Abs(f26(lb.Descent)), -f26(ink.Descent))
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
	// The x extent of the cluster starting at each rune. Runs do not share
	// runes.
	type extent struct {
		x0, x1 float64
		ok     bool
	}
	spans := make([]extent, len(runes))
	for _, idx := range order {
		r := out[idx]
		fc := fam.lookup(r.out.Face).at(size)
		rtl := r.level%2 == 1
		glyphs := make([]ggtext.ShapedGlyph, 0, len(r.out.Glyphs))
		for _, gl := range r.out.Glyphs {
			adv := f26(gl.XAdvance)
			glyphs = append(glyphs, ggtext.ShapedGlyph{GID: ggtext.GlyphID(gl.GlyphID), Face: fc, Cluster: gl.ClusterIndex, X: x + f26(gl.XOffset), Y: -f26(gl.YOffset), XAdvance: adv})
			s := &spans[gl.ClusterIndex]
			if !s.ok {
				*s = extent{x, x + adv, true}
			}
			s.x0, s.x1 = min(s.x0, x), max(s.x1, x+adv)
			x += adv
		}
		l.runs = append(l.runs, glyphRun{fc, glyphs})
		// A cluster covering several graphemes (a ligature) shares its
		// width among them in reading order.
		for cs := r.start; cs < r.end; {
			if !spans[cs].ok {
				cs++
				continue
			}
			ce := cs + 1
			for ce < r.end && !spans[ce].ok {
				ce++
			}
			first, last := grapheme[cs], grapheme[ce-1]
			n := float64(last - first + 1)
			x0, x1 := spans[cs].x0, spans[cs].x1
			w := (x1 - x0) / n
			for gi := first; gi <= last; gi++ {
				a := x0 + w*float64(gi-first)
				if rtl {
					a = x1 - w*float64(gi-first+1)
				}
				u := &l.units[gi]
				u.x0, u.x1, u.rtl, u.level = min(u.x0, a), max(u.x1, a+w), rtl, r.level
			}
			cs = ce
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
// its baseline at y. Glyphs outside the image are clipped. Recent results
// are kept: drawing the same line again with the same arguments copies
// pixels instead of rasterizing them.
func (l *Line) Render(w, h int, x, y float64, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, max(0, w), max(0, h)))
	l.RenderInto(img, x, y, c)
	return img
}

// RenderInto replaces the pixels of dst with what Render draws for an image
// of dst's size, x and y counting from dst.Rect.Min. A caller that draws
// every frame can keep one dst instead of allocating.
func (l *Line) RenderInto(dst *image.RGBA, x, y float64, c color.Color) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	key := renderKey{weak.Make(l), w, h, x, y, colorKey(c)}
	renders.Lock()
	pix, ok := renders.get(key)
	renders.Unlock()
	if !ok {
		pix = l.rasterize(w, h, x, y, c)
		// A NaN key would never be found again; one line should not
		// flush all others.
		if x == x && y == y && len(pix) <= renderCacheBytes/4 {
			renders.Lock()
			renders.put(key, pix, len(pix))
			renders.Unlock()
		}
	}
	copyPix(dst, pix)
}

// rasterize draws the line into new w × h pixels.
func (l *Line) rasterize(w, h int, x, y float64, c color.Color) []byte {
	pix := make([]byte, 4*w*h)
	p := newPainter(pix, w, h, c)
	for _, r := range l.runs {
		p.draw(r, x, y)
	}
	return pix
}
