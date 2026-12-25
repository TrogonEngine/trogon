package shape

import (
	"image"
	"image/color"
	"math"
	"sync"
	"weak"

	gg "github.com/trogonengine/canvas"
	ggtext "github.com/trogonengine/canvas/text"
)

// glyphKey names one glyph drawn at one place. As in [renderKey], the exact
// position counts, not only its fraction of a pixel.
type glyphKey struct {
	font weak.Pointer[ggtext.FontSource]
	wght float32
	gid  ggtext.GlyphID
	size float64
	x, y float64
	c    [4]uint32
}

// glyphPixels is what drawing a glyph did to the pixels of rect: it turned
// under into over. A nil under stands for transparent pixels. Neighbours
// reach into each other's boxes, and the blended result depends on what was
// there, so pixels are only reused over the same ones.
type glyphPixels struct {
	rect        image.Rectangle
	under, over []byte
}

// drawnGlyph is a glyph's outline box and its latest drawings.
type drawnGlyph struct {
	box    glyphBox
	pixels []glyphPixels // read-only once stored
}

// glyphBox bounds an outline in the image.
type glyphBox struct {
	empty                  bool
	minX, minY, maxX, maxY float64
}

const (
	// glyphCacheBytes bounds the glyph pixels kept across the process.
	glyphCacheBytes = 8 << 20
	// glyphCacheMax is the size above which a glyph is not kept.
	glyphCacheMax = glyphCacheBytes / 64
	// glyphCost stands for the memory of an entry besides its pixels.
	glyphCost = 320
	// glyphVariants is how many drawings over different pixels a glyph
	// keeps: a digit follows several others in a counter.
	glyphVariants = 4
)

type glyphCache struct {
	sync.Mutex
	lru[glyphKey, drawnGlyph]
}

var drawnGlyphs = glyphCache{lru: lru[glyphKey, drawnGlyph]{max: glyphCacheBytes}}

// painter draws glyphs into tightly packed pixels. New text mostly repeats
// glyphs that were drawn at the same place before (the start of a line being
// typed, the label of a counter), so it reuses their pixels.
type painter struct {
	dc     *gg.Context
	pix    []byte
	bounds image.Rectangle
	c      [4]uint32
	cached bool
}

// newPainter draws into pix, w × h transparent RGBA pixels.
func newPainter(pix []byte, w, h int, c color.Color) *painter {
	dc := gg.NewContextForPixmap(gg.NewPixmapFromBuffer(pix, w, h))
	// Vector mode skips gg's glyph-mask accelerators, so the result does
	// not depend on a GPU registered by the host.
	dc.SetTextMode(gg.TextModeVector)
	if gg.Accelerator() != nil {
		// A GPU would still take the outlines, and queue them instead of
		// drawing them into pix.
		dc.SetRasterizerMode(gg.RasterizerAnalytic)
	}
	dc.SetColor(c)
	return &painter{
		dc: dc, pix: pix, bounds: image.Rect(0, 0, w, h), c: colorKey(c),
		// A coverage filler may choose its method by the size of the image,
		// which the cache does not know.
		cached: gg.Accelerator() != nil || gg.GetCoverageFiller() == nil,
	}
}

func (p *painter) draw(r glyphRun, x, y float64) {
	vary := r.face.Variations()
	if !p.cached || len(vary) > 1 {
		p.dc.DrawShapedGlyphs(r.glyphs, r.face, x, y)
		return
	}
	key := glyphKey{font: weak.Make(r.face.Source()), size: r.face.Size(), c: p.c}
	if len(vary) == 1 {
		key.wght = vary[0].Value // the only axis that face sets
	}
	for i := range r.glyphs {
		g := &r.glyphs[i]
		key.gid, key.x, key.y = g.GID, x+g.X, y+g.Y
		p.glyph(key, r.glyphs[i:i+1], r.face, x, y)
	}
}

