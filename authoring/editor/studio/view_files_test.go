package studio

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestViewsAskForAFile(t *testing.T) {
	e := hierarchyStudio(t)
	for field, want := range map[string]string{"view/Character": "sheet/foot/How to make one", "view/Screen": "sheet/foot/New screen"} {
		clickField(t, e, field)
		if e.sheet == nil || e.sheet.name != "viewfile" || e.design.on || e.char.on {
			t.Fatal(field, e.status)
		}
		e.paint(testSize)
		found := false
		for _, b := range e.buttons {
			found = found || b.field == want
		}
		if !found {
			t.Fatal("missing", want)
		}
		e.closeSheet()
	}
}

func TestNewScreen(t *testing.T) {
	e := hierarchyStudio(t)
	make := func(name string) {
		t.Helper()
		for range len([]rune(e.sheet.text)) {
			e.sheetKey(platform.KeyBackspace, false)
		}
		typeSheet(e, name)
		e.sheetKey(platform.KeyEnter, false)
	}
	clickField(t, e, "view/Screen")
	clickField(t, e, "sheet/foot/New screen")
	make("menu")
	if e.sheet != nil || !e.design.on || filepath.ToSlash(e.design.s.Path()) != "screens/menu.screen" {
		t.Fatal(e.status)
	}
	if _, err := os.Stat(filepath.Join(e.root, "screens", "menu.screen")); err != nil {
		t.Fatal(err)
	}
	clickField(t, e, "screen/new")
	make("menu")
	if e.sheet == nil || e.sheet.problem == "" {
		t.Fatal("a name that is taken must be refused")
	}
	make("pause")
	if e.sheet != nil || filepath.ToSlash(e.design.s.Path()) != "screens/pause.screen" || len(e.design.files) != 2 {
		t.Fatal(e.status, e.design.files)
	}
	for _, name := range []string{"../out.screen", "gone.screen", "marker.scene"} {
		if e.openScreenFile(name) == nil {
			t.Error("opened", name)
		}
	}
	if err := e.openScreenFile("screens/menu.screen"); err != nil || filepath.ToSlash(e.design.s.Path()) != "screens/menu.screen" {
		t.Fatal(err)
	}
	e.show(0)
	if e.design.on {
		t.Fatal(e.status)
	}
}

func TestOpenFilesFromPanel(t *testing.T) {
	s := newAssetStudio(t)
	s.must(os.WriteFile(filepath.Join(s.root, "menu.screen"), []byte("Column {\n}\n"), 0o600))
	s.toggleAssets()
	s.wait()
	s.assetPanel.selectFile("friend.character")
	s.useAsset()
	if !s.char.on || s.char.ed == nil || s.char.ed.Path() != "friend.character" {
		t.Fatal(s.status)
	}
	if _, err := s.char.ed.Swap("hair", "parts/hair_b.gltf#HairB"); err != nil {
		t.Fatal(err)
	}
	if err := s.openCharacterFile("guide.character"); err == nil || s.char.ed.Path() != "friend.character" {
		t.Fatal("edits must not get lost", err)
	}
	s.must(s.char.ed.Undo())
	s.must(s.char.ed.Save())
	s.must(s.openCharacterFile("guide.character"))
	if s.char.ed.Path() != "guide.character" || !s.assetOpen("guide.character") || s.assetOpen("friend.character") {
		t.Fatal(s.charPath)
	}
	s.show(0)
	s.assetPanel.selectFile("menu.screen")
	s.useAsset()
	if !s.design.on || s.design.s.Path() != "menu.screen" {
		t.Fatal(s.status)
	}
}
