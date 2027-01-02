package app

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/gridview"
	"github.com/trogonengine/trogon/presentation/ui/core/listview"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/theme"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// square returns a box of one size, so that positions are easy to state.
func square() *primitives.BoxWidget { return primitives.Box().Width(20).Height(20) }

// minX returns where a widget starts in its parent.
func minX(w widget.Widget) float32 {
	return w.(interface{ Bounds() geometry.Rect }).Bounds().Min.X
}

// TestRelayout changes one thing in a window that has shown a frame and
// expects the next frame to have moved the widget after it.
func TestRelayout(t *testing.T) {
	gap := func(build func(row *primitives.BoxWidget) widget.Widget) (widget.Widget, func(), widget.Widget) {
		after := square()
		row := primitives.HBox(square(), after)
		return build(row), func() { row.Gap(30) }, after
	}
	for _, tt := range []struct {
		name  string
		build func() (root widget.Widget, change func(), after widget.Widget)
		want  float32
	}{
		{"setter", func() (widget.Widget, func(), widget.Widget) {
			return gap(func(row *primitives.BoxWidget) widget.Widget { return primitives.VBox(row) })
		}, 50},
		{"setter in a list row", func() (widget.Widget, func(), widget.Widget) {
			return gap(func(row *primitives.BoxWidget) widget.Widget {
				return primitives.VBox(primitives.Expanded(listview.New(listview.ItemCount(1), listview.FixedItemHeight(40),
					listview.BuildItem(func(listview.ItemContext) widget.Widget { return row }))))
			})
		}, 50},
		{"setter in a grid cell", func() (widget.Widget, func(), widget.Widget) {
			return gap(func(row *primitives.BoxWidget) widget.Widget {
				return primitives.VBox(primitives.Expanded(gridview.New(gridview.ItemCount(1), gridview.Columns(1),
					gridview.ItemSize(100, 40), gridview.BuildCell(func(int, gridview.CellContext) widget.Widget { return row }))))
			})
		}, 50},
		{"setter in a theme scope", func() (widget.Widget, func(), widget.Widget) {
			return gap(func(row *primitives.BoxWidget) widget.Widget {
				return primitives.VBox(primitives.ThemeScope(theme.DefaultDark(), row))
			})
		}, 50},
		{"direction signal", func() (widget.Widget, func(), widget.Widget) {
			dir, after := state.NewSignal(primitives.DirectionVertical), square()
			box := primitives.Box(square(), after).DirectionSignal(dir)
			return primitives.VBox(box), func() { dir.Set(primitives.DirectionHorizontal) }, after
		}, 20},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, change, after := tt.build()
			w := New().Window()
			w.SetRoot(root)
			// Lists and grids lay their items out while they draw.
			frame := func() {
				w.Frame()
				PaintBoundaryLayersWithContext(w.Root(), nil, w.Context())
			}
			frame()
			frame()
			if got := minX(after); got == tt.want {
				t.Fatalf("the next widget starts at %v before the change", got)
			}
			change()
			frame()
			if got := minX(after); got != tt.want {
				t.Errorf("after the change the next widget starts at %v, want %v", got, tt.want)
			}
		})
	}
}

// TestRelayoutTextSignal: text that grows through a signal pushes what
// follows it aside.
func TestRelayoutTextSignal(t *testing.T) {
	content, after := state.NewSignal("a"), square()
	w := New().Window()
	w.SetRoot(primitives.HBox(primitives.Text("").ContentSignal(content), after))
	w.Frame()
	before := minX(after)
	content.Set("a much longer text")
	w.Frame()
	if got := minX(after); got <= before {
		t.Errorf("the widget after the text stayed at %v", got)
	}
}
