package studio

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/presentation/ui/core/gridview"
	"github.com/trogonengine/trogon/presentation/ui/core/treeview"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
)

func demoDesigner(t *testing.T) layoutAuthor {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(filepath.Join(root, "ui"), os.DirFS("../examples/minimal/screens")); err != nil {
		t.Fatal(err)
	}
	copyFile(t, "../examples/minimal/screens/lists.screen", filepath.Join(root, "ui", "settings.screen"))
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.s.paint(a.size)
	a.key(keyCanvas)
	if !a.s.design.on || a.s.design.s == nil {
		t.Fatal(a.s.status)
	}
	return a
}

func TestDesignDevices(t *testing.T) {
	a := demoDesigner(t)
	d := &a.s.design
	for _, name := range []string{"ui/lists.screen", "ui/trail.screen", "ui/waypoint.screen"} {
		a.clickScreenTab(name)
		for _, tc := range []struct{ w, h, scale float32 }{
			{1280, 720, 1}, {1280, 720, 1.25}, {1280, 720, 1.5}, {1280, 720, 1.75}, {1280, 720, 2}, {1280, 720, 2.5}, {1280, 720, 3},
			{3840, 2160, 2}, {1080, 2340, 3}, {844, 390, 1}, {390, 844, 1}, {800, 600, 2}, {800, 600, 3}, {1024, 768, 1.25}, {960, 600, 1},
		} {
			d.s.SetDevice(designer.Device{Pixels: geometry.Sz(tc.w, tc.h), Scale: tc.scale})
			if err := d.s.Err(); err != nil {
				t.Fatal(name, tc, err)
			}
			for _, p := range d.s.Problems() {
				t.Errorf("%s %v: %s %s", name, tc, p.Node.Type, p.Text)
			}
			if d.s.Edited() {
				t.Fatal("preview edited file")
			}
			if name == "ui/waypoint.screen" {
				children := d.s.File().Root.Kids()[1].Kids()
				badge, camp, title, distance := d.s.Rect(children[0]), d.s.Rect(children[1]), d.s.Rect(children[2]), d.s.Rect(children[3])
				if camp.Min.X <= badge.Max.X || camp.Min.X != title.Min.X || title.Min.Y <= camp.Max.Y || title.Max.Y >= distance.Min.Y {
					t.Errorf("overlap at %v: %v %v %v %v", tc, badge, camp, title, distance)
				}
			}
			if name == "ui/trail.screen" && tc.w == 1280 {
				want := map[float32]int{1: 5, 1.5: 3, 2: 2, 3: 1}[tc.scale]
				if want == 0 {
					continue
				}
				cards := d.s.File().Root.Kids()[1].Kids()[0].Kids()
				y := d.s.Rect(cards[0]).Min.Y
				for i, card := range cards {
					if (d.s.Rect(card).Min.Y == y) != (i < want) {
						t.Fatalf("expected %d cards on the first row at %v", want, tc)
					}
				}
			}
		}
	}
}

func TestDesignDisplayChange(t *testing.T) {
	a := demoDesigner(t)
	d := &a.s.design
	initial := d.s.Text()
	// Leave exactly enough room for a full 1280 × 720 device at native scale.
	a.size = image.Pt(1280, topH+720+footH)
	a.s.displayScale = 2
	a.s.paintAt(a.size, a.size.Mul(2))
	if d.s.Size() != geometry.Sz(640, 360) || d.editor.ScaleFactor() != 2 {
		t.Fatal(d.s.Size(), d.editor.ScaleFactor())
	}
	a.key(keyPlay)
	if d.live == nil {
		t.Fatal(a.s.status)
	}
	a.s.paint(a.size)
	tile := func() *gridview.Widget {
		g := find[*gridview.Widget](a)
		if len(g) != 1 {
			t.Fatal(len(g))
		}
		return g[0]
	}
	if d.live.ScaleFactor() != 2 || tile().ScreenBounds().Width() != 276 {
		t.Fatal(d.live.ScaleFactor(), tile().ScreenBounds())
	}
	b := tile().ScreenBounds()
	a.click(d.live.at.Min.Add(image.Pt(int((b.Min.X+30)*2), int((b.Min.Y+20)*2))))
	if tile().AccessibilityValue() != "Item 1 of 15 selected" {
		t.Fatal("2x pointer missed", tile().AccessibilityValue())
	}
	a.s.displayScale = 1
	a.s.paint(a.size)
	if d.live.ScaleFactor() != 1 || tile().ScreenBounds().Width() != 536 {
		t.Fatal(d.live.ScaleFactor(), tile().ScreenBounds())
	}
	a.key(platform.KeyEscape)
	d.s.SetDevice(designer.Device{Pixels: geometry.Sz(1920, 1080), Scale: 1.5})
	a.clickScreenTab("ui/trail.screen")
	if d.s.PixelRatio() != 1.5 || d.s.Size() != geometry.Sz(1280, 720) {
		t.Fatal("lost preview device", d.s.Device())
	}
	a.clickScreenTab("ui/settings.screen")
	if d.s.Text() != initial || d.s.Edited() {
		t.Fatal("preview changed the screen")
	}
}

