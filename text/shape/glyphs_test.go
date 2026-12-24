package shape

import (
	"bytes"
	"image"
	"image/color"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/go-text/typesetting/segmenter"
	gg "github.com/trogonengine/canvas"
)

// drawDirect draws runs as gg does, without the glyph cache.
func drawDirect(w, h int, c color.Color, draw func(*gg.Context)) []byte {
	dc := gg.NewContext(w, h)
	dc.SetTextMode(gg.TextModeVector)
	dc.SetColor(c)
	draw(dc)
	return dc.Image().(*image.RGBA).Pix
}

func (l *Line) drawDirect(w, h int, x, y float64, c color.Color) []byte {
	return drawDirect(w, h, c, func(dc *gg.Context) {
		for _, r := range l.runs {
			dc.DrawShapedGlyphs(r.glyphs, r.face, x, y)
		}
	})
}

// randomText joins pieces of several scripts, marks, emoji, controls and
// invalid UTF-8.
func randomText(r *rand.Rand, n int) string {
	pieces := []string{
		"a", "W", "fi", "j", "Å", "é", "e\u0301\u0323", "0", "7", ".", "-", " ", " ", "\t", "\r\n", "\r", "\n",
		"ש", "שָׁ", "ל", "م", "ر", "حبا", "لا", "بّ", "न", "क्ष", "ि", "त्रि",
		"\u0301", "\u200d", "\u200f", "\u202e", "\u202c", "\u2067", "\u2069", "\xff", "\xe2\x82", "…",
	}
	if len(systemCJK()) > 0 {
		pieces = append(pieces, "給", "水", "ポ", "ン", "。", "급", "か\u3099")
	}
	if sharedEmoji() != nil {
		pieces = append(pieces, "👩", "👨\u200d👩\u200d👧", "🇧🇷", "👍🏽")
	}
	var out []byte
	for range n {
		out = append(out, pieces[r.IntN(len(pieces))]...)
	}
	return string(out)
}

// TestGlyphCacheMatchesCanvas draws random lines and paragraphs the way the
// user types them, so that most glyphs come from the cache, and compares every
// image with gg's own drawing.
func TestGlyphCacheMatchesCanvas(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	inks := []color.Color{color.Black, color.White, color.NRGBA{0x20, 0x80, 0xe0, 0xc0}, color.NRGBA{0xff, 0x10, 0x40, 3}, color.Transparent}
	var sh Shaper
	for i := range 60 {
		s, size := randomText(r, 1+r.IntN(10)), []float64{9, 13, 16, 21.5, 48}[r.IntN(5)]
		ink := inks[r.IntN(len(inks))]
		x, y := float64(r.IntN(9)-4)+[]float64{0, 0.25, r.Float64()}[r.IntN(3)], size*(0.5+r.Float64())
		for typed := range 4 {
			l := sh.LayoutFont(s, size, Font{Weight: 400 + 300*(i%2)})
			// Images that fit the line, and some that cut it off.
			w, h := max(1, int(l.Width())+r.IntN(12)-3), int(y+size*(0.1+r.Float64()/2))+1
			if got, want := l.rasterize(w, h, x, y, ink), l.drawDirect(w, h, x, y, ink); !bytes.Equal(got, want) {
				t.Fatalf("line %q size %v at %v,%v in %dx%d, ink %v, step %d: pixels differ from gg's", s, size, x, y, w, h, ink, typed)
			}
			s += randomText(r, 1)
		}
		p := sh.Paragraph(s+" "+s, Options{Size: size, MaxWidth: 90, Align: Align(i % 3)})
		w, h := 80+r.IntN(20), min(int(p.Height)+4, 200)
		want := drawDirect(w, h, ink, func(dc *gg.Context) {
			for _, l := range p.Lines {
				for _, run := range l.runs {
					dc.DrawShapedGlyphs(run.glyphs, run.face, x+l.X, 2+l.Baseline)
				}
			}
		})
		for range 2 {
			if !bytes.Equal(p.Render(w, h, x, 2, ink).Pix, want) {
				t.Fatalf("paragraph %q size %v at %v in %dx%d, ink %v: pixels differ from gg's", s, size, x, w, h, ink)
			}
		}
	}
}

