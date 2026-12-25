package shape

import "testing"

// dialogueText is a paragraph of dialogue, as a game shows it in a box.
const dialogueText = "The lighthouse keeper said the storm would pass before dawn, but the water kept rising over the pier. " +
	"We tied the boat to the old crane, carried the lamps up the stairs and waited for the radio to answer. " +
	"Nobody did, so at midnight we lit the beacon by hand and hoped the ferry would see it."

// The whole paragraph shaped as one line: the cost wrapping adds to.
func BenchmarkLayoutParagraphOneLine(b *testing.B) {
	var sh Shaper
	b.ReportAllocs()
	for b.Loop() {
		sh.Layout(dialogueText, 16, false)
	}
}

var dialogueOptions = Options{Size: 16, MaxWidth: 320, LineHeight: 1.4, Align: AlignStart}

// Wrapping the paragraph into a 320 px box, without the paragraph cache.
func BenchmarkParagraphWrap(b *testing.B) {
	var sh Shaper
	b.ReportAllocs()
	for b.Loop() {
		sh.paragraph(dialogueText, dialogueOptions)
	}
}

// Laying out unchanged text again, as a UI does every frame.
func BenchmarkParagraphCached(b *testing.B) {
	var sh Shaper
	sh.Paragraph(dialogueText, dialogueOptions)
	b.ReportAllocs()
	for b.Loop() {
		sh.Paragraph(dialogueText, dialogueOptions)
	}
}

// Two lines with an ellipsis, as a list row shows a description.
func BenchmarkParagraphEllipsis(b *testing.B) {
	var sh Shaper
	o := dialogueOptions
	o.MaxLines, o.Ellipsis = 2, Ellipsis
	b.ReportAllocs()
	for b.Loop() {
		sh.paragraph(dialogueText, o)
	}
}
