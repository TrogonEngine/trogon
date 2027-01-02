package widget

// HoverWatcher is a widget that is told when the pointer comes into it or leaves
// it, also if another widget inside is under the pointer. The events MouseEnter
// and MouseLeave go to the innermost widget only.
type HoverWatcher interface {
	Widget

	// HoverChanged is called after the events of the innermost widget.
	HoverChanged(ctx Context, inside bool)
}
