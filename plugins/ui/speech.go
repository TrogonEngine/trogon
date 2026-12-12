package ui

import (
	"strings"

	"github.com/gogpu/ui/primitives"
	"github.com/gogpu/ui/widget"

	"github.com/trogonengine/trogon/contracts/ui"
)

const speechSize = 21
const speechLeading = 26 // ceil(1.2 × 21)

// A break is the byte offset of the space or newline separating two
// lines. Zero keeps the usual one-line row and its hit-test geometry.
type speechBreaks [len(ui.Panel{}.Items)]int

func (b *speechBreaks) extra(i int) int {
	if b[i] != 0 {
		return speechLeading
	}
	return 0
}

func (b *speechBreaks) layout(c widget.Canvas, items []ui.Item, width int) int {
	*b = speechBreaks{}
	measure := func(s string) int {
		return (lineMeasure{s, speechSize, false, 80}).width(c)
	}
	var whole [len(b)]int
	for i, item := range items {
		if item.Kind != ui.RichText {
			continue
		}
		s := item.Text
		if j := strings.IndexByte(s, '\n'); j > 0 {
			b[i] = j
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
		for j, r := range s {
			if r != ' ' || j == 0 || j == len(s)-1 {
				continue
			}
			if w := max(measure(s[:j]), measure(s[j+1:])); w < best {
				best, b[i] = w, j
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

func speechRow(text string, split, width int, fg widget.Color) widget.Widget {
	line := func(s string) widget.Widget {
		return primitives.Text(s).MaxLines(1).FontSize(speechSize).Color(fg)
	}
	row := func(height int, lines ...widget.Widget) widget.Widget {
		return primitives.VBox(lines...).Width(float32(width-48)).Height(float32(height)).PaddingXY(16, 9)
	}
	if split == 0 {
		return row(45, line(text))
	}
	return row(45+speechLeading, line(text[:split]), line(text[split+1:]))
}
