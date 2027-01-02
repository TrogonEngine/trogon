package primitives

// relayout sets a property that layout reads. If the value changes, the
// widget asks for a new layout and to be drawn again.
func relayout[T comparable](w interface {
	MarkNeedsLayout()
	SetNeedsRedraw(bool)
}, field *T, v T) {
	if *field != v {
		*field = v
		w.SetNeedsRedraw(true)
		w.MarkNeedsLayout()
	}
}

// repaint sets a property that only drawing reads. If the value changes, the
// widget asks to be drawn again.
func repaint[T comparable](w interface{ SetNeedsRedraw(bool) }, field *T, v T) {
	if *field != v {
		*field = v
		w.SetNeedsRedraw(true)
	}
}
