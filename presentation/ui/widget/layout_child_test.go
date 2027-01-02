package widget_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// TestLayoutChildInvalidatesBoundaryScene removes a child from a repaint
// boundary below the root. The boundary lays out again, so what it recorded
// before shows the removed child and must be recorded again.
func TestLayoutChildInvalidatesBoundaryScene(t *testing.T) {
	inner := primitives.VBox(primitives.Text("a"), primitives.Text("b"))
	inner.SetRepaintBoundary(true)
	root := primitives.VBox(inner)
	ctx := widget.NewContext()
	c := geometry.Loose(geometry.Sz(400, 400))
	widget.LayoutChild(root, ctx, c)
	inner.ClearRedraw()
	inner.ClearSceneDirty()

	inner.RemoveChildAt(1)
	widget.LayoutChild(root, ctx, c)
	if !inner.IsSceneDirty() {
		t.Error("the boundary keeps a recording of the removed child")
	}
}
