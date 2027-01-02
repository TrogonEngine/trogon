// Package textmetrics provides text-to-pixel coordinate mapping for text
// editing widgets. It is the single source of truth for cursor positioning,
// selection highlighting, and mouse-click-to-rune conversion.
//
// Positions come from [widget.TextCaretPositioner] when the canvas implements
// it, so the caret sits where the renderer actually puts each glyph, and fall
// back to [widget.Canvas.MeasureText] on the prefix otherwise. Both replace
// the approximate charWidthRatio constants that were previously hardcoded in
// individual theme painters.
//
// This package is INTERNAL — not part of the public API. Widget implementations
// (TextField, future Editor) use it; theme painters do not.
package textmetrics

import (
	"math"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/internal/bidi"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Metrics provides text measurement for a specific canvas and font size.
//
// A Metrics value memoizes the caret offsets of the last string it was asked
// about, so one paint measures the text once rather than once per cursor,
// selection edge and hit test.
//
// Text whose characters are not all shown in the order they are written, such
// as Hebrew or Arabic mixed with Latin, is laid out with the boxes of
// [widget.TextBoxPositioner] when the canvas has it. The caret then stands
// at the edge of the character it is before, selections can have several
// rectangles, and a click finds the character under it. Positions are still
// rune indexes in the order the text is written.
type Metrics struct {
	Canvas   widget.Canvas
	FontSize float32
	// Direction is that of the paragraph. The zero value takes it from the
	// first letter that has one.
	Direction widget.ReadingDirection

	// cachedOffsets holds the caret offsets of cachedText at cachedSize.
	// A nil slice means nothing has been measured yet.
	cachedOffsets []float32
	cachedText    string
	cachedSize    float32

	// The layout of text that mixes directions, for cachedBoxText.
	cachedBoxes   []widget.RuneBox
	cachedWidth   float32
	cachedRTL     bool
	cachedBoxText string
	cachedBoxSize float32
	cachedBoxDir  widget.ReadingDirection
}

// boxes returns the layout of displayText if it is reordered for its
// directions and the canvas can say where its characters are.
func (m *Metrics) boxes(displayText string) (boxes []widget.RuneBox, width float32, rtl, ok bool) {
	bp, can := m.Canvas.(widget.TextBoxPositioner)
	if !can || m.Direction != widget.RightToLeft && !bidi.Needed(displayText) {
		return nil, 0, false, false
	}
	if m.cachedBoxes == nil || m.cachedBoxText != displayText || m.cachedBoxSize != m.FontSize || m.cachedBoxDir != m.Direction {
		boxes, width, rtl := bp.RuneBoxes(displayText, widget.TextStyle{FontSize: m.FontSize, Direction: m.Direction})
		if boxes == nil {
			boxes = []widget.RuneBox{}
		}
		m.cachedBoxes, m.cachedWidth, m.cachedRTL = boxes, width, rtl
		m.cachedBoxText, m.cachedBoxSize, m.cachedBoxDir = displayText, m.FontSize, m.Direction
	}
	return m.cachedBoxes, m.cachedWidth, m.cachedRTL, true
}

// IsRTL reports whether the paragraph of displayText is right to left, so
// that it starts at the right.
func (m *Metrics) IsRTL(displayText string) bool {
	if _, _, rtl, ok := m.boxes(displayText); ok {
		return rtl
	}
	switch m.Direction {
	case widget.RightToLeft:
		return true
	case widget.LeftToRight:
		return false
	}
	return bidi.FirstStrong(displayText) == bidi.RightToLeft
}

// leading returns the edge of a box that the caret before it stands at.
func leading(b widget.RuneBox) float32 {
	if b.RTL {
		return b.Right
	}
	return b.Left
}

// trailing returns the edge of a box that the caret after it stands at.
func trailing(b widget.RuneBox) float32 {
	if b.RTL {
		return b.Left
	}
	return b.Right
}

// caretX returns where the caret before rune i stands. Between two runs of
// different directions the position has two places: it is at the end of the
// run in the paragraph's direction when the character before it is one,
// which is where the user has been typing, and else at the start of the
// character after it.
func caretX(boxes []widget.RuneBox, rtl bool, i int) float32 {
	n := len(boxes)
	switch {
	case n == 0:
		return 0
	case i <= 0:
		return leading(boxes[0])
	case i >= n:
		return trailing(boxes[n-1])
	}
	prev, cur := boxes[i-1], boxes[i]
	if prev.RTL == rtl && cur.RTL != rtl {
		return trailing(prev)
	}
	return leading(cur)
}

// CaretOffsets returns the caret offset, in pixels from the text origin,
// before each rune of displayText, plus a final entry after the last rune.
//
// The canvas supplies them when it implements [widget.TextCaretPositioner];
// that path shapes the whole string, so a kerning pair or ligature spanning
// the caret is accounted for exactly as the renderer draws it. Otherwise each
// offset is the measured width of the prefix before it, which is all a canvas
// exposing only [widget.Canvas.MeasureText] can offer.
func (m *Metrics) CaretOffsets(displayText string) []float32 {
	if m.cachedOffsets != nil && m.cachedText == displayText && m.cachedSize == m.FontSize {
		return m.cachedOffsets
	}

	var offsets []float32
	if cp, ok := m.Canvas.(widget.TextCaretPositioner); ok {
		offsets = cp.CaretOffsets(displayText, m.FontSize, false)
	} else {
		runes := []rune(displayText)
		offsets = make([]float32, len(runes)+1)
		for i := 1; i <= len(runes); i++ {
			offsets[i] = m.Canvas.MeasureText(string(runes[:i]), m.FontSize, false)
		}
	}

	m.cachedOffsets = offsets
	m.cachedText = displayText
	m.cachedSize = m.FontSize
	return offsets
}

// CaretOffset returns the caret offset, in pixels from the text origin, before
// the rune at runePos. runePos is clamped to the text.
func (m *Metrics) CaretOffset(displayText string, runePos int) float32 {
	if boxes, _, rtl, ok := m.boxes(displayText); ok {
		return caretX(boxes, rtl, runePos)
	}
	offsets := m.CaretOffsets(displayText)
	if runePos < 0 {
		runePos = 0
	}
	if runePos >= len(offsets) {
		runePos = len(offsets) - 1
	}
	return offsets[runePos]
}

// TextWidth returns the advance width of displayText as the renderer lays it
// out, which is the caret offset past the last rune.
func (m *Metrics) TextWidth(displayText string) float32 {
	if _, width, _, ok := m.boxes(displayText); ok {
		return width
	}
	offsets := m.CaretOffsets(displayText)
	return offsets[len(offsets)-1]
}

// CursorX returns the X coordinate for a cursor at the given rune position
// within the content rect.
//
// The base X is rounded to match DrawText's pixel-grid rounding (math.Round),
// ensuring the cursor aligns with the rendered text origin.
func (m *Metrics) CursorX(contentRect geometry.Rect, displayText string, runePos int) float32 {
	baseX := float32(math.Round(float64(contentRect.Min.X)))
	return baseX + m.CaretOffset(displayText, runePos)
}

// RuneIndexFromX converts an X coordinate to a rune index (for hit-testing).
// Returns the rune position closest to the given X within the content rect.
//
// The base X is rounded to match DrawText's pixel-grid rounding.
func (m *Metrics) RuneIndexFromX(contentRect geometry.Rect, displayText string, x float32) int {
	baseX := float32(math.Round(float64(contentRect.Min.X)))
	localX := x - baseX
	if boxes, _, _, ok := m.boxes(displayText); ok {
		return indexAt(boxes, localX)
	}
	if localX <= 0 {
		return 0
	}

	offsets := m.CaretOffsets(displayText)
	for i := 1; i < len(offsets); i++ {
		if offsets[i] <= localX {
			continue
		}
		if localX-offsets[i-1] < offsets[i]-localX {
			return i - 1
		}
		return i
	}
	return len(offsets) - 1
}

// caretHeightOffset is the amount by which the cursor is inset on each side
// relative to the full line height. This matches Flutter's _kCaretHeightOffset
// constant, making the cursor 2px shorter on top and bottom for a cleaner look.
const caretHeightOffset float32 = 2.0

// CursorRect returns the cursor line rectangle for the given rune position.
// Height is based on fontSize * lineHeightRatio minus caretHeightOffset on
// each side (Flutter _kCaretHeightOffset pattern), vertically centered in
// contentRect.
func (m *Metrics) CursorRect(contentRect geometry.Rect, displayText string, runePos int, cursorWidth float32) geometry.Rect {
	x := m.CursorX(contentRect, displayText, runePos)
	lineHeight := m.FontSize * 1.4
	centerY := (contentRect.Min.Y + contentRect.Max.Y) / 2
	top := centerY - lineHeight/2 + caretHeightOffset
	bottom := centerY + lineHeight/2 - caretHeightOffset
	return geometry.NewRect(x, top, cursorWidth, bottom-top)
}

// indexAt returns the rune position nearest to x among the boxes: before
// the character under x if x is in the half of it where it starts, and else
// after it.
func indexAt(boxes []widget.RuneBox, x float32) int {
	if len(boxes) == 0 {
		return 0
	}
	leftmost, rightmost := 0, 0
	for i, b := range boxes {
		if x >= b.Left && x < b.Right {
			before := x < (b.Left+b.Right)/2
			if b.RTL {
				before = !before
			}
			if before {
				return i
			}
			return i + 1
		}
		if b.Left < boxes[leftmost].Left {
			leftmost = i
		}
		if b.Right >= boxes[rightmost].Right {
			rightmost = i
		}
	}
	if x < boxes[leftmost].Left {
		if boxes[leftmost].RTL {
			return leftmost + 1
		}
		return leftmost
	}
	if boxes[rightmost].RTL {
		return rightmost
	}
	return rightmost + 1
}

// SelectionRects appends to out[:0] the rectangles that highlight the
// selection of the runes [start, end), from left to right, and returns it.
// Text that mixes directions can need several: the characters of a
// selection are next to each other in the order they are written, but not
// always where they are shown. Each spans the full content rect height.
func (m *Metrics) SelectionRects(contentRect geometry.Rect, displayText string, start, end int, out []geometry.Rect) []geometry.Rect {
	out = out[:0]
	if start > end {
		start, end = end, start
	}
	boxes, _, _, ok := m.boxes(displayText)
	if !ok {
		if start == end {
			return out
		}
		return append(out, m.SelectionRect(contentRect, displayText, start, end))
	}
	start, end = max(0, start), min(len(boxes), end)
	baseX := float32(math.Round(float64(contentRect.Min.X)))
	for i := start; i < end; i++ {
		b := boxes[i]
		if b.Right <= b.Left {
			continue
		}
		r := geometry.Rect{
			Min: geometry.Pt(baseX+b.Left, contentRect.Min.Y),
			Max: geometry.Pt(min(baseX+b.Right, contentRect.Max.X), contentRect.Max.Y),
		}
		out = append(out, r)
	}
	sortRects(out)
	merged := out[:0]
	for _, r := range out {
		if n := len(merged); n > 0 && r.Min.X <= merged[n-1].Max.X+0.5 {
			merged[n-1].Max.X = max(merged[n-1].Max.X, r.Max.X)
			continue
		}
		merged = append(merged, r)
	}
	return merged
}

// sortRects sorts rectangles by their left edge.
func sortRects(rs []geometry.Rect) {
	for i := 1; i < len(rs); i++ {
		for j := i; j > 0 && rs[j].Min.X < rs[j-1].Min.X; j-- {
			rs[j], rs[j-1] = rs[j-1], rs[j]
		}
	}
}

// SelectionRect returns the selection highlight rectangle for the given
// rune range [start, end). Vertically spans the full content rect height.
// For text that mixes directions it is the one that holds all of
// [Metrics.SelectionRects].
func (m *Metrics) SelectionRect(contentRect geometry.Rect, displayText string, start, end int) geometry.Rect {
	if start > end {
		start, end = end, start
	}
	if _, _, _, ok := m.boxes(displayText); ok {
		var all geometry.Rect
		for i, r := range m.SelectionRects(contentRect, displayText, start, end, nil) {
			if i == 0 {
				all = r
			} else {
				all = all.Union(r)
			}
		}
		return all
	}
	x1 := m.CursorX(contentRect, displayText, start)
	x2 := m.CursorX(contentRect, displayText, end)
	if x2 > contentRect.Max.X {
		x2 = contentRect.Max.X
	}
	return geometry.Rect{
		Min: geometry.Pt(x1, contentRect.Min.Y),
		Max: geometry.Pt(x2, contentRect.Max.Y),
	}
}
