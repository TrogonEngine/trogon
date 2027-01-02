package widget

import "fmt"

// Flex says how a widget's size along one axis follows the space it gets.
// Containers read it to share space: widgets that fill get what the others
// leave, and when space runs short the shrinking ones give way.
type Flex uint8

const (
	// FlexShrink is a size of its own that can get smaller, such as text
	// that wraps. It is what containers assume of a widget that is not a
	// [Flexer].
	FlexShrink Flex = iota
	// FlexRigid is a size of its own that must not get smaller, such as a
	// button.
	FlexRigid
	// FlexFill is no size of its own: the widget takes the space there is,
	// such as a list.
	FlexFill
)

// Flexer is implemented by widgets that are not [FlexShrink] on both axes.
type Flexer interface {
	LayoutFlex(horizontal bool) Flex
}

// LayoutFlexOf returns how a widget's width or height follows the space it
// gets. Containers depend on their children, so the answer is kept until
// something in the widget needs a new layout.
func LayoutFlexOf(w Widget, horizontal bool) Flex {
	f, ok := w.(Flexer)
	if !ok {
		return FlexShrink
	}
	c, ok := w.(interface {
		flexLookup(horizontal bool) (Flex, bool)
		flexStore(horizontal bool, f Flex)
	})
	if !ok {
		return f.LayoutFlex(horizontal)
	}
	if known, ok := c.flexLookup(horizontal); ok {
		return known
	}
	flex := f.LayoutFlex(horizontal)
	c.flexStore(horizontal, flex)
	return flex
}

// LayoutProblem is a place where widgets do not fit. It is not an error:
// the layout goes on and the widgets overlap, leave their container or
// have no room. Tools show it to whoever designs the screen.
type LayoutProblem struct {
	Widget     Widget // the container
	Child      Widget // what does not fit
	Kind       LayoutProblemKind
	Horizontal bool
	Need, Have float32 // logical pixels
}

// String describes the problem for the author of a layout.
func (p LayoutProblem) String() string {
	side := "high"
	if p.Horizontal {
		side = "wide"
	}
	switch p.Kind {
	case ProblemEndless:
		return "fills a space without end, so it only gets its own size"
	case ProblemTextCut:
		return "has no room for all of its text"
	}
	return fmt.Sprintf("needs to be %.0f %s and has %.0f", p.Need, side, p.Have)
}

// LayoutProblemKind is what is wrong.
type LayoutProblemKind uint8

const (
	// ProblemOverflow is content that is larger than its container.
	ProblemOverflow LayoutProblemKind = iota + 1
	// ProblemSqueezed is a filling widget with less space than its minimum,
	// or with none.
	ProblemSqueezed
	// ProblemEndless is a filling widget where nothing limits the space,
	// such as a list in the direction a scroll view scrolls.
	ProblemEndless
	// ProblemTextCut is a text that is cut off, without "..." at its end.
	ProblemTextCut
)

func (k LayoutProblemKind) String() string {
	switch k {
	case ProblemOverflow:
		return "overflow"
	case ProblemSqueezed:
		return "squeezed"
	case ProblemEndless:
		return "endless"
	case ProblemTextCut:
		return "text cut"
	}
	return unknownStr
}

// LayoutProblems returns what does not fit in w and everything inside it,
// as of the last layout. Hidden widgets are left out.
func LayoutProblems(w Widget) []LayoutProblem {
	var all []LayoutProblem
	var walk func(Widget)
	walk = func(w Widget) {
		if v, ok := w.(interface{ IsVisible() bool }); w == nil || ok && !v.IsVisible() {
			return
		}
		if p, ok := w.(interface{ LayoutProblems() []LayoutProblem }); ok {
			all = append(all, p.LayoutProblems()...)
		}
		for _, c := range w.Children() {
			walk(c)
		}
	}
	walk(w)
	return all
}
