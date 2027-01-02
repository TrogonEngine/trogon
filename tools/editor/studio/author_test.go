package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestNavigationMenu(t *testing.T) {
	e, _ := libraryStudio(t, nil)
	e.openCommands()
	for _, r := range e.sheet.rows("Navigation mesh") {
		if r.id == "view.navigation" {
			if !r.open() {
				t.Fatal(r.off)
			}
			e.runRow(r)
			break
		}
	}
	if e.sheet == nil || e.sheet.name != "navigation" {
		t.Fatal("navigation unavailable")
	}
	e.runRow(e.sheet.rows("")[0])
	e.ruler.points = 2
	e.ruler.probe.result.Status = "complete"
	e.openNavigation()
	for _, r := range e.sheet.rows("") {
		if strings.HasPrefix(r.label, "Save preview") {
			return
		}
	}
	t.Fatal("opening the panel hid the bake")
}

func TestMotionReviewAction(t *testing.T) {
	a := hopTimeline(t)
	a.key(platform.KeyI, false, 1)
	a.key(platform.KeyV, false, 1)
	s := a.s.sheet
	if s == nil || s.name != "review-clip" {
		t.Fatal(a.s.status)
	}
	for _, r := range s.rows("") {
		if r.label == "Anticipation" {
			a.s.runRow(r)
			if a.s.sheet != nil || len(a.s.char.pose.keys()) != 9 {
				t.Fatal("recipe not applied")
			}
			return
		}
	}
	t.Fatal("missing recipe")
}

func TestAuthorSheets(t *testing.T) {
	e, app := libraryStudio(t, nil)
	choose := func(label string) {
		t.Helper()
		if e.sheet == nil {
			t.Fatalf("missing sheet for %s", label)
		}
		for _, r := range e.sheet.rows("") {
			if strings.HasPrefix(r.label, label) {
				e.runRow(r)
				return
			}
		}
		t.Fatalf("missing %s on %s", label, e.sheet.title)
	}
	e.motionCanvas()
	e.paint(testSize)
	if e.sheet == nil || e.sheet.canvas.Empty() {
		t.Fatal("no canvas")
	}
	e.sheet.stroke(e.sheet.canvas.Min, true)
	choose("Next frame")
	choose("Undo")
	choose("Save motion.json")
	e.motionCanvas()
	choose("Save motion.json")
	e.sculptTerrain()
	e.paint(testSize)
	choose("Place a Cut")
	if err := e.sheet.enter("0 -2 0 1 1 6"); err != nil {
		t.Fatal(err)
	}
	choose("Remesh")
	e.paint(testSize)
	saveLayer(t, e, "studio-terrain.png")
	e.sheetKey(platform.KeyZ, true)
	if got := e.sheet.rows("")[4].label; !strings.Contains(got, "40 cells") {
		t.Fatal(got)
	}
	e.sheetKey(platform.KeyY, true)
	if got := e.sheet.rows("")[4].label; !strings.Contains(got, "56 cells") {
		t.Fatal(got)
	}
	e.leaveSheet()
	if e.sheet.name != "sculpt-leave" {
		t.Fatal("no prompt to save edits")
	}
	e.leaveSheet()
	choose("Save layers")
	until(t, e, app, "imported terrain", func() bool {
		e.pollAssetPanel()
		_, err := os.Stat(filepath.Join(e.root, "assets", "terrain.glb"))
		return err == nil
	})
	for _, name := range []string{"motion.json", "terrain.json", "terrain.glb"} {
		if data, err := os.ReadFile(filepath.Join(e.root, ".author", name)); err != nil || len(data) == 0 {
			t.Fatal(name, err)
		}
	}
}
