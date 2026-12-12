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
