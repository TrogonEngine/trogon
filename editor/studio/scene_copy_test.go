package studio

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/editor/project"
)

func TestSaveSceneAs(t *testing.T) {
	e := hierarchyStudio(t)
	old, err := os.ReadFile(filepath.Join(e.root, "marker.scene"))
	if err != nil {
		t.Fatal(err)
	}
	e.execute(platform.KeyN, true)
	n := len(e.nodes)
	first := e.nodes[0].id
	e.askSaveAs()
	typeSheet(e, "2")
	e.sheetKey(platform.KeyEnter, false)
	if e.sheet != nil || e.scene.Path != "marker2.scene" || len(e.open) != 1 || len(e.nodes) != n || e.scene.Document.Dirty() {
		t.Fatal(e.status, e.scene.Path, len(e.open), len(e.nodes))
	}
	if _, ok := e.find(first); ok {
		t.Fatal("a copy needs objects with names of their own")
	}
	if now, err := os.ReadFile(filepath.Join(e.root, "marker.scene")); err != nil || string(now) != string(old) {
		t.Fatal("the old file changed", err)
	}
	if err := e.openScene("marker.scene"); err != nil || len(e.nodes) != n-1 || e.scene.Document.Dirty() {
		t.Fatal("the edits belong to the new file", err, len(e.nodes))
	}

	e.askSaveAs() // under a name that exists
	typeSheet(e, "2")
	e.sheetKey(platform.KeyEnter, false)
	if e.sheet == nil || e.sheet.problem == "" || e.scene.Path != "marker.scene" {
		t.Fatal("must not replace a file")
	}
}

func TestDuplicateScene(t *testing.T) {
	e := hierarchyStudio(t)
	e.execute(platform.KeyN, true)
	n := len(e.nodes)
	e.runCommand(findCommand(e.commandList(), "scene.duplicate"))
	if e.scene.Path != "marker copy.scene" || len(e.nodes) != n || len(e.open) != 2 {
		t.Fatal(e.status, e.scene.Path, len(e.nodes))
	}
	if !e.open[0].Document.Dirty() {
		t.Fatal("the first scene keeps its edits")
	}
}

func TestStartTheGameHere(t *testing.T) {
	e := hierarchyStudio(t)
	e.duplicateScene("marker.scene")
	var at image.Point
	e.paint(testSize)
	for _, b := range e.buttons {
		if b.field == "tab/marker.scene" {
			at = center(b.bounds)
		}
	}
	rightClick(e, at)
	if e.menu == nil {
		t.Fatal("a tab needs a menu")
	}
	menuPress(t, e, "Start the game here")
	f, err := project.ReadSettings(e.root)
	if err != nil || f.Values.GameScene != "marker.scene" || !e.startsHere("marker.scene") {
		t.Fatal(err, e.status)
	}
	rightClick(e, at)
	e.paint(testSize)
	for _, b := range e.buttons {
		if strings.HasSuffix(b.field, "The game starts here") && !b.disabled {
			t.Fatal("nothing to do")
		}
	}
	menuPress(t, e, "Show")
	if e.scene.Path != "marker.scene" {
		t.Fatal(e.scene.Path)
	}
}
