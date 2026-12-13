package integration_test

import (
	"image/color"
	"testing"

	"github.com/trogonengine/core/contracts/ui"
	editorui "github.com/trogonengine/editor/ui"
	"github.com/trogonengine/ui/style/studio"
)

// TestStudioAction verifies that the SDK resolves the same theme as the
// editor. Sample the Play control inside the border, away from its icon.
func TestStudioAction(t *testing.T) {
	screen := ui.Editor{Width: 1440, Height: 900, Empty: true}
	play := screen.Controls().Play
	if play.Empty() {
		t.Fatal("missing Play control")
	}
	frame := editorui.EditorOverlay(screen)
	want := studio.Default().Button(true, 0).Fill.Top
	got := color.NRGBAModel.Convert(frame.At(play.Min.X+5, play.Min.Y+play.Dy()/2))
	if got != want {
		t.Fatalf("Studio Play fill %v, SDK primary action %v", got, want)
	}
}
