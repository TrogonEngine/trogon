package shape

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"runtime"
	"slices"
	"sync"
	"testing"
	"weak"

	"github.com/trogonengine/trogon/presentation/text/fonts"
)

// cacheSamples are lines in every script the shaper falls back for.
func cacheSamples() []string {
	out := []string{"Trogon שלום مرحبا", "السلام عليكم", "שָׁלוֹם עולם", "नमस्ते क्षत्रिय हिन्दी"}
	if len(systemCJK()) > 0 {
		out = append(out, "給水ポンプ 급수")
	}
	return out
}

// TestRenderCacheIdentical compares the rasterizer's own pixels with a
// first Render, a cached one, RenderInto a reused sub-image and a line from
// a fresh shaper.
func TestRenderCacheIdentical(t *testing.T) {
	ink := color.NRGBA{0x20, 0x80, 0xe0, 0xc0}
	for _, s := range cacheSamples() {
		for _, size := range []float64{13, 21.5} {
			for _, bold := range []bool{false, true} {
				l := Layout(s, size, bold)
				asc, desc, _, _ := l.Box()
				w, h := int(l.Width())+9, int(asc+desc)+8
				x, y := 3.25, 4+asc
				want := l.rasterize(w, h, x, y, ink)
				first := l.Render(w, h, x, y, ink)
				renders.Lock()
				_, kept := renders.get(renderKey{weak.Make(l), w, h, x, y, colorKey(ink)})
				renders.Unlock()
				if !kept {
					t.Fatalf("%q: render not kept", s)
				}
				first.Pix[0] ^= 0xff // the caller owns its image
				again := l.Render(w, h, x, y, ink)
				big := image.NewRGBA(image.Rect(0, 0, w+20, h+20))
				for i := range big.Pix {
					big.Pix[i] = 0x55
				}
				dst := big.SubImage(image.Rect(7, 5, 7+w, 5+h)).(*image.RGBA)
				l.RenderInto(dst, x, y, ink)
				var fresh Shaper
				other := fresh.Layout(s, size, bold).(*Line).Render(w, h, x, y, ink)
				first.Pix[0] ^= 0xff
				for name, img := range map[string]*image.RGBA{"first": first, "cached": again, "into": dst, "fresh shaper": other} {
					for row := range h {
						got := img.Pix[img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+row):][:4*w]
						if !bytes.Equal(got, want[4*w*row:4*w*(row+1)]) {
							t.Fatalf("%q size %v bold %v: %s pixels differ in row %d", s, size, bold, name, row)
						}
					}
				}
				if big.Pix[0] != 0x55 || big.Pix[len(big.Pix)-1] != 0x55 {
					t.Fatal("RenderInto drew outside dst")
				}
				if !slices.ContainsFunc(want, func(b byte) bool { return b > 128 }) {
					t.Fatalf("%q: no ink", s)
				}
			}
		}
	}
}

func TestLineCache(t *testing.T) {
	var sh Shaper
	a := sh.Layout("שלום", 16, false)
	if sh.Layout("שלום", 16, false) != a {
		t.Fatal("same line shaped again")
	}
	if sh.Layout("שלום", 17, false) == a || sh.Layout("שלום", 16, true) == a {
		t.Fatal("cache ignores size or weight")
	}
	for i := range 2 * lineCacheSize {
		sh.Layout(fmt.Sprint("שלום ", i), 16, false)
	}
	if len(sh.lines.items) != lineCacheSize || sh.lines.order.Len() != lineCacheSize {
		t.Fatalf("%d lines kept, want %d", len(sh.lines.items), lineCacheSize)
	}
	if sh.Layout("שלום", 16, false) == a {
		t.Fatal("least recent line was not dropped")
	}
}

func TestAddFamily(t *testing.T) {
	const runic = "ᚠᚢ"
	var sh Shaper
	before := sh.Layout(runic, 20, false).(*Line)
	if before.runs[0].glyphs[0].GID != 0 {
		t.Skip("an embedded face covers the test runes")
	}
	if err := sh.AddFamily([]byte("not a font"), nil); err == nil {
		t.Fatal("accepted a broken font")
	}
	if err := sh.AddFamily(cover(t, runic), nil); err != nil {
		t.Fatal(err)
	}
	for _, bold := range []bool{false, true} {
		l := sh.Layout(runic, 20, bold).(*Line)
		if l == before || l.Glyphs() != 2 || l.runs[0].glyphs[0].GID == 0 || l.Width() <= 0 {
			t.Fatalf("bold %v: added family not used", bold)
		}
	}
	// Added families come before the system CJK fonts, in order.
	if err := sh.AddFamily(fonts.InterBold, nil); err != nil {
		t.Fatal(err)
	}
	sh.Layout("水", 20, false)
	n := 1 + len(embedded().scripts)
	if f := sh.families[0].faces; len(f) != n+2+len(systemCJK()) || f[n+1].src != sh.families[1].faces[n+1].src {
		t.Fatal("added faces out of place")
	}
	// Other shapers are unchanged.
	var plain Shaper
	if plain.Layout(runic, 20, false).(*Line).runs[0].glyphs[0].GID != 0 {
		t.Fatal("AddFamily leaked into another shaper")
	}
}

func TestAddFamilyRenewsParagraphs(t *testing.T) {
	const runic = "ᚠᚢ"
	var sh Shaper
	before := sh.Paragraph(runic, Options{Size: 20})
	if before.Lines[0].runs[0].glyphs[0].GID != 0 {
		t.Skip("an embedded face covers the test runes")
	}
	if err := sh.AddFamily(cover(t, runic), nil); err != nil {
		t.Fatal(err)
	}
	p := sh.Paragraph(runic, Options{Size: 20})
	if p == before || p.Lines[0].runs[0].glyphs[0].GID == 0 {
		t.Fatal("the paragraph still has missing-glyph boxes")
	}
	if sh.Paragraph(runic, Options{Size: 20}) != p {
		t.Error("the new paragraph was not kept")
	}
}

// A paragraph laid out while AddFamily runs must not stay in the cache.
func TestAddFamilyDuringParagraph(t *testing.T) {
	const runic = "ᚠᚢ"
	font := cover(t, runic)
	text := runic
	for i := range 200 {
		text += fmt.Sprint("\n", i)
	}
	o := Options{Size: 20}
	for range 20 {
		var sh Shaper
		if sh.Paragraph(runic, o).Lines[0].runs[0].glyphs[0].GID != 0 {
			t.Skip("an embedded face covers the test runes")
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			sh.Paragraph(text, o)
		}()
		runtime.Gosched()
		if err := sh.AddFamily(font, nil); err != nil {
			t.Fatal(err)
		}
		<-done
		if sh.Paragraph(text, o).Lines[0].runs[0].glyphs[0].GID == 0 {
			t.Fatal("the paragraph still has missing-glyph boxes")
		}
	}
}

// TestConcurrentLayoutRender runs the shared shaper and caches under the
// race detector.
func TestConcurrentLayoutRender(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 20 {
				s := cacheSamples()[(g+i)%len(cacheSamples())]
				l := Layout(s, 14+float64(i%3), i%2 == 0)
				l.Render(int(l.Width())+4, 30, 2, 20, color.Black)
			}
		})
	}
	wg.Wait()
}
