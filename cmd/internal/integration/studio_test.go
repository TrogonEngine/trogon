package integration_test

import (
	"testing"

	editorui "github.com/trogonengine/trogon/authoring/editor/ui"
	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

// TestStudioAction checks the installed editor against SDK hit geometry.
// Primary actions should share their fill, stand out from the dock and
// remain opaque. Sample inside the border but before the glyphs.
func TestStudioAction(t *testing.T) {
	screen := ui.Editor{Width: 1440, Height: 900, Empty: true}
	controls := screen.Controls()
	play, add := controls.Play, controls.AddBlock
	if play.Empty() || add.Empty() {
		t.Fatal("missing Studio controls")
	}
	frame := editorui.EditorOverlay(screen)
	a := frame.RGBAAt(play.Min.X+5, play.Min.Y+play.Dy()/2)
	b := frame.RGBAAt(add.Min.X+5, add.Min.Y+add.Dy()/2)
	if a != b || a.A != 255 || a == frame.RGBAAt(0, play.Min.Y) {
		t.Fatalf("inconsistent primary fills at SDK hit targets: Play %v, Add %v", a, b)
	}
}
