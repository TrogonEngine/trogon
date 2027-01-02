package primitives

import (
	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// ExpandedWidget wraps a widget to indicate it should fill all remaining space
// in a [BoxWidget] layout (HBox/VBox). Without Expanded, children take only
// their intrinsic size. With Expanded, the child receives all space left
// after its siblings are measured.
//
// Usage:
//
//	primitives.HBox(
//	    leftPanel.Width(56),           // fixed 56px
//	    primitives.Expanded(editor),   // fills remaining
//	    rightPanel.Width(40),          // fixed 40px
//	)
//
// Multiple Expanded children in the same BoxWidget split the remaining space
// by their [ExpandedWidget.Flex] weight, equally by default:
//
//	primitives.HBox(
//	    primitives.Expanded(list),             // a third of remaining
//	    primitives.Expanded(detail).Flex(2),   // two thirds of remaining
//	)
//
// Where the box has no limit in its layout direction, such as inside a
// scroll view, nothing remains to fill and the child keeps its own size.
//
// Expanded fills the box's layout direction, whichever it is. [Sized] with
// [Fill] sets the width and the height on their own.
type ExpandedWidget struct {
	wrapper
	size Extent
}

// Expanded wraps a widget to mark it as filling remaining space in a BoxWidget.
// The child must not be nil.
func Expanded(child widget.Widget) *ExpandedWidget {
	e := &ExpandedWidget{size: Fill()}
	e.wrap(e, child)
	return e
}

// Spacer is an empty widget that takes remaining space in a [BoxWidget] and
// pushes its siblings apart.
//
//	primitives.HBox(title, primitives.Spacer(), closeButton)
func Spacer() *ExpandedWidget { return Expanded(Box()) }

// Flex sets the child's share of the remaining space, relative to the other
// Expanded children. The default is 1, also for weights of zero or less.
//
// Flutter equivalent: Expanded.flex.
func (e *ExpandedWidget) Flex(weight float32) *ExpandedWidget {
	relayout(e, &e.size, e.size.Weight(weight))
	return e
}

// Min sets the least size in the layout direction. Siblings that can shrink
// do so before the widget gets less.
func (e *ExpandedWidget) Min(v float32) *ExpandedWidget {
	relayout(e, &e.size, e.size.Min(v))
	return e
}

// Max sets the greatest size in the layout direction. Other Expanded
// children share what it leaves.
func (e *ExpandedWidget) Max(v float32) *ExpandedWidget {
	relayout(e, &e.size, e.size.Max(v))
	return e
}

// IsExpanded returns true. Public API for querying expanded state.
func (e *ExpandedWidget) IsExpanded() bool { return true }

// Layout gives the child the constraints and takes over its size.
func (e *ExpandedWidget) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	return e.layout(ctx, c)
}

func (e *ExpandedWidget) extent(horizontal, main bool) Extent {
	if main {
		return e.size
	}
	return extentOf(e.child, horizontal, false)
}

// Compile-time interface checks.
var (
	_ widget.Widget   = (*ExpandedWidget)(nil)
	_ widget.Widget   = (*SizedWidget)(nil)
	_ a11y.Accessible = (*ExpandedWidget)(nil)
	_ a11y.Accessible = (*SizedWidget)(nil)
)
