package render

import (
	"image"
	"image/color"
	"math"
	"reflect"
	"slices"
	"strings"
	"unicode"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/canvas/text"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// TextLine is a line of text and the box it is drawn in.
type TextLine struct {
	Text   string
	Bounds geometry.Rect
}

// LetterLayout makes the letters of a text for text effects, with each one
// exactly where the text methods of a canvas draw it. A [Canvas] and a
// [SceneCanvas] measure text differently, so each has its own layout.
//
// Glyphs without an outline are left out, as they are from normal text. Those
// are the pictures of fonts with bitmap emoji. An emoji font with outlines
// gives its letters the shape of the emoji, in one color.
type LetterLayout struct {
	lines  []TextLine // boxes on whole points, from the text's corner
	size   geometry.Size
	style  widget.TextStyle
	fonts  widget.TextFonts
	scale  float32
	shaped bool
	phase  geometry.Point // of the text's corner within its pixel
	shaper text.Shaper

	antialias textfx.Antialias
}

// NewLetterLayout prepares the letters of lines in the coordinates that canvas
// now draws with, and returns the pixel that the text's corner, the top left
// one of bounds, is in. Two equal layouts have the same letters.
func NewLetterLayout(canvas widget.Canvas, scale float32, bounds geometry.Rect, lines []TextLine, style widget.TextStyle) (LetterLayout, image.Point) {
	snap := func(r geometry.Rect) geometry.Rect {
		r = r.Translate(canvas.TransformOffset())
		return geometry.Rect{Min: geometry.Pt(snapF(r.Min.X), snapF(r.Min.Y)), Max: geometry.Pt(snapF(r.Max.X), snapF(r.Max.Y))}
	}
	corner := snap(bounds).Min
	l := LetterLayout{style: style, scale: scale, size: bounds.Size(), shaped: true, shaper: text.GetShaper()}
	if _, ok := canvas.(*Canvas); ok {
		l.shaped = customShaper()
	}
	if f, ok := canvas.(widget.TextFontSetter); ok {
		l.fonts = f.TextFonts()
	}
	l.lines = make([]TextLine, len(lines))
	for i, line := range lines {
		l.lines[i] = TextLine{line.Text, snap(line.Bounds).Translate(corner.Negate())}
	}
	x, y := float64(corner.X)*float64(scale), float64(corner.Y)*float64(scale)
	px, py := math.Floor(x), math.Floor(y)
	l.phase = geometry.Pt(float32(x-px), float32(y-py))
	return l, image.Pt(int(px), int(py))
}

// Equal reports whether two layouts have the same letters.
func (l LetterLayout) Equal(o LetterLayout) bool {
	if len(l.lines) != len(o.lines) || l.size != o.size || l.scale != o.scale || l.shaped != o.shaped || l.antialias != o.antialias ||
		l.phase != o.phase || !sameShaper(l.shaper, o.shaper) || !l.fonts.Equal(o.fonts) {
		return false
	}
	for i := range l.lines {
		if l.lines[i] != o.lines[i] {
			return false
		}
	}
	a, b := l.style, o.style
	a.Color, b.Color = widget.Color{}, widget.Color{}
	return a == b
}

// sameText reports whether two layouts differ at most in where the lines and
// their pixels are, so that a text that moves needs both.
func (l LetterLayout) sameText(o LetterLayout) bool {
	if len(l.lines) != len(o.lines) {
		return false
	}
	l.lines = slices.Clone(l.lines)
	for i := range l.lines {
		l.lines[i].Bounds = o.lines[i].Bounds
	}
	l.phase = o.phase
	return l.Equal(o)
}

// height returns how far the last line with text is below the first, in pixels.
func (l LetterLayout) height() float32 {
	var first, last *TextLine
	for i := range l.lines {
		if line := &l.lines[i]; strings.TrimSpace(line.Text) != "" {
			if first == nil {
				first = line
			}
			last = line
		}
	}
	if first == nil {
		return 0
	}
	return (last.Bounds.Min.Y - first.Bounds.Min.Y) * l.scale
}

// fine returns how many pixels of a mask one of the display has, in a row.
func (l LetterLayout) fine() int {
	if l.antialias == textfx.High {
		return 2
	}
	return 1
}

// sameShaper compares without a panic for shapers that cannot be compared.
func sameShaper(a, b text.Shaper) bool { return reflect.ValueOf(a).Comparable() && a == b }

// Text makes the letters. This is expensive: it paints every glyph.
func (l LetterLayout) Text() *textfx.Text {
	t := &textfx.Text{Size: l.size, Scale: l.scale, Color: l.style.Color, Antialias: l.antialias}
	faces := resolveTextFaces(l.style, l.fonts)
	if faces.face == nil {
		return t
	}
	p := letterPainter{scale: float64(l.scale), fine: l.fine(), extractor: text.NewOutlineExtractor()}
	for i, line := range l.lines {
		if line.Text == "" {
			continue
		}
		runs, rtl := faces.lineRuns(line.Text)
		advance, width := textRun.drawnWidth, drawnWidth
		if l.shaped {
			advance, width = textRun.shapedWidth, shapedWidth
		}
		b := line.Bounds
		x, baseline := faces.origin(float64(b.Min.X), float64(b.Min.Y), float64(b.Width()), float64(b.Height()), width(runs), l.style.Align.Resolve(rtl))
		for _, run := range runs {
			at := point{x*p.scale + float64(l.phase.X), baseline*p.scale + float64(l.phase.Y)}
			if l.shaped {
				t.Letters = p.shapedLetters(t.Letters, run, at, i)
			} else {
				t.Letters = p.drawnLetters(t.Letters, run, at, i)
			}
			x += advance(run)
		}
	}
	return t
}

type point struct{ x, y float64 } // in pixels of the display

// letterPainter paints glyphs into masks.
type letterPainter struct {
	scale     float64
	fine      int // how many pixels of a mask one of the display has, in a row
	extractor *text.OutlineExtractor
}

// baseline returns the place of a letter in pixels of the masks.
func (p *letterPainter) baseline(x, y float64) geometry.Point {
	return geometry.Pt(float32(x*float64(p.fine)), float32(y*float64(p.fine)))
}

// shapedLetters adds the letters of a run as gg.Context.DrawShapedGlyphs
// draws them.
func (p *letterPainter) shapedLetters(all []textfx.Letter, run textRun, at point, line int) []textfx.Letter {
	runes := []rune(run.text)
	glyphs := text.Shape(run.text, run.face)
	own := make([]bool, len(runes)) // whether a glyph starts with the rune
	for _, g := range glyphs {
		if g.Cluster >= 0 && g.Cluster < len(runes) {
			own[g.Cluster] = true
		}
	}
	group, count := letterGroups(runes, func(i int) bool { return own[i] })

	type letter struct {
		mask       *image.Alpha
		start, end float64
	}
	letters := make([]letter, count)
	for _, g := range glyphs {
		if len(runes) == 0 {
			break
		}
		l := &letters[group[max(0, min(g.Cluster, len(runes)-1))]]
		from, to := g.X, g.X+g.XAdvance
		if from > to {
			from, to = to, from
		}
		if l.start == l.end {
			l.start, l.end = from, to
		} else if from != to {
			l.start, l.end = min(l.start, from), max(l.end, to)
		}
		face := g.Face
		if face == nil {
			face = run.face
		}
		l.mask = over(l.mask, p.glyph(face, g.GID, point{at.x + g.X*p.scale, at.y + g.Y*p.scale}))
	}
	for _, l := range letters {
		if l.mask != nil {
			all = append(all, textfx.Letter{
				Mask: l.mask, Baseline: p.baseline(at.x+(l.start+l.end)/2*p.scale, at.y), Line: line,
			})
		}
	}
	return all
}

// drawnLetters adds the letters of a run as gg.Context.DrawString draws them:
// rune by rune, with a face of the size in pixels.
func (p *letterPainter) drawnLetters(all []textfx.Letter, run textRun, at point, line int) []textfx.Letter {
	source := run.face.Source()
	if source == nil {
		return all
	}
	face := run.face
	if p.scale != 1 {
		face = source.Face(run.face.Size() * p.scale)
	}
	runes := []rune(run.text)
	group, _ := letterGroups(runes, func(int) bool { return true })
	for start := 0; start < len(runes); {
		end := start + 1
		for end < len(runes) && group[end] == group[start] {
			end++
		}
		s := string(runes[start:end])
		advance := face.Advance(s)
		if mask := p.drawn(face, s, advance, at); mask != nil {
			all = append(all, textfx.Letter{Mask: mask, Baseline: p.baseline(at.x+advance/2, at.y), Line: line})
		}
		at.x += advance
		start = end
	}
	return all
}

// drawn paints a letter with text.Draw, which fits it to the pixels as normal
// text.
func (p *letterPainter) drawn(face text.Face, s string, advance float64, at point) *image.Alpha {
	size := face.Size()
	box := image.Rect(int(at.x-size)-1, int(at.y-1.5*size)-1, int(at.x+advance+size)+2, int(at.y+size)+2)
	switch {
	case size > maxGlyph:
	case p.fine > 1:
		if mask := p.drawnFine(face, s, at); mask != nil {
			return mask
		}
	default:
		canvas := image.NewAlpha(box)
		text.Draw(canvas, s, face, at.x, at.y, color.Opaque)
		if mask := trim(canvas); mask != nil {
			return mask
		}
	}
	// text.Draw leaves out glyphs that are too large for it.
	var mask *image.Alpha
	for _, r := range s {
		if gid := text.GlyphID(face.Source().Parsed().GlyphIndex(r)); gid != 0 {
			scaled := *p
			scaled.scale = 1
			mask = over(mask, scaled.glyph(face, gid, at))
		}
		at.x += face.Advance(string(r))
	}
	return mask
}

// drawnFine paints a letter as text.Draw does, with the same hinting and on the
// same pixels, but finer.
func (p *letterPainter) drawnFine(face text.Face, s string, at point) *image.Alpha {
	var mask *image.Alpha
	font, rasterizer := face.Source().Parsed(), text.NewGlyphMaskRasterizer()
	for _, r := range s {
		if gid := text.GlyphID(font.GlyphIndex(r)); gid != 0 {
			outline, err := p.extractor.ExtractOutlineHintedVar(font, gid, face.Size(), text.HintingFull, face.Variations())
			fx, fy := at.x-math.Floor(at.x), at.y-math.Floor(at.y)
			if err == nil && outline != nil {
				// text.Draw rounds the corner of the glyph together with the place
				// within a pixel, which moves it by one pixel after the middle.
				if g, err := rasterizer.RasterizeOutline(outline, fx, fy); err == nil && g != nil {
					x, y := float64(g.BearingX), float64(g.BearingY)
					to := point{at.x + math.Round(x) - math.Round(x+fx), at.y - math.Round(y) + math.Round(y-fy)}
					mask = over(mask, fillOutline(outline, to, p.fine))
				}
			}
		}
		at.x += face.Advance(string(r))
	}
	return trim(mask)
}

// maxGlyph is the font size in pixels up to which the glyphs of gg's own
// rasterizer are complete. It leaves out those that are larger than 512.
const maxGlyph = 256

// glyph paints the outline of a glyph at a place, or returns nil if it has
// none.
func (p *letterPainter) glyph(face text.Face, gid text.GlyphID, at point) *image.Alpha {
	source := face.Source()
	if source == nil {
		return nil
	}
	outline, err := p.extractor.ExtractOutlineHintedVar(source.Parsed(), gid, face.Size()*p.scale, text.HintingNone, face.Variations())
	if err != nil || outline == nil || outline.IsEmpty() {
		return nil
	}
	return trim(fillOutline(outline, at, p.fine))
}

// maxLetter bounds the size of a letter, in pixels of the display.
const maxLetter = 8192

// fillOutline paints an outline of any size, with fine pixels for each of the
// display, in a row.
func fillOutline(outline *text.GlyphOutline, at point, fine int) *image.Alpha {
	b, k := outline.Bounds, float64(fine)
	at = point{at.x * k, at.y * k}
	box := image.Rect(int(math.Floor(at.x+b.MinX*k))-1, int(math.Floor(at.y+b.MinY*k))-1, int(math.Ceil(at.x+b.MaxX*k))+1, int(math.Ceil(at.y+b.MaxY*k))+1)
	if box.Empty() || box.Dx() > maxLetter*fine || box.Dy() > maxLetter*fine {
		return nil
	}
	dc := gg.NewContext(box.Dx(), box.Dy())
	defer func() { _ = dc.Close() }()
	dc.SetRasterizerMode(gg.RasterizerAnalytic) // not on the GPU
	dc.SetFillRule(gg.FillRuleNonZero)
	dc.SetRGBA(1, 1, 1, 1)
	dx, dy := at.x-float64(box.Min.X), at.y-float64(box.Min.Y)
	px := func(q text.OutlinePoint) (x, y float64) { return dx + float64(q.X)*k, dy + float64(q.Y)*k }
	path := gg.NewPath()
	for _, s := range outline.Segments {
		x0, y0 := px(s.Points[0])
		x1, y1 := px(s.Points[1])
		x2, y2 := px(s.Points[2])
		switch s.Op {
		case text.OutlineOpMoveTo:
			path.MoveTo(x0, y0)
		case text.OutlineOpLineTo:
			path.LineTo(x0, y0)
		case text.OutlineOpQuadTo:
			path.QuadraticTo(x0, y0, x1, y1)
		case text.OutlineOpCubicTo:
			path.CubicTo(x0, y0, x1, y1, x2, y2)
		}
	}
	_ = dc.FillPath(path) // an error leaves the glyph out
	mask := image.NewAlpha(box)
	img := dc.Image()
	for y := range box.Dy() {
		for x := range box.Dx() {
			_, _, _, a := img.At(x, y).RGBA()
			mask.Pix[y*mask.Stride+x] = uint8(a >> 8)
		}
	}
	return mask
}

// over paints b on a. Either may be nil.
func over(a, b *image.Alpha) *image.Alpha {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	m := image.NewAlpha(a.Rect.Union(b.Rect))
	for y := a.Rect.Min.Y; y < a.Rect.Max.Y; y++ {
		copy(m.Pix[m.PixOffset(a.Rect.Min.X, y):], a.Pix[a.PixOffset(a.Rect.Min.X, y):][:a.Rect.Dx()])
	}
	for y := b.Rect.Min.Y; y < b.Rect.Max.Y; y++ {
		to := m.Pix[m.PixOffset(b.Rect.Min.X, y):][:b.Rect.Dx()]
		for x, v := range b.Pix[b.PixOffset(b.Rect.Min.X, y):][:b.Rect.Dx()] {
			to[x] = uint8(int(v) + int(to[x])*(255-int(v))/255)
		}
	}
	return m
}

// trim cuts off empty edges, and returns nil if nothing is left.
func trim(m *image.Alpha) *image.Alpha {
	if m == nil {
		return nil
	}
	ink := image.Rectangle{Min: m.Rect.Max, Max: m.Rect.Min}
	for y := m.Rect.Min.Y; y < m.Rect.Max.Y; y++ {
		row := m.Pix[m.PixOffset(m.Rect.Min.X, y):][:m.Rect.Dx()]
		first := -1
		last := 0
		for x, v := range row {
			if v != 0 {
				if first < 0 {
					first = x
				}
				last = x
			}
		}
		if first < 0 {
			continue
		}
		ink.Min.X, ink.Max.X = min(ink.Min.X, m.Rect.Min.X+first), max(ink.Max.X, m.Rect.Min.X+last+1)
		ink.Min.Y, ink.Max.Y = min(ink.Min.Y, y), y+1
	}
	if ink.Min.X >= ink.Max.X {
		return nil
	}
	cut := image.NewAlpha(ink)
	for y := ink.Min.Y; y < ink.Max.Y; y++ {
		copy(cut.Pix[cut.PixOffset(ink.Min.X, y):][:ink.Dx()], m.Pix[m.PixOffset(ink.Min.X, y):])
	}
	return cut
}

// letterGroups splits runes into what can only be drawn together, and returns
// the number of its letter for each rune. Those are grapheme clusters, more
// of them if own says that a rune has no glyph because it is part of a
// ligature, and whole words of scripts that join their letters.
func letterGroups(runes []rune, own func(i int) bool) (group []int, count int) {
	group = make([]int, len(runes))
	for i := range runes {
		if i > 0 && isGraphemeBoundary(runes, i) && own(i) && (!isJoined(runes[i-1]) || !isJoined(runes[i])) {
			count++
		}
		group[i] = count
	}
	if len(runes) > 0 {
		count++
	}
	return group, count
}

// joinedScripts connect the letters of a word with a line.
var joinedScripts = []*unicode.RangeTable{
	unicode.Arabic, unicode.Syriac, unicode.Nko, unicode.Mandaic, unicode.Mongolian, unicode.Phags_Pa, unicode.Adlam, unicode.Hanifi_Rohingya,
	unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi,
}

func isJoined(r rune) bool {
	return unicode.In(r, joinedScripts...) && (unicode.IsLetter(r) || unicode.IsMark(r)) ||
		r == zeroWidthJoiner || r == 0x0640 || // the Arabic stroke between letters
		unicode.Is(unicode.Mn, r) && unicode.Is(unicode.Inherited, r)
}
