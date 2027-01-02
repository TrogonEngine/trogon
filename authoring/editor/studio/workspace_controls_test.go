package studio

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestCommandPickerGroupsAndShortcuts(t *testing.T) {
	s := hierarchyStudio(t)
	o := s.options()
	o.Language = langPortuguese
	o.Shortcuts = "file.save Ctrl+Alt+S"
	s.prefs = &o
	pressField(t, s, "commands/open", 0)
	if s.sheet == nil || s.sheet.name != "commands" {
		t.Fatal("the header should open command search")
	}
	s.paint(testSize)
	if len(s.sheet.all) < 2 || !s.sheet.all[0].heading || !s.sheet.all[s.sheet.index].open() {
		t.Fatal("the first command should be selected after the heading")
	}
	for _, query := range []string{"ctrl + alt + s", "salvar tudo"} {
		s.editSheet(query)
		s.paint(testSize)
		row := s.sheet.all[s.sheet.index]
		if row.id != "file.save" || row.icon != "save" || row.key != "Ctrl+Alt+S" {
			t.Fatalf("%q found %+v", query, row)
		}
	}
	s.sheetKey(platform.KeyEscape, false)
	if s.sheet != nil || s.scene.Document.Dirty() {
		t.Fatal("browsing commands edited the scene")
	}
}

func TestFoldTransformAndFind(t *testing.T) {
	s := hierarchyStudio(t)
	pressPart(t, s, "part/world.transform")
	if hasPart(s, slotID(positionX)) {
		t.Fatal("transform stayed open")
	}
	pressPart(t, s, "inspector/search")
	typeText(s, "position")
	if !hasPart(s, slotID(positionX)) {
		t.Fatal("search did not reveal folded fields")
	}
	s.endPartSearch()
	if hasPart(s, slotID(positionX)) {
		t.Fatal("search changed the fold state")
	}
	pressPart(t, s, "part/world.transform")
	if !hasPart(s, slotID(positionX)) || s.scene.Document.Dirty() {
		t.Fatal("reopen did not restore the controls")
	}
}

func TestMapToolbar(t *testing.T) {
	s := exampleStudio(t)
	s.apply = func(Settings) (Feeds, error) { return Feeds{}, nil }
	s.execute(keyFlat, false)
	grid, distance := s.options().Grid2D, s.view.distance
	for _, w := range []int{960, 1440} {
		s.paint(image.Pt(w, 600))
		count := 0
		for _, b := range s.buttons {
			if strings.HasPrefix(b.field, "map/") {
				if !b.bounds.In(s.viewRect(s.size)) {
					t.Fatal("outside the map", b.field)
				}
				count++
			}
		}
		if count != 4 {
			t.Fatalf("map tools at width %d: %d", w, count)
		}
	}
	s.paintAt(image.Pt(1280, 800), image.Pt(256, 160))
	if slices.ContainsFunc(s.buttons, func(b button) bool { return strings.HasPrefix(b.field, "map/") }) {
		t.Fatal("the reduced map is covered by the toolbar")
	}
	pressField(t, s, "map/zoom-in", 0)
	if s.view.distance >= distance {
		t.Fatal("zoom in")
	}
	pressField(t, s, "map/zoom-out", 0)
	pressField(t, s, "map/grid", 0)
	if s.options().Grid2D == grid {
		t.Fatal("grid not toggled")
	}
	pressField(t, s, "map/frame", 0)
	if s.status != "Everything in view" || s.scene.Document.Dirty() {
		t.Fatal("frame", s.status)
	}
	s.execute(keyFlat, false)
	s.paint(testSize)
	if slices.ContainsFunc(s.buttons, func(b button) bool { return strings.HasPrefix(b.field, "map/") }) {
		t.Fatal("map tools stayed in 3D")
	}
}

func TestAssetToolbarModes(t *testing.T) {
	a := newAssetStudio(t)
	a.size = image.Pt(1440, 900)
	a.openAssetPanel()
	a.wait()
	if !a.has("assets/empty/import") {
		t.Fatal("no action for the empty folder")
	}
	a.assetPanel.open(".")
	a.assetPanel.selectFile("level.scene")
	for _, mode := range []assetMode{largeMode, listMode, smallMode} {
		field := fmt.Sprintf("assets/mode/%d", mode)
		a.click(field)
		b, ok := a.button(field)
		if !ok || !b.selected || a.assetKeep.Mode != mode || a.assetPanel.file != "level.scene" {
			t.Fatal("selection after changing file display", field)
		}
	}
	a.size = image.Pt(960, 600)
	if !a.has("assets/view") || !a.has("assets/search") {
		t.Fatal("compact layout lost view or search")
	}
}

func TestDesignerAssetToggle(t *testing.T) {
	files := newAssetStudio(t)
	a, _ := designSettings(t)
	s := a.s
	s.library = files.library
	path := s.design.s.Path()
	for _, want := range []bool{true, false} {
		s.paint(a.size)
		i := slices.IndexFunc(s.buttons, func(b button) bool { return b.field == "assets/open" })
		if i < 0 || s.buttons[i].selected == want {
			t.Fatal("asset toggle missing or stale")
		}
		a.click(center(s.buttons[i].bounds))
		if s.assetsShown() != want || s.design.s.Path() != path {
			t.Fatal("file toggle changed the open screen", s.status)
		}
	}
}

func TestInspectorSummarizesObject(t *testing.T) {
	scene := hierarchyStudio(t)
	selectObjects(t, scene, 1)
	if _, label := scene.inspectorIdentity(scene.subject()); label != "Object group" {
		t.Fatal("transform parent shown as", label)
	}
	a := openPlatform(t, platformMap(t))
	a.key(keyFlat, false, 1)
	for _, n := range a.s.nodes {
		if n.name == "Floor A" {
			if _, label := a.s.inspectorIdentity(n); label != "Collider" {
				t.Fatal("floor shown as", label)
			}
			return
		}
	}
	t.Fatal("fixture has no floor")
}
