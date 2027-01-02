package game

import (
	"github.com/trogonengine/trogon/presentation/ui/core/gridview"
	"github.com/trogonengine/trogon/presentation/ui/core/listview"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Rows and tiles share a focus treatment. The check stays on the chosen
// item when the player moves focus to another control.
type choicePainter struct{ Skin }

func (p choicePainter) PaintDivider(c widget.Canvas, s listview.DividerState) {
	c.DrawRect(s.Bounds, p.Ink.WithAlpha(.13))
}

func (p choicePainter) PaintEmptyState(c widget.Canvas, b geometry.Rect) {
	c.DrawText("No items", b, 15, p.Ink.WithAlpha(.7), false, widget.TextAlignCenter)
}

func (p choicePainter) PaintItemBackground(c widget.Canvas, s listview.ItemPaintState) {
	if !s.Selected && !s.Bounds.IsEmpty() {
		back := p.Ground
		if p.Glassy { // the panel shows
			back = widget.ColorTransparent
		}
		if s.Hovered && !s.Disabled {
			back = p.Raised
		}
		c.DrawRect(s.Bounds, back)
	}
}

func (p choicePainter) PaintCellBackground(c widget.Canvas, s gridview.CellPaintState) {
	if s.Selected || s.Bounds.IsEmpty() {
		return
	}
	b := s.Bounds.Expand(-.5)
	back, line := p.Raised, p.Ink.WithAlpha(.2)
	switch {
	case s.Disabled:
		back, line = p.Ground, p.Ink.WithAlpha(.1)
	case s.Hovered:
		back, line = p.Raised.Lerp(p.Ink, .12), p.Ink.WithAlpha(.65)
	}
	c.DrawRoundRect(b, back, p.Corner)
	c.StrokeRoundRect(b, line, p.Corner, 1)
}

func (p Skin) choice(c widget.Canvas, b geometry.Rect, focused, disabled, tile bool) {
	if b.IsEmpty() {
		return
	}
	ink, fill := p.Good, p.Raised.Lerp(p.Good, .12)
	switch {
	case disabled:
		ink, fill = p.Ink.WithAlpha(.42), p.Raised
	case focused:
		ink, fill = p.Focus, p.Raised.Lerp(p.Focus, .11)
	}
	c.DrawRoundRect(b, fill, p.Corner)
	c.StrokeRoundRect(b.Expand(-1), ink, p.Corner, 2)
	if b.Width() >= 32 && b.Height() >= 20 && (!tile || b.Height() >= 48) {
		// The mark fits the trailing inset and leaves the label unobstructed.
		x, y := b.Max.X-14, b.Center().Y
		if tile {
			y = b.Min.Y + 11
		}
		c.DrawLine(geometry.Pt(x-5, y), geometry.Pt(x-1, y+4), ink, 2)
		c.DrawLine(geometry.Pt(x-1, y+4), geometry.Pt(x+6, y-4), ink, 2)
	}
}

// The selection methods have distinct state types in the two interfaces.
type listPainter struct{ choicePainter }
type gridPainter struct{ choicePainter }

func (p listPainter) PaintSelection(c widget.Canvas, s listview.ItemPaintState) {
	p.choice(c, s.Bounds, s.Focused, s.Disabled, false)
}
func (p gridPainter) PaintSelection(c widget.Canvas, s gridview.CellPaintState) {
	p.choice(c, s.Bounds, s.Focused, s.Disabled, true)
}
