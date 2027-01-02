package render

import (
	"sort"
	"strings"
	"unicode"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/internal/grapheme"
)

// widthSlack is how far, in logical pixels, a line may exceed the available
// width and still count as fitting. Parents snap and pad the sizes their
// children report, and losing half a pixel that way must not push a word out.
const widthSlack float32 = 0.5

const ellipsis = "..."

// TextBlock is text broken into lines by [TextMeasurer.Break].
type TextBlock struct {
	Lines []string
	// Width is the width of the widest line, or the available width when a
	// line had to be wrapped to it.
	Width float32
	// Truncated reports that some text does not fit: there were more lines
	// than allowed, or a single unwrapped line is wider than the available
	// width.
	Truncated bool
}

// Break splits s into lines that fit maxWidth, at most maxLines of them if
// maxLines is positive.
//
// Newlines always end a line. A longer line is wrapped at spaces, which are
// dropped at the break, and a word that does not fit on a line of its own is
// split between grapheme clusters. Every line holds at least one cluster,
// however narrow maxWidth is. A maxWidth that is not positive or not finite
// leaves the width unbounded.
//
// A maxLines of 1 asks for single-line text, so that line is not wrapped and
// may be wider than maxWidth.
//
// Each line is measured on its own, the way it is painted, because a letter's
// shape and advance can change when its neighbor moves to the next line.
func (m TextMeasurer) Break(s string, maxWidth float32, maxLines int) TextBlock {
	bounded := maxWidth > 0 && maxWidth < geometry.Infinity
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")

	var b TextBlock
	for paragraph := range strings.SplitSeq(s, "\n") {
		if maxLines > 0 && len(b.Lines) == maxLines {
			b.Truncated = true
			break
		}
		width := m.Width(paragraph)
		b.Width = max(b.Width, width)
		switch {
		case !bounded || width <= maxWidth+widthSlack:
			b.Lines = append(b.Lines, paragraph)
		case maxLines == 1:
			b.Lines = append(b.Lines, paragraph)
			b.Truncated = true
		default:
			m.wrap(&b, paragraph, maxWidth+widthSlack, maxLines)
		}
	}
	if bounded {
		b.Width = min(b.Width, maxWidth)
	}
	return b
}

// wrap appends the lines of one paragraph to b.
func (m TextMeasurer) wrap(b *TextBlock, paragraph string, limit float32, maxLines int) {
	runes := []rune(paragraph)
	offsets := m.caretOffsets(paragraph)
	for start := 0; start < len(runes); {
		if maxLines > 0 && len(b.Lines) == maxLines {
			b.Truncated = true
			return
		}
		// The paragraph's own advances say roughly where the line ends, so
		// only a few candidates near there have to be measured.
		end := start + sort.Search(len(runes)-start, func(i int) bool {
			return offsets[start+i+1]-offsets[start] > limit
		})
		stop := m.lineEnd(runes, start, end, limit)
		b.Lines = append(b.Lines, string(runes[start:stop]))
		for start = stop; start < len(runes) && isBreakSpace(runes[start]); {
			start++
		}
	}
}

// lineEnd returns where the line that begins at start ends, looking back from
// end for the last word that fits, or else the last grapheme cluster.
func (m TextMeasurer) lineEnd(runes []rune, start, end int, limit float32) int {
	for i := end; i > start; i-- {
		wordEnd := (i == len(runes) || isBreakSpace(runes[i])) && !isBreakSpace(runes[i-1])
		if wordEnd && m.Width(string(runes[start:i])) <= limit {
			return i
		}
	}
	for i := end; i > start; i-- {
		if isGraphemeBoundary(runes, i) && m.Width(string(runes[start:i])) <= limit {
			return i
		}
	}
	first := start + 1
	for !isGraphemeBoundary(runes, first) {
		first++
	}
	return first
}

// Ellipsize appends "..." to a line whose text continues, dropping as many
// trailing grapheme clusters as it takes for the result to fit maxWidth.
func (m TextMeasurer) Ellipsize(line string, maxWidth float32) string {
	if maxWidth <= 0 || m.Width(line+ellipsis) <= maxWidth+widthSlack {
		return line + ellipsis
	}
	runes := []rune(line)
	offsets := m.caretOffsets(line)
	room := maxWidth + widthSlack - m.Width(ellipsis)
	end := sort.Search(len(runes), func(i int) bool { return offsets[i+1] > room })
	for ; end > 0; end-- {
		if !isGraphemeBoundary(runes, end) {
			continue
		}
		cut := strings.TrimRightFunc(string(runes[:end]), isBreakSpace) + ellipsis
		if m.Width(cut) <= maxWidth+widthSlack {
			return cut
		}
	}
	return ellipsis
}

// isBreakSpace reports whether a line may break at r. No-break spaces are
// spaces that must not.
func isBreakSpace(r rune) bool {
	switch r {
	case '\t', '\u200B': // zero width space
		return true
	case '\u00A0', '\u2007', '\u202F':
		return false
	}
	return unicode.Is(unicode.Zs, r)
}

// isGraphemeBoundary reports whether runes may be split before index i
// without separating a user-perceived character.
func isGraphemeBoundary(runes []rune, i int) bool { return grapheme.Boundary(runes, i) }

const zeroWidthJoiner = '\u200D'
