package material3

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
)

func TestPopoverPaintTooltipLines(t *testing.T) {
	lines := []popover.TooltipLine{
		{Text: "one", Bounds: geometry.NewRect(8, 6, 60, 15)},
		{Text: "two", Bounds: geometry.NewRect(8, 21, 60, 15)},
	}
	canvas := &uitest.MockCanvas{}
	PopoverPainter{}.PaintTooltip(canvas, &popover.TooltipPaintState{
		Bounds: geometry.NewRect(0, 0, 76, 42),
		Text:   "one two",
		Lines:  lines,
	})
	if len(canvas.Texts) != len(lines) {
		t.Fatalf("painted %d texts, want %d lines", len(canvas.Texts), len(lines))
	}
	for i, got := range canvas.Texts {
		if got.Text != lines[i].Text || got.Bounds != lines[i].Bounds {
			t.Errorf("line %d = %q at %v, want %q at %v", i, got.Text, got.Bounds, lines[i].Text, lines[i].Bounds)
		}
	}
}
