package shape

import (
	"runtime"
	"strings"
	"testing"
)

// mixedText is a long English text with one Hebrew word at its end.
func mixedText(sentences int) string {
	return strings.Repeat("We tied the boat to the old crane. ", sentences) + "שלום"
}

// wrapBytes is how much one wrap of the text allocates, which follows the
// characters it goes through.
func wrapBytes(sh *Shaper, text string, width float64) uint64 {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	sh.paragraph(text, Options{Size: 16, MaxWidth: width})
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

// Lines that need the directions of their whole paragraph resolve them once,
// not once a line: the work grows with the text and not with its square.
func TestMixedWrapCost(t *testing.T) {
	var sh Shaper
	short, long := mixedText(30), mixedText(240)
	for _, s := range []string{short, long} { // fill the glyph caches
		sh.paragraph(s, Options{Size: 16, MaxWidth: 390})
	}
	a, b := wrapBytes(&sh, short, 400), wrapBytes(&sh, long, 400)
	if b > 12*a {
		t.Errorf("8 times the text takes %.1f times the memory (%d and %d bytes)", float64(b)/float64(a), a, b)
	}
}

// A long text in two directions, wrapped at a new width.
func BenchmarkParagraphWrapMixed(b *testing.B) {
	var sh Shaper
	s := mixedText(140)
	b.ReportAllocs()
	for b.Loop() {
		sh.paragraph(s, dialogueOptions)
	}
}
