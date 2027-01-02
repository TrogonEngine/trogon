package studio

import (
	"image"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestViewMenu(t *testing.T) {
	e := hierarchyStudio(t)
	for _, size := range []image.Point{{X: 960, Y: 600}, {X: 1280, Y: 800}} {
		e.paint(size)
		v := e.viewRect(size)
		var view button
		for _, b := range e.buttons {
			if b.name == "Camera" || b.name == "Effects" || b.name == "GPU passes" {
				t.Fatal(b.name, "is still in the status bar")
			}
			if b.field == "view/menu" {
				view = b
			}
		}
		if view.name == "" || !view.bounds.In(v) {
			t.Fatal(view)
		}
		e.hit(center(view.bounds), size, false)
		e.paint(size)
		found := map[string]bool{}
		for _, b := range e.buttons {
			if strings.HasPrefix(b.field, "menu/") {
				if !b.bounds.In(image.Rectangle{Max: size}) {
					t.Fatal(b.field, b.bounds)
				}
				found[strings.TrimPrefix(b.field, "menu/")] = true
			}
		}
		if !found["Camera"] || !found["Effects"] || !found["GPU passes"] {
			t.Fatal(found)
		}
		e.closeMenu()
	}
	n := len(e.buttons)
	e.openEffects()
	e.paint(testSize)
	for _, b := range e.buttons {
		if b.field == "view/menu" {
			t.Fatal("the menu lies over a panel", n)
		}
	}
}

// Every sheet has names for what it shows, in every view, and fits.
func TestSheetsInEveryView(t *testing.T) {
	eachView(t, func(t *testing.T, e *studio, _ bool) {
		for name, open := range map[string]func(){"commands": e.openCommands, "menu": e.openMainMenu, "shortcuts": e.openShortcuts, "files": e.openFiles, "history": e.openHistory} {
			for _, size := range []image.Point{{X: 960, Y: 600}, {X: 1280, Y: 800}} {
				open()
				if e.sheet == nil {
					if name != "history" {
						t.Fatal(name, "did not open:", e.status)
					}
					continue
				}
				e.paint(size)
				seen := map[string]bool{}
				for _, b := range e.buttons {
					if !strings.HasPrefix(b.field, "sheet/") {
						continue
					}
					if b.name == "" || !b.bounds.In(image.Rectangle{Max: size}) || seen[e.controlID(b)] {
						t.Fatal(name, size, b.field, b.name, b.bounds)
					}
					seen[e.controlID(b)] = true
				}
				if len(seen) < 2 {
					t.Fatal(name, "is empty")
				}
				e.sheetKey(platform.KeyEscape, false)
				if e.sheet != nil {
					t.Fatal("Esc does not close", name)
				}
			}
		}
	})
}

// A new project opens, plays its part and has nothing to save.
func TestNewProjectOpensClean(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	if err := project.Create(dir, "New"); err != nil {
		t.Fatal(err)
	}
	e, _ := openViews(t, dir, project.FirstScene)
	if len(e.nodes) != 3 || e.unsaved() || e.scene.Document.Dirty() {
		t.Fatal(len(e.nodes), e.status)
	}
	before, err := e.scene.Document.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	e.execute(platform.KeyN, true)
	e.execute(platform.KeyZ, true)
	e.execute(platform.KeyS, true)
	after, err := e.scene.Document.Snapshot()
	if err != nil || string(before) != string(after) || e.unsaved() {
		t.Fatal(err, e.status)
	}
}
