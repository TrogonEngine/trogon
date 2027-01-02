package studio

import (
	"image"
	"os"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func (a layoutAuthor) rightClick(pt image.Point) {
	button := core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse, Code: platform.MouseRight}
	a.send(pt, core.InputEvent{Kind: core.InputPointer, Device: core.DeviceMouse}, button)
	button.Kind = core.InputRelease
	a.send(pt, button)
}

func designSettings(t *testing.T) (layoutAuthor, string) {
	t.Helper()
	root := t.TempDir()
	path := writeSettings(t, root)
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.s.paint(a.size)
	a.key(keyCanvas)
	a.step(0)
	return a, path
}

func TestDesignMenu(t *testing.T) {
	a, _ := designSettings(t)
	d := &a.s.design
	was := d.s.Text()
	a.rightClick(a.middle("notify"))
	if a.s.menu == nil || a.s.menu.title == "" {
		t.Fatal("no menu")
	}
	pick := func(label string) {
		t.Helper()
		for _, b := range a.s.buttons {
			if b.name == label && b.role == "menuitem" {
				a.click(center(b.bounds))
				return
			}
		}
		t.Fatal("no row ", label)
	}
	pick("Duplicate")
	if a.s.menu != nil || strings.Count(d.s.Text(), "Tell me about new mail") != 2 {
		t.Fatalf("menu open %v:\n%s", a.s.menu != nil, d.s.Text())
	}
	a.key(platform.KeyLeftControl, platform.KeyZ)
	if d.s.Text() != was {
		t.Fatal("undo takes more than one step:\n", d.s.Text())
	}

	// The keys belong to the open menu, and not to the canvas.
	a.rightClick(a.middle("notify"))
	a.key(platform.KeyDelete)
	if d.s.Text() != was || a.s.menu == nil {
		t.Error("Del went past the menu")
	}
	a.key(platform.KeyEscape)
	if a.s.menu != nil || d.s.Editor.Selected() == nil || nodeID(d.s.Editor.Selected()) != "notify" {
		t.Error("Esc does more than close the menu")
	}
	a.key(platform.KeyContextMenu)
	if a.s.menu == nil {
		t.Fatal("the menu key opens nothing")
	}
	a.click(image.Pt(640, 200)) // outside
	if a.s.menu != nil || d.s.Text() != was {
		t.Error("a press outside does not just close the menu")
	}
}

// Save and Play see what is still being typed on the canvas, and undo is that
// of the field.
func TestDesignTypedTextIsSaved(t *testing.T) {
	a, path := designSettings(t)
	a.click(a.middle("title"))
	a.key(platform.KeyEnter)
	if !a.s.design.desk.Typing() {
		t.Fatal("Enter opens no field")
	}
	for _, r := range "Post" {
		a.send(image.Pt(640, 400), core.InputEvent{Kind: core.InputText, Device: core.DeviceKeyboard, X: float32(r)})
	}
	a.key(keyCanvas) // U is a letter here
	if !a.s.design.on {
		t.Fatal("a letter left the view")
	}
	a.key(platform.KeyLeftControl, platform.KeyS)
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `text: "Post"`) {
		t.Errorf("saved %v:\n%s", err, data)
	}
}

// A menu covers the bars below it: their text goes into the layer under it.
func TestMenuCoversPictureAndBars(t *testing.T) {
	ops := []op{{kind: opFill, c: 1}, {kind: opImage}, {kind: opFill, c: 2}, {kind: opFill, c: 3}}
	under, shot, over := split(ops, 3)
	if len(under) != 2 || under[1].c != 2 || shot.kind != opImage || len(over) != 1 || over[0].c != 3 {
		t.Error(under, shot, over)
	}
	if under, _, over = split(ops, 0); len(under) != 1 || len(over) != 2 {
		t.Error("without a menu: ", under, over)
	}
}
