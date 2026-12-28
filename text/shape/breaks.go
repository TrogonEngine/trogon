package shape

import (
	"slices"

	"github.com/go-text/typesetting/segmenter"
)

// LineBreaks returns the byte offsets inside s at which a new line may
// start (UAX #14): after spaces, and between most Han characters and kana
// but not before closing punctuation, small kana or a prolonged sound mark.
// The offsets lie on grapheme boundaries.
func LineBreaks(s string) []int {
	var runes []rune
	var starts []int // byte offset of each rune, invalid bytes included
	for i, r := range s {
		runes, starts = append(runes, r), append(starts, i)
	}
	var seg segmenter.Segmenter
	seg.Init(runes)
	// UAX #14 breaks between a space and a combining mark, which are one
	// grapheme.
	bounds := Graphemes(s)
	var out []int
	at := 0
	for it := seg.LineIterator(); it.Next(); {
		if at += len(it.Line().Text); at < len(starts) {
			if _, ok := slices.BinarySearch(bounds, starts[at]); ok {
				out = append(out, starts[at])
			}
		}
	}
	return out
}

// LineBreaks implements the optional line breaking of a UI shaper.
func (*Shaper) LineBreaks(s string) []int { return LineBreaks(s) }
