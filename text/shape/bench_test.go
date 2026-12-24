package shape

import (
	"image"
	"image/color"
	"strconv"
	"testing"
)

// benchText is a line of each script the editor shapes.
var benchText = []string{
	"Trogon שלום مرحبا",
	"مرحبا بالعالم",
	"שָׁלוֹם עולם",
	"नमस्ते दुनिया",
	"ação é",
}

// BenchmarkLayout repeats labels, as a host does every frame.
func BenchmarkLayout(b *testing.B) {
	b.ReportAllocs()
	for i := range b.N {
		Layout(benchText[i%len(benchText)], 16, i%2 == 1)
	}
}

// BenchmarkLayoutMiss shapes a new string every time.
func BenchmarkLayoutMiss(b *testing.B) {
	b.ReportAllocs()
	for i := range b.N {
		Layout(benchText[i%len(benchText)]+strconv.Itoa(i), 16, i%2 == 1)
	}
}

// BenchmarkNewShaperLayout makes a shaper per line, as subtitles do.
func BenchmarkNewShaperLayout(b *testing.B) {
	b.ReportAllocs()
	for i := range b.N {
		new(Shaper).Layout(benchText[i%len(benchText)], 16, i%2 == 1)
	}
}

func BenchmarkLayoutCJK(b *testing.B) {
	if len(systemCJK()) == 0 {
		b.Skip("no CJK font installed")
	}
	b.ReportAllocs()
	for i := range b.N {
		new(Shaper).Layout("給水ポンプ 급수"+strconv.Itoa(i), 16, false)
	}
}

func benchLine() (l *Line, w, h int, y float64) {
	l = Layout("Trogon שלום مرحبا नमस्ते", 16, false)
	asc, desc, _, _ := l.Box()
	return l, int(l.Width()) + 8, int(asc+desc) + 8, 4 + asc
}

// BenchmarkRender draws the same line again, as a widget does every frame.
func BenchmarkRender(b *testing.B) {
	l, w, h, y := benchLine()
	b.ReportAllocs()
	for range b.N {
		l.Render(w, h, 4, y, color.Black)
	}
}

// BenchmarkRenderInto reuses the destination.
func BenchmarkRenderInto(b *testing.B) {
	l, w, h, y := benchLine()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	b.ReportAllocs()
	for range b.N {
		l.RenderInto(dst, 4, y, color.Black)
	}
}

// BenchmarkRasterize draws a line without the cache of whole lines, as a new
// line whose glyphs were drawn before.
func BenchmarkRasterize(b *testing.B) {
	l, w, h, y := benchLine()
	b.ReportAllocs()
	for range b.N {
		l.rasterize(w, h, 4, y, color.Black)
	}
}
