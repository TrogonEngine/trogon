package splitview_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/splitview"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// A press inside either panel must not offer the divider's drag recognizer,
// or the divider wins the gesture arena and moves (gogpu/ui#275).
func TestGestureHitTest_OnlyOnDivider(t *testing.T) {
	tests := []struct {
		name   string
		orient splitview.Orientation
		ratio  float32
		pos    geometry.Point
		want   bool
	}{
		// Horizontal, 600 wide, 4 px divider at x 298..302, grabbable 294..306.
		{"first panel", splitview.Horizontal, 0.5, geometry.Pt(100, 200), false},
		{"second panel", splitview.Horizontal, 0.5, geometry.Pt(500, 200), false},
		{"divider", splitview.Horizontal, 0.5, geometry.Pt(300, 200), true},
		{"slop before", splitview.Horizontal, 0.5, geometry.Pt(295, 10), true},
		{"slop after", splitview.Horizontal, 0.5, geometry.Pt(305, 390), true},
		{"past slop", splitview.Horizontal, 0.5, geometry.Pt(307, 200), false},
		{"collapsed edge", splitview.Horizontal, 0, geometry.Pt(2, 200), true},
		// Vertical, 400 high, divider at y 198..202, grabbable 194..206.
		{"top panel", splitview.Vertical, 0.5, geometry.Pt(300, 100), false},
		{"vertical divider", splitview.Vertical, 0.5, geometry.Pt(300, 200), true},
		{"vertical slop", splitview.Vertical, 0.5, geometry.Pt(10, 194), true},
		{"bottom panel", splitview.Vertical, 0.5, geometry.Pt(300, 300), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sv, _ := setupSplit(
				splitview.First(newMockWidget()),
				splitview.Second(newMockWidget()),
				splitview.OrientationOpt(tt.orient),
				splitview.InitialRatio(tt.ratio),
				splitview.DividerWidth(4),
			)
			got := len(sv.GestureHitTest(tt.pos)) > 0
			if got != tt.want {
				t.Errorf("GestureHitTest(%v) offered a recognizer = %v, want %v", tt.pos, got, tt.want)
			}
		})
	}
}

func TestGestureHitTest_NoBounds(t *testing.T) {
	sv := splitview.New(splitview.First(newMockWidget()), splitview.Second(newMockWidget()))
	if recs := sv.GestureHitTest(geometry.Pt(0, 0)); recs != nil {
		t.Errorf("expected no recognizers before layout, got %d", len(recs))
	}
}

// The press handler and the hover cursor use the same widened target as the
// gesture hit test, so what highlights is what drags.
func TestDivider_SlopStartsDrag(t *testing.T) {
	sv, ctx := setupSplit(
		splitview.First(newMockWidget()),
		splitview.Second(newMockWidget()),
		splitview.InitialRatio(0.5),
	)
	sv.Event(ctx, &event.MouseEvent{MouseType: event.MouseMove, Position: geometry.Pt(296, 200)})
	if ctx.Cursor() != widget.CursorResizeEW {
		t.Errorf("expected the resize cursor within the slop, got %s", ctx.Cursor())
	}
	sv.Event(ctx, &event.MouseEvent{
		MouseType: event.MousePress, Button: event.ButtonLeft,
		Position: geometry.Pt(296, 200), Buttons: event.ButtonStateLeft,
	})
	sv.Event(ctx, &event.MouseEvent{
		MouseType: event.MouseMove, Position: geometry.Pt(146, 200), Buttons: event.ButtonStateLeft,
	})
	if r := sv.Ratio(); r >= 0.5 {
		t.Errorf("expected the drag to shrink the first panel, ratio %v", r)
	}

	far, fctx := setupSplit(
		splitview.First(newMockWidget()),
		splitview.Second(newMockWidget()),
		splitview.InitialRatio(0.5),
	)
	far.Event(fctx, &event.MouseEvent{
		MouseType: event.MousePress, Button: event.ButtonLeft,
		Position: geometry.Pt(250, 200), Buttons: event.ButtonStateLeft,
	})
	far.Event(fctx, &event.MouseEvent{
		MouseType: event.MouseMove, Position: geometry.Pt(100, 200), Buttons: event.ButtonStateLeft,
	})
	if r := far.Ratio(); r != 0.5 {
		t.Errorf("a press in the first panel moved the divider: ratio %v", r)
	}
}
