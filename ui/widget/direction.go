package widget

// ReadingDirection is the direction a text, or a whole layout, is read in.
type ReadingDirection uint8

const (
	// ReadingAuto takes the direction from what is around: for a paragraph
	// of text its first letter that has a direction, and for a layout the
	// one of its window, which is left to right unless the program sets
	// another with [SetLayoutDirection].
	ReadingAuto ReadingDirection = iota

	// LeftToRight is the direction of Latin, Cyrillic or Greek text.
	LeftToRight

	// RightToLeft is the direction of Arabic, Hebrew, Persian or Urdu text.
	// A layout in this direction is mirrored: the first child of a row is at
	// its right, and start padding and alignment are on the right.
	RightToLeft
)

var readingDirectionNames = [...]string{
	ReadingAuto: "Auto",
	LeftToRight: "LeftToRight",
	RightToLeft: "RightToLeft",
}

// String returns the name of the direction.
func (d ReadingDirection) String() string {
	if int(d) < len(readingDirectionNames) {
		return readingDirectionNames[d]
	}
	return unknownStr
}

// Or returns d, or def if d is [ReadingAuto].
func (d ReadingDirection) Or(def ReadingDirection) ReadingDirection {
	if d == ReadingAuto {
		return def
	}
	return d
}

// IsRTL reports whether d is [RightToLeft].
func (d ReadingDirection) IsRTL() bool { return d == RightToLeft }

type layoutDirectionKey struct{}

// LayoutDirectionOf returns the direction of the layout under ctx:
// [LeftToRight] or [RightToLeft]. A scope such as primitives.DirectionScope
// can set it for a part of a window, and [SetLayoutDirection] for all of
// it. A window's direction is left to right unless set.
func LayoutDirectionOf(ctx Context) ReadingDirection {
	if p, ok := ctx.(ValueProvider); ok {
		if d, ok := p.Value(layoutDirectionKey{}).(ReadingDirection); ok && d != ReadingAuto {
			return d
		}
	}
	return LeftToRight
}

// SetLayoutDirection sets the direction of the layout of a window, such as
// to [RightToLeft] for a program in Arabic. Lay the window out again after
// changing it.
func SetLayoutDirection(ctx *ContextImpl, d ReadingDirection) {
	ctx.SetValue(layoutDirectionKey{}, d)
}

// LayoutDirectionValue returns the key and value that a context which
// overrides [ValueProvider] returns for a layout direction, for scopes in
// other packages.
func LayoutDirectionValue(d ReadingDirection) (key, value any) {
	return layoutDirectionKey{}, d
}

// RuneBox is where a character of a line of text is shown, in logical pixels
// from the left edge of the line.
type RuneBox struct {
	Left, Right float32
	// RTL reports that the character is shown right to left, so that the
	// caret before it is at its right edge.
	RTL bool
}

// TextBoxPositioner is an optional interface for canvases that lay out text
// which mixes directions. Characters of such text are not shown in the order
// they are written, so a single offset for the caret before each character
// says too little: the caret, a selection and a click each need to know
// where every character went.
//
// Use type assertion to check availability:
//
//	if bp, ok := canvas.(widget.TextBoxPositioner); ok {
//	    boxes, width, rtl := bp.RuneBoxes("abc שלום", style)
//	}
type TextBoxPositioner interface {
	// RuneBoxes returns the box of each rune of text, shown as one line with
	// style, the width of the line and whether its paragraph is right to
	// left. Characters that are not shown, such as direction marks, have an
	// empty box next to their neighbors.
	RuneBoxes(text string, style TextStyle) (boxes []RuneBox, width float32, rtl bool)
}
