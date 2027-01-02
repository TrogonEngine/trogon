package studio

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/presentation/ui/core/gridview"
	"github.com/trogonengine/trogon/presentation/ui/core/listview"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

func TestDesignGameLists(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "ui", "settings.screen")
	copyFile(t, "../examples/minimal/screens/lists.screen", path)
	if err := os.CopyFS(filepath.Join(root, "ui", "expedition"), os.DirFS("../examples/minimal/screens/expedition")); err != nil {
		t.Fatal(err)
	}
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.s.paint(a.size)
	a.key(keyCanvas)
	d := &a.s.design
	if !d.on || d.s == nil {
		t.Fatal(a.s.status)
	}
	if d.s.Err() != nil {
		t.Fatal(a.s.status, d.s.Err())
	}
	if issues := d.s.Check(d.locales); len(issues) > 0 {
		t.Fatal(issues)
	}
	original := d.s.Size()
	for _, size := range []geometry.Size{geometry.Sz(390, 844), geometry.Sz(960, 540), geometry.Sz(1280, 720), geometry.Sz(1680, 720)} {
		d.s.SetSize(size)
		if d.s.Err() != nil || len(d.s.Problems()) > 0 {
			t.Errorf("%v: %v %v", size, d.s.Err(), d.s.Problems())
		}
	}
	d.s.SetSize(original)
	before := d.s.Text()
	a.key(keyPlay)
	if d.live == nil {
		t.Fatal(a.s.status)
	}
	a.step(0)
	lists, grids := find[*listview.Widget](a), find[*gridview.Widget](a)
	if len(lists) != 1 || len(grids) != 1 {
		t.Fatalf("found %d lists and %d grids", len(lists), len(grids))
	}
	list, grid := lists[0], grids[0]
	click := func(x, y float32) {
		k := d.live.ScaleFactor()
		a.click(d.live.at.Min.Add(image.Pt(int(float64(x)*k), int(float64(y)*k))))
	}
	l, g := list.ScreenBounds().Min, grid.ScreenBounds().Min
	click(l.X+40, l.Y+175)
	click(g.X+60, g.Y+148)
	if list.AccessibilityValue() != "Item 4 of 8 selected" || grid.AccessibilityValue() != "Item 5 of 15 selected" {
		t.Fatal(list.AccessibilityValue(), grid.AccessibilityValue())
	}
	a.key(platform.KeyEnd)
	if grid.AccessibilityValue() != "Item 15 of 15 selected" {
		t.Fatal(grid.AccessibilityValue())
	}
	// The last row is now flush with the bottom edge. Clicking its first
	// tile should select Blanket, the thirteenth item in the example.
	click(g.X+48, grid.ScreenBounds().Max.Y-27)
	if grid.AccessibilityValue() != "Item 13 of 15 selected" {
		t.Fatal(grid.AccessibilityValue())
	}
	a.key(platform.KeyEscape)
	data, err := os.ReadFile(path)
	if err != nil || d.live != nil || d.s.Dirty() || d.s.Text() != before || string(data) != before {
		t.Fatalf("playing the lists changed the screen: %v", err)
	}
}
