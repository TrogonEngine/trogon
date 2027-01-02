package ui

import (
	"image"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestFitText(t *testing.T) {
	const long = "Align the discharge pumps"
	if got := fitText(long, 13, textWidth(long, 13, false), false); got != long {
		t.Errorf("cut %q though it fits", got)
	}
	for _, width := range []int{40, 90} {
		if got := fitText(long, 13, width, false); got == long || textWidth(got, 13, false) > width {
			t.Errorf("%q in %d px takes %d", got, width, textWidth(got, 13, false))
		}
	}
}

// The open menu's tab keeps its whole shape beside its neighbours' labels.
func TestOpenMenuTab(t *testing.T) {
	p := chromePacket(1440, 900)
	p.Menu = ui.CommandMenu{Groups: p.Menu.Groups, Title: p.Menu.Groups[1], X: ui.MenuStart + ui.MenuTab,
		Width: ui.MenuWidth, Items: []ui.CommandItem{{Label: "Undo"}}}
	o := EditorOverlay(p)
	tab := image.Rect(ui.MenuStart+ui.MenuTab+2, 11, ui.MenuStart+2*ui.MenuTab-2, 43)
	in, out := widget.Hex(raised), widget.Hex(rail)
	for _, c := range []struct {
		at   image.Point
		want widget.Color
	}{
		{image.Pt(tab.Min.X+1, 27), in}, {image.Pt(tab.Max.X-2, 27), in},
		{image.Pt(tab.Min.X-2, 27), out}, {image.Pt(tab.Max.X+1, 27), out},
	} {
		got := o.RGBAAt(c.at.X, c.at.Y)
		if d := int(got.R) - int(c.want.R*255+.5); d < -2 || d > 2 {
			t.Errorf("at %v: %v, want %v", c.at, got, c.want)
		}
	}
}

// Both names of the transform space fit beside their shortcut.
func TestSpaceButtonFits(t *testing.T) {
	p := chromePacket(1440, 900)
	b := p.Controls().Space
	for _, name := range []string{"World", "Local"} {
		if room := b.Dx() - 30 - 6 - keyWidth("X") - 4; textWidth(name, 13, false) > room {
			t.Errorf("%s needs %d px, has %d", name, textWidth(name, 13, false), room)
		}
	}
}
