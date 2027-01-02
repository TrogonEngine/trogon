package ui

import (
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/widget"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

const speechSize = 21
const speechLeading = 26 // ceil(1.2 × 21)

// A break is the byte offset at which the second line starts; the spaces
// or newline before it are not drawn. Zero keeps the usual one-line row and its hit-test geometry.
type speechBreaks [len(ui.Panel{}.Items)]int

func (b *speechBreaks) extra(i int) int {
	if b[i] != 0 {
		return speechLeading
	}
	return 0
}

// lineBreaker is the part of a shaper that knows where each script may
// break a line (UAX #14): Japanese has no spaces, and a line of it may not
// start with closing punctuation or a small kana. The offsets are those at
// which a new line may start.
type lineBreaker interface{ LineBreaks(s string) []int }

// speechStarts returns where the second line of s may start. A shaper that
// cannot say breaks after spaces.
func speechStarts(sh ui.TextShaper, s string) []int {
	if b, ok := sh.(lineBreaker); ok && needsShaping(sh, s) {
		return b.LineBreaks(s)
	}
	var out []int
	for j, r := range s {
		if r == ' ' && j > 0 && j < len(s)-1 {
			out = append(out, j+1)
		}
	}
	return out
}

// speechLines returns the two lines of s around a break.
func speechLines(s string, at int) (first, second string) {
	return strings.TrimRight(s[:at], " \n"), s[at:]
}

func (b *speechBreaks) layout(sh ui.TextShaper, c widget.Canvas, items []ui.Item, width int) int {
	*b = speechBreaks{}
	measure := func(s string) int {
		return (lineMeasure{s, speechSize, false, 80}).width(sh, c)
	}
	var whole [len(b)]int
	for i, item := range items {
		if item.Kind != ui.RichText {
			continue
		}
		s := item.Text
		if j := strings.IndexByte(s, '\n'); j > 0 {
			b[i] = j + 1
			width = max(width, measure(s[:j]), measure(s[j+1:]))
			continue
		}
		whole[i] = measure(s)
		if whole[i] <= (width+1)&^1 {
			continue
		}
		// Balance the two runs. A long final word or pseudo-locale
		// suffix may require more room than the title and controls.
		best := whole[i]
		for _, at := range speechStarts(sh, s) {
			first, second := speechLines(s, at)
			if w := max(measure(first), measure(second)); w < best {
				best, b[i] = w, at
			}
		}
		width = max(width, best)
	}
	// Later rows can make an earlier soft break unnecessary.
	for i, w := range whole {
		if w != 0 && w <= (width+1)&^1 {
			b[i] = 0
		}
	}
	return width
}

func speechRow(sh ui.TextShaper, text string, split, width int, fg widget.Color) widget.Widget {
	line := func(s string) widget.Widget {
		return label(sh, s, speechSize, false, fg, float32(width-80))
	}
	row := func(height int, lines ...widget.Widget) widget.Widget {
		return primitives.VBox(lines...).Width(float32(width-48)).Height(float32(height)).PaddingXY(16, 9)
	}
	if split == 0 {
		return row(45, line(text))
	}
	first, second := speechLines(text, split)
	return row(45+speechLeading, line(first), line(second))
}
