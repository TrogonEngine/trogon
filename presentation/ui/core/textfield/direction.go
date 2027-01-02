package textfield

import (
	"github.com/trogonengine/trogon/presentation/ui/internal/bidi"
	"github.com/trogonengine/trogon/presentation/ui/internal/textmetrics"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// DirectionOpt sets the direction of the field's text. The default,
// [widget.ReadingAuto], takes it from the first letter that has one, so a
// field shows Hebrew or Arabic from the right and Latin from the left, and
// an empty field starts where its layout does ([widget.LayoutDirectionOf]).
//
// Characters are shown in the order of the Unicode Bidirectional Algorithm.
// The caret moves through the text in the order it is written, and stands
// at the edge of the character it is before, so in text that mixes
// directions it can jump across a run of the other direction. In a right-to-
// left paragraph the left arrow key goes on to the next character.
func DirectionOpt(d widget.ReadingDirection) Option {
	return func(c *config) {
		c.direction = d
	}
}

// startsRight reports whether the text of the field starts at its right
// edge: its paragraph is right to left, or it has no letters and the layout
// is.
func (w *Widget) startsRight(ctx widget.Context, tm *textmetrics.Metrics, displayText string) bool {
	if tm.IsRTL(displayText) {
		return true
	}
	return w.cfg.direction == widget.ReadingAuto && bidi.FirstStrong(displayText) == bidi.Auto &&
		ctx != nil && widget.LayoutDirectionOf(ctx).IsRTL()
}

// readsRight reports whether the paragraph of the field's text is right to
// left. The arrow keys then move the caret the other way through the text,
// so that the left one goes on to the next character, which is shown left of
// the one before.
func (w *Widget) readsRight() bool {
	switch w.cfg.direction {
	case widget.RightToLeft:
		return true
	case widget.LeftToRight:
		return false
	}
	return bidi.FirstStrong(w.resolvedText()) == bidi.RightToLeft
}