func TestDesignRelativeSpacing(t *testing.T) {
	a := demoDesigner(t)
	a.clickScreenTab("ui/waypoint.screen")
	d := a.s.design.s
	trees := find[*treeview.Widget](a)
	if len(trees) != 1 {
		t.Fatalf("%d trees", len(trees))
	}
	tree := trees[0]
	tree.CollapseAll()
	if tree.RowCount() != 1 {
		t.Fatal("collapse", tree.RowCount())
	}
	d.Select(d.File().Root.Kids()[1].Kids()[2])
	a.step(0)
	if tree.RowCount() < 6 || !strings.Contains(tree.AccessibilityValue(), "name") {
		t.Fatal("selection stayed hidden", tree.AccessibilityValue())
	}
	before := d.Text()
	margin, err := screen.ParseValue("[12, 2, 3, 4]")
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Set("margin", margin); err != nil {
		t.Fatal(err)
	}
	if err = d.Set("padding", screen.NumberValue(2)); err != nil {
		t.Fatal(err)
	}
	if d.Text() == before {
		t.Fatal("spacing did not change")
	}
	a.key(platform.KeyLeftControl, platform.KeyS)
	a.clickScreenTab("ui/trail.screen")
	a.clickScreenTab("ui/waypoint.screen")
	n := a.s.design.s.File().Root.Kids()[1].Kids()[2]
	if n.Get("margin").String() != margin.String() || n.Get("padding").Num() != 2 || n.Get("yTarget").Text != "camp" {
		t.Fatal("saving lost the spacing or relationship", n.Get("margin"), n.Get("padding"), n.Get("yTarget"))
	}
}

// The canvas and its item menu receive Studio's keyboard events at both sizes.
func TestDesignItemOrder(t *testing.T) {
	a := demoDesigner(t)
	d := a.s.design.s
	before := d.Text()
	for _, size := range []image.Point{{960, 600}, {1280, 800}} {
		a.size = size
		a.s.paint(size)
		a.click(a.middle("supplies"))
		a.key(platform.KeyEnter)
		a.key(platform.KeyLeftAlt, platform.KeyDown)
		n := d.Selected()
		if n == nil || nodeID(n) != "supplies" || n.Get("items").List[1].Text != "Water" || !strings.HasSuffix(n.Get("icons").List[1].Text, "water.png") || n.Get("selected").Num() != 0 {
			t.Fatalf("%v: menu did not move Water and its icon together", size)
		}
		a.key(platform.KeyLeftControl, platform.KeyZ)
		if d.Text() != before || d.Edited() {
			t.Errorf("%v: undo did not restore the screen", size)
		}
	}
}

func TestDesignDirectRowDrag(t *testing.T) {
	a := demoDesigner(t)
	d := a.s.design.s
	before := d.Text()
	for _, size := range []image.Point{{960, 600}, {1280, 800}} {
		a.size = size
		a.s.paint(size)
		middle := a.middle("places")
		zoom := find[*designer.Canvas](a)[0].Zoom()
		// The example shows six 50-point rows. Start in the first and
		// release past the midpoint of the fourth without opening a menu.
		a.drag(middle.Sub(image.Pt(0, int(125*zoom))), middle.Add(image.Pt(0, int(38*zoom))))
		n := d.Selected()
		if n == nil || nodeID(n) != "places" || n.Get("items").List[3].Text != "Pine Ridge" || n.Get("selected").Num() != 3 {
			t.Fatalf("%v: row or selection did not follow the drag", size)
		}
		a.key(platform.KeyLeftControl, platform.KeyZ)
		if d.Text() != before || d.Edited() {
			t.Fatal("row drag did not undo in one step")
		}
	}
}