// glyph draws the one glyph of g, named by key.
func (p *painter) glyph(key glyphKey, g []ggtext.ShapedGlyph, face ggtext.Face, x, y float64) {
	drawnGlyphs.Lock()
	known, ok := drawnGlyphs.get(key)
	drawnGlyphs.Unlock()
	if !ok {
		known.box = outlineBox(key, face)
	}
	if known.box.empty {
		if !ok {
			drawnGlyphs.Lock()
			drawnGlyphs.put(key, known, glyphCost)
			drawnGlyphs.Unlock()
		}
		return
	}
	rect, ok := p.reach(known.box)
	if !ok {
		p.dc.DrawShapedGlyphs(g, face, x, y)
		return
	}
	for _, px := range known.pixels {
		if px.rect == rect && p.same(rect, px.under) {
			p.write(rect, px.over)
			return
		}
	}
	px := glyphPixels{rect: rect}
	if !p.same(rect, nil) {
		px.under = p.read(rect)
	}
	p.dc.DrawShapedGlyphs(g, face, x, y)
	px.over = p.read(rect)

	next := drawnGlyph{box: known.box, pixels: make([]glyphPixels, 1, glyphVariants)}
	next.pixels[0] = px
	next.pixels = append(next.pixels, known.pixels[:min(len(known.pixels), glyphVariants-1)]...)
	cost := glyphCost
	for _, v := range next.pixels {
		cost += len(v.under) + len(v.over)
	}
	drawnGlyphs.Lock()
	drawnGlyphs.put(key, next, cost)
	drawnGlyphs.Unlock()
}

// reach returns the pixels that a glyph with outline box b can touch. It
// reports false for one whose pixels are not kept: it is large, or cut off at
// the right or bottom edge, where the image's size decides how.
func (p *painter) reach(b glyphBox) (image.Rectangle, bool) {
	w, h := float64(p.bounds.Max.X), float64(p.bounds.Max.Y)
	// Written so that NaN fails.
	if !(b.minX >= -w && b.minY >= -h && b.maxX <= w && b.maxY <= h) {
		return image.Rectangle{}, false
	}
	r := image.Rect(
		int(math.Floor(b.minX))-1, int(math.Floor(b.minY))-1,
		int(math.Ceil(b.maxX))+1, int(math.Ceil(b.maxY))+1,
	).Intersect(p.bounds)
	return r, 4*r.Dx()*r.Dy() <= glyphCacheMax
}

// outlineBox bounds the outline that gg draws for the glyph of key.
func outlineBox(key glyphKey, face ggtext.Face) glyphBox {
	o, err := ggtext.NewOutlineExtractor().ExtractOutlineHintedVar(
		face.Source().Parsed(), key.gid, key.size, ggtext.HintingNone, face.Variations())
	if err != nil || o == nil || o.IsEmpty() {
		return glyphBox{empty: true} // gg draws nothing
	}
	b := glyphBox{minX: math.Inf(1), minY: math.Inf(1), maxX: math.Inf(-1), maxY: math.Inf(-1)}
	for _, s := range o.Segments {
		n := 1
		switch s.Op {
		case ggtext.OutlineOpQuadTo:
			n = 2
		case ggtext.OutlineOpCubicTo:
			n = 3
		}
		for _, q := range s.Points[:n] {
			b.minX, b.maxX = min(b.minX, key.x+float64(q.X)), max(b.maxX, key.x+float64(q.X))
			b.minY, b.maxY = min(b.minY, key.y+float64(q.Y)), max(b.maxY, key.y+float64(q.Y))
		}
	}
	return b
}

// row returns the pixels of r in line y of the image.
func (p *painter) row(r image.Rectangle, y int) []byte {
	i := 4 * (y*p.bounds.Max.X + r.Min.X)
	return p.pix[i : i+4*r.Dx()]
}

// same reports whether the pixels of r are those of px, or transparent if px
// is nil.
func (p *painter) same(r image.Rectangle, px []byte) bool {
	n := 4 * r.Dx()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := p.row(r, y)
		if px == nil {
			for _, b := range row {
				if b != 0 {
					return false
				}
			}
			continue
		}
		if string(row) != string(px[:n]) {
			return false
		}
		px = px[n:]
	}
	return true
}

func (p *painter) read(r image.Rectangle) []byte {
	px := make([]byte, 0, 4*r.Dx()*r.Dy())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		px = append(px, p.row(r, y)...)
	}
	return px
}

func (p *painter) write(r image.Rectangle, px []byte) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		px = px[copy(p.row(r, y), px):]
	}
}
