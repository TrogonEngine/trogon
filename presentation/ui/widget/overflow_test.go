package widget

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

type overflowing struct {
	mockWidget
	by geometry.Insets
}

func (w *overflowing) PaintOverflow() geometry.Insets { return w.by }

func TestPaintOverflowAt(t *testing.T) {
	w := &overflowing{by: geometry.InsetsLTRB(.5, 3, 10, 0)}
	w.SetVisible(true)
	for _, tt := range []struct {
		scale float32
		step  float32
	}{{1, 1}, {1.25, 4}, {1.5, 2}, {1.75, 4}, {2, 1}, {1.05, 20}, {1.1, 10}, {4.0 / 3, 3}} {
		got := PaintOverflowAt(w, tt.scale)
		up := func(v float32) float32 { return float32(math.Ceil(float64(v/tt.step))) * tt.step }
		if want := geometry.InsetsLTRB(up(1), up(3), up(10), 0); got != want {
			t.Errorf("at scale %v: got %v, want %v", tt.scale, got, want)
		}
	}
}
