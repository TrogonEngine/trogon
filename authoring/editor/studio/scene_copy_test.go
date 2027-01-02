package studio

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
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

// Save as closes the old scene, so it asks about what the user did in Play.
func TestSaveSceneAsAfterPlay(t *testing.T) {
	e := hierarchyStudio(t)
	selectObjects(t, e, 4)
	e.execute(keyPlay, false)
	e.execute(platform.KeyRight, false)
	e.execute(keyPlay, false)
	if e.kept == nil || e.kept.yours != 1 {
		t.Fatal("no change to keep", e.status)
	}
	answer := func(label string) {
		t.Helper()
		e.askSaveAs()
		if e.sheet == nil || e.sheet.rows == nil {
			t.Fatal("no question about the change")
		}
		for _, r := range e.sheet.rows("") {
			if r.label == label {
				r.do()
				return
			}
		}
		t.Fatal("no answer ", label)
	}
	answer("Review what Play changed")
	if e.sheet == nil || e.sheet.name != "changes" || e.kept == nil {
		t.Fatal(e.status)
	}
	e.closeSheet()
	answer("Save without them")
	if e.kept == nil || e.scene.Path != "marker.scene" {
		t.Fatal("dropped the change before the new file was named")
	}
	typeSheet(e, "2")
	e.sheetKey(platform.KeyEnter, false)
	if e.scene.Path != "marker2.scene" || e.kept != nil {
		t.Fatal(e.status, e.scene.Path)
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
