package designer

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

func TestDevicePreview(t *testing.T) {
	e := open(t, `AutoGrid { minCellWidth: 320
		Text { text: "One" }
		Text { id: second; text: "Two" }
		Text { text: "Three" }
	}`)
	names := texts(NewPalette(e, Style{}))
	for _, label := range []string{"Auto layout", "AutoGrid", "Wrap"} {
		if !slices.Contains(names, label) {
			t.Error("missing", label)
		}
	}
	e.Select(e.File().Root.Kids()[1])
	before := e.Text()
	if e.Rect(e.Selected()).Min.Y != 0 {
		t.Fatal(e.Rect(e.Selected()))
	}
	e.SetDisplayScale(2)
	if e.Size() != geometry.Sz(640, 360) || e.Rect(e.File().Root.Kids()[2]).Min.Y == 0 {
		t.Fatal(e.Size(), e.Rect(e.File().Root.Kids()[2]))
	}
	e.SetDevice(Device{Pixels: geometry.Sz(1920, 1080), Scale: 1.5})
	e.SetDisplayScale(1)
	if e.Size() != geometry.Sz(1280, 720) || e.PixelRatio() != 1.5 || e.Selected() == nil || e.Selected().Get("id").Text != "second" {
		t.Fatal(e.Size(), e.Selected())
	}
	e.SetDevice(Device{Pixels: geometry.Sz(1080, 2340), Scale: 3})
	if e.Size() != geometry.Sz(360, 780) || e.Rect(e.Selected()).Min.Y == 0 || e.Text() != before || e.Dirty() || e.CanUndo() {
		t.Fatal(e.Size(), e.Text())
	}
}
