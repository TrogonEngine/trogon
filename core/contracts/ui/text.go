package ui

import (
	"image"
	"image/color"
)

// TextShaper lays out the text that the UI toolkit's own text path draws
// wrongly: right-to-left scripts, bidi controls, combining marks and Indic
// scripts (decision 0021). plugins/text/shape implements it, and the cmd
// composition roots install it into plugins/ui.
type TextShaper interface {
	// NeedsShaping reports whether s must take the shaped path. For any
	// other string the UI keeps its own text widgets and pixels.
	NeedsShaping(s string) bool
	// Layout shapes s as one line at a pixel size.
	Layout(s string, size float64, bold bool) TextLine
}

// TextLine is one shaped line. X coordinates start at the left edge of
// its visual extent, whatever the direction. Offsets are UTF-8 byte
// offsets into the laid-out string.
type TextLine interface {
	// Width is the advance of the whole line.
	Width() float64
	// RTL reports a right-to-left paragraph direction.
	RTL() bool
	// Box returns the ascent and descent of the line box, which the
	// toolkit's own text is centred with, and the ink ascent and descent,
	// which also cover taller fallback faces.
	Box() (ascent, descent, inkAscent, inkDescent float64)
	// CaretX is the x of a caret at a grapheme boundary.
	CaretX(offset int) float64
	// Selection returns the visual x intervals covering [a, b), left to
	// right.
	Selection(a, b int) [][2]float64
	// Render draws the line into a new w × h image with its left edge at
	// x and its baseline at y.
	Render(w, h int, x, y float64, c color.Color) *image.RGBA
}

// TextFont selects a face of a family the game registered ([TextFonts]).
type TextFont struct {
	// Family is a registered family, or "" for the default one.
	Family string
	// Weight is the CSS weight, 1 to 1000. 0 means 400 (regular).
	Weight int
	// Italic asks for an italic face. The upright one serves without it.
	Italic bool
}

// TextAlign places the lines of a paragraph across its width. Start and
// end follow the paragraph's direction.
type TextAlign uint8

const (
	TextAlignStart TextAlign = iota
	TextAlignCenter
	TextAlignEnd
	TextAlignLeft
	TextAlignRight
)

// TextDirection is the base direction of a paragraph.
type TextDirection uint8

const (
	// TextDirAuto takes the direction of each paragraph from its first
	// strong character.
	TextDirAuto TextDirection = iota
	TextDirLTR
	TextDirRTL
)

// TextOptions say how [FontShaper.Paragraph] lays out text. Lengths are in
// pixels.
type TextOptions struct {
	Font TextFont
	Size float64
	// MaxWidth wraps lines longer than it at break opportunities, and a
	// word longer than a line between graphemes. 0 does not wrap.
	MaxWidth float64
	// MaxLines keeps the first lines; 0 keeps all. When it drops text, the
	// last line ends with Ellipsis, shortened to fit MaxWidth.
	MaxLines int
	Ellipsis string
	// LineHeight is the distance between baselines as a multiple of Size;
	// 0 takes the font's line box. Spacing is added between lines.
	LineHeight, Spacing float64
	Align               TextAlign
	Direction           TextDirection
}

// TextParagraph is text laid out in lines. The shaper may share it between
// callers that lay out the same text with the same options: it is
// read-only.
type TextParagraph interface {
	// Size is the width of the widest line and the height from the top of
	// the first line box to the bottom of the last.
	Size() (width, height float64)
	// Truncated reports that MaxLines dropped text.
	Truncated() bool
	// Lines is the number of lines.
	Lines() int
	// Line returns line i, from the top.
	Line(i int) TextParagraphLine
	// Render draws the paragraph into a new w × h image with the top left
	// of its box at x, y. The box is MaxWidth wide, or as wide as the
	// widest line without it.
	Render(w, h int, x, y float64, c color.Color) *image.RGBA
}

// TextParagraphLine is one line of a [TextParagraph].
type TextParagraphLine struct {
	Line TextLine
	// X is the left edge of the line and Baseline its baseline, from the
	// top left of the paragraph's box.
	X, Baseline float64
	// Start and End are the byte offsets of the line's text in the
	// paragraph's, without the spaces at a wrap and the hard break.
	Start, End int
}

// FontShaper is a [TextShaper] that also lays out text in the game's own
// fonts and in wrapped paragraphs.
type FontShaper interface {
	TextShaper
	// LayoutFont shapes s as one line in font f at a pixel size.
	LayoutFont(s string, size float64, f TextFont) TextLine
	// Paragraph lays out s in lines. Hard breaks are "\n", "\r\n", "\r",
	// U+0085, U+001C to U+001E, U+2028 and U+2029. Laying out the same text
	// with the same options again is cheap.
	Paragraph(s string, o TextOptions) TextParagraph
}

// TextFonts is the set of font families a game registers at start-up,
// which a [FontShaper] lays text out with.
type TextFonts interface {
	// Register adds the fonts in data, a TrueType or OpenType font or
	// collection, to family, with the weight and style each font names.
	// A face with the weight and style of one already there replaces it.
	Register(family string, data []byte) error
	// SetDefault makes a registered family the one for text without a
	// family; "" goes back to the built-in faces.
	SetDefault(family string) error
}
