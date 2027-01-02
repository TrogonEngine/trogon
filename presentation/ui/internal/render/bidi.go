package render

import (
	"sync"

	"github.com/trogonengine/canvas/text"
	"github.com/trogonengine/trogon/presentation/ui/internal/bidi"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Text that mixes directions, or is right to left, goes through the Unicode
// Bidirectional Algorithm: it is split into runs of one direction, which are
// put in the order they are shown and painted from left to right. Other text
// is painted as it always was, with no extra work or allocations.
//
// gg's built-in shaper shapes everything left to right. A right-to-left run
// is given to it with its grapheme clusters reversed and its brackets
// mirrored, so its letters come out in the right order, though Arabic ones
// are not joined. A custom shaper (text.SetShaper) gets the run as it is
// written; one that shapes right-to-left text, such as a HarfBuzz port,
// joins and mirrors it itself.

// lineRun is a run of a line that is painted in one face and one direction.
type lineRun struct {
	textRun        // the face, and the text given to the shaper
	start, end int // the runes of the line that it shows
	rtl        bool
	// visual holds, for each rune of text when it was reversed, the index of
	// the rune of the line that it shows. It is nil otherwise.
	visual []int
}

// bidiLine is a line of text split into the runs it is shown in, from left
// to right.
type bidiLine struct {
	runs []lineRun
	rtl  bool // the paragraph is right to left
}

var bidiParagraphs = sync.Pool{New: func() any { return new(bidi.Paragraph) }}

// needsBidi reports whether s, in a paragraph of direction dir, has to be
// reordered.
func needsBidi(s string, dir widget.ReadingDirection) bool {
	return dir == widget.RightToLeft || bidi.Needed(s)
}

// lineRuns returns the runs s is painted in, from left to right, and whether
// its paragraph is right to left.
func (f textFaces) lineRuns(s string) ([]textRun, bool) {
	if !needsBidi(s, f.dir) {
		return f.runs(s), false
	}
	line := f.bidiLine(s)
	runs := make([]textRun, len(line.runs))
	for i, r := range line.runs {
		runs[i] = r.textRun
	}
	return runs, line.rtl
}

// isRTL reports whether the paragraph of s is right to left.
func (f textFaces) isRTL(s string) bool {
	switch f.dir {
	case widget.RightToLeft:
		return true
	case widget.LeftToRight:
		return false
	}
	return bidi.FirstStrong(s) == bidi.RightToLeft
}

// bidiLine lays s out as one line.
func (f textFaces) bidiLine(s string) bidiLine {
	runes := []rune(s)
	p := bidiParagraphs.Get().(*bidi.Paragraph)
	defer bidiParagraphs.Put(p)

	dir := bidi.Auto
	switch f.dir {
	case widget.LeftToRight:
		dir = bidi.LeftToRight
	case widget.RightToLeft:
		dir = bidi.RightToLeft
	}
	line := bidiLine{rtl: p.Resolve(runes, dir).RTL()}
	levels := p.LineLevels(0, len(runes), nil)

	// The level runs, in the order they are written, then shown.
	type span struct{ start, end int }
	var spans []span
	var spanLevels []bidi.Level
	for i := range runes {
		if i == 0 || levels[i] != levels[i-1] {
			spans = append(spans, span{i, i})
			spanLevels = append(spanLevels, levels[i])
		}
		spans[len(spans)-1].end = i + 1
	}
	custom := customShaper()
	for _, k := range bidi.Reorder(spanLevels, nil) {
		sp, rtl := spans[k], spanLevels[k].RTL()
		faceRuns := f.runs(string(runes[sp.start:sp.end]))
		first := len(line.runs)
		start := sp.start
		for _, fr := range faceRuns {
			n := len([]rune(fr.text))
			run := lineRun{textRun: fr, start: start, end: start + n, rtl: rtl}
			if rtl && !custom {
				run.text, run.visual = reverseClusters(runes, start, start+n)
			}
			line.runs = append(line.runs, run)
			start += n
		}
		if rtl {
			for a, b := first, len(line.runs)-1; a < b; a, b = a+1, b-1 {
				line.runs[a], line.runs[b] = line.runs[b], line.runs[a]
			}
		}
	}
	return line
}

// reverseClusters returns the runes of line from start to end with their
// grapheme clusters in the opposite order and each mirrored, and for each
// rune of the result the index in line of the rune it shows.
func reverseClusters(line []rune, start, end int) (string, []int) {
	out := make([]rune, 0, end-start)
	visual := make([]int, 0, end-start)
	for stop := end; stop > start; {
		first := stop - 1
		for first > start && !isGraphemeBoundary(line[:end], first) {
			first--
		}
		for i := first; i < stop; i++ {
			out = append(out, bidi.Mirror(line[i]))
			visual = append(visual, i)
		}
		stop = first
	}
	return string(out), visual
}

// runeBoxes returns where each rune of s is shown on one line, from the left
// edge of the line, the width of the line, and whether its paragraph is
// right to left. Advances are those of the shaped runs, as in
// [textFaces.caretOffsets].
func (f textFaces) runeBoxes(s string) ([]widget.RuneBox, float32, bool) {
	n := len([]rune(s))
	boxes := make([]widget.RuneBox, n)
	if f.face == nil || n == 0 || !needsBidi(s, f.dir) {
		offsets := f.caretOffsets(s)
		for i := range boxes {
			boxes[i] = widget.RuneBox{Left: offsets[i], Right: offsets[i+1]}
		}
		return boxes, offsets[n], f.face == nil && f.isRTL(s)
	}

	line := f.bidiLine(s)
	var x float32
	for _, run := range line.runs {
		offsets := caretOffsets(run.face, run.text, float32(f.size))
		width := offsets[len(offsets)-1]
		switch {
		case run.visual != nil:
			for j, i := range run.visual {
				boxes[i] = widget.RuneBox{Left: x + offsets[j], Right: x + offsets[j+1], RTL: true}
			}
		case run.rtl && shapesBackward(run.textRun):
			for k := range run.end - run.start {
				boxes[run.start+k] = widget.RuneBox{Left: x + width - offsets[k+1], Right: x + width - offsets[k], RTL: true}
			}
		default:
			for k := range run.end - run.start {
				boxes[run.start+k] = widget.RuneBox{Left: x + offsets[k], Right: x + offsets[k+1], RTL: run.rtl}
			}
		}
		x += width
	}
	return boxes, x, line.rtl
}

// shapesBackward reports whether the shaper puts the first character of a run
// at its right end, as one does that shapes right-to-left text.
func shapesBackward(run textRun) bool {
	glyphs := text.Shape(run.text, run.face)
	return len(glyphs) > 1 && glyphs[0].Cluster > glyphs[len(glyphs)-1].Cluster
}