// Text that moves by a fraction of a pixel fills the cache with glyphs that
// are never drawn again.
func TestGlyphCacheIsBounded(t *testing.T) {
	l := Layout("Trogon", 40, false)
	for i := range 3000 {
		l.rasterize(160, 60, float64(i)/3000, 45, color.Black)
	}
	drawnGlyphs.Lock()
	defer drawnGlyphs.Unlock()
	cost := 0
	for e := drawnGlyphs.order.Front(); e != nil; e = e.Next() {
		cost += glyphCost
		for _, px := range e.Value.(*lruEntry[glyphKey, drawnGlyph]).val.pixels {
			cost += len(px.under) + len(px.over)
		}
	}
	if cost != drawnGlyphs.cost || cost > glyphCacheBytes || cost < glyphCacheBytes/2 {
		t.Fatalf("glyphs cost %d, counted %d, of %d", cost, drawnGlyphs.cost, glyphCacheBytes)
	}
	if n := len(drawnGlyphs.items); n != drawnGlyphs.order.Len() {
		t.Fatalf("%d keys for %d glyphs", n, drawnGlyphs.order.Len())
	}
}

func TestGlyphCacheConcurrent(t *testing.T) {
	l := Layout("Trogon مرحبا", 16, false)
	want := l.drawDirect(120, 24, 2.5, 18, color.Black)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for k := range 20 {
				l.rasterize(120, 24, float64(i*k)/7, 18, color.Black)
				if !bytes.Equal(l.rasterize(120, 24, 2.5, 18, color.Black), want) {
					t.Error("pixels differ from gg's")
				}
			}
		})
	}
	wg.Wait()
}

// queueingGPU takes every fill and draws it at a flush that never comes, as
// canvas/gpu does for an image nobody flushes.
type queueingGPU struct{ gg.GPUAccelerator }

func (queueingGPU) Name() string                                                    { return "queueing" }
func (queueingGPU) Init() error                                                     { return nil }
func (queueingGPU) Close()                                                          {}
func (queueingGPU) CanAccelerate(gg.AcceleratedOp) bool                             { return true }
func (queueingGPU) Flush(gg.GPURenderTarget) error                                  { return nil }
func (queueingGPU) FillPath(gg.GPURenderTarget, *gg.Path, *gg.Paint) error          { return nil }
func (queueingGPU) FillShape(gg.GPURenderTarget, gg.DetectedShape, *gg.Paint) error { return nil }

// A host's GPU must not take the glyphs away from the image.
func TestRenderWithGPURegistered(t *testing.T) {
	l := Layout("Trogon GPU", 19, false)
	want := l.drawDirect(140, 30, 1.125, 22, color.Black)
	if err := gg.RegisterAccelerator(queueingGPU{}); err != nil {
		t.Fatal(err)
	}
	defer gg.CloseAccelerator()
	if !bytes.Equal(l.rasterize(140, 30, 1.125, 22, color.Black), want) {
		t.Fatal("pixels differ from those without a GPU")
	}
}

func TestGraphemesASCII(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 2000 {
		b := make([]byte, 1+r.IntN(12))
		for i := range b {
			if b[i] = byte(r.IntN(128)); r.IntN(3) == 0 {
				b[i] = "\r\n"[r.IntN(2)]
			}
		}
		var seg segmenter.Segmenter
		if err := seg.InitWithString(string(b)); err != nil {
			t.Fatal(err)
		}
		want := []int{0}
		for it := seg.GraphemeIterator(); it.Next(); {
			want = append(want, it.Grapheme().OffsetInBytes+it.Grapheme().LengthInBytes)
		}
		if got := Graphemes(string(b)); !slices.Equal(got, want) {
			t.Fatalf("%q: %v, want %v", b, got, want)
		}
	}
}

// BenchmarkCounter lays out and draws a number that changes every frame.
func BenchmarkCounter(b *testing.B) {
	var sh Shaper
	b.ReportAllocs()
	for i := range b.N {
		sh.LayoutFont("Score: "+strconv.Itoa(i), 16, Font{}).Render(120, 24, 2, 18, color.White)
	}
}

// BenchmarkParagraphTyping adds a character to a paragraph and draws it.
func BenchmarkParagraphTyping(b *testing.B) {
	var sh Shaper
	b.ReportAllocs()
	for i := range b.N {
		sh.Paragraph(dialogueText+strconv.Itoa(i), dialogueOptions).Render(320, 220, 0, 0, color.White)
	}
}

// BenchmarkRasterizeMoving draws a line at a new place every time, where the
// glyph cache cannot help.
func BenchmarkRasterizeMoving(b *testing.B) {
	l, w, h, y := benchLine()
	b.ReportAllocs()
	for i := range b.N {
		l.rasterize(w, h, 4+float64(i%100000)/100000, y, color.Black)
	}
}
