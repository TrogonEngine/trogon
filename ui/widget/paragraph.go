package widget

import (
	"image"
	"image/color"
)

// ParagraphShaper lays text out in lines with fonts of the host's own, such
// as a game engine's text module with the fonts a game registers. A text
// widget given one measures, wraps and paints its text through it instead of
// the canvas; see primitives.TextWidget.Shaper.
//
// Paragraph is called on every layout and draw, so it should keep what it
// laid out and return it again, allocating nothing, for the same text and
// options. Values it returns must be comparable: a widget compares them to
// know whether to paint again.
type ParagraphShaper interface {
	Paragraph(text string, o ParagraphOptions) TextParagraph
}

// ParagraphOptions say how a [ParagraphShaper] lays out text. Lengths are in
// the layout's units.
type ParagraphOptions struct {
	// Family is a font family of the shaper, or "" for its default.
	Family string
	// Weight is the CSS weight, 1 to 1000. 0 is 400.
	Weight int
	Italic bool
	Size   float64
	// MaxWidth wraps lines longer than it. 0 breaks lines only at newlines.
	MaxWidth float64
	// MaxLines keeps the first lines; 0 keeps all. If it drops text, the
	// last line ends in Ellipsis, unless that is "".
	MaxLines int
	Ellipsis string
	// LineHeight is the distance between baselines as a multiple of Size.
	// 0 takes the font's own.
	LineHeight float64
	// Align places the lines in the box: MaxWidth wide, or as wide as the
	// widest line without it.
	Align TextAlign
	// Direction is that of the paragraphs. [ReadingAuto] takes each one's
	// from its first letter that has one.
	Direction ReadingDirection
}

// TextParagraph is text a [ParagraphShaper] laid out. It is read-only.
type TextParagraph interface {
	// Size is the width of the widest line and the height of all lines.
	Size() (width, height float64)
	// Truncated reports that MaxLines dropped text.
	Truncated() bool
	// Lines is the number of lines.
	Lines() int
	// Render draws the paragraph into a new w × h image with the top left of
	// its box at x, y.
	Render(w, h int, x, y float64, c color.Color) *image.RGBA
}
