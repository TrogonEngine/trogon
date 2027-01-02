package studio

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func scanned(t *testing.T, s *studio, a *core.App) {
	t.Helper()
	until(t, s, a, "scan", func() bool {
		s.pollAssetPanel()
		return s.assetPanel.done == nil && !s.assetPanel.outdated
	})
}

func fillSheet(t *testing.T, s *studio, text string) {
	t.Helper()
	if s.sheet == nil {
		t.Fatal("no sheet is open", s.status)
	}
	s.execute(platform.KeyBackspace, true)
	for _, r := range text {
		s.sheetText(r)
	}
	s.execute(platform.KeyEnter, false)
}

func prefabRoots(s *studio) (ids []uuid.UUID) {
	for _, n := range s.nodes {
		if s.isPrefabRoot(n.id) {
			ids = append(ids, n.id)
		}
	}
	return ids
}

func TestMakeAndPlacePrefab(t *testing.T) {
	s, a := placeStudio(t)
	one, two := addCube(t, s, vec{4, 0, 2}), addCube(t, s, vec{8, 0, 2})
	doc := s.scene.Document
	before := len(s.nodes)

	// The menu of the object asks for a name.
	s.pick(s.at(one.id), false)
	s.openMenu(s.at(one.id), center(s.viewRect(testSize)))
	menuPress(t, s, "Make a prefab")
	if s.sheet == nil || s.sheet.text != one.name {
		t.Fatal("no question", s.status)
	}
	fillSheet(t, s, "bad/../name")
	if s.sheet == nil || s.sheet.problem == "" {
		t.Fatal("took a bad name")
	}
	fillSheet(t, s, "box")
	if s.sheet != nil {
		t.Fatal(s.sheet.problem)
	}
	file := filepath.Join(s.root, "assets", "box.prefab")
	for _, name := range []string{file, file + ".meta"} {
		if _, err := os.Stat(name); err != nil {
			t.Fatal(err)
		}
	}
	made := s.current()
	if len(s.nodes) != before || !s.isPrefabRoot(made.id) || made.pose != one.pose || made.name != one.name {
		t.Fatal("not in place of the object", made, one)
	}
	if s.canMakePrefab() == nil {
		t.Fatal("a prefab becomes a prefab again")
	}
	s.execute(platform.KeyZ, true)
	if n, ok := s.find(one.id); !ok || n.pose != one.pose || len(prefabRoots(s)) != 0 {
		t.Fatal("one undo must bring the object back")
	}
	s.execute(platform.KeyY, true)
	if len(prefabRoots(s)) != 1 {
		t.Fatal("redo", s.status)
	}
	scanned(t, s, a)

	// The Place button.
	s.assetPanel.selectFile("assets/box.prefab")
	revision := doc.Revision()
	s.useAsset()
	until(t, s, a, "the prefab", func() bool { return len(prefabRoots(s)) == 2 })
	if doc.Revision() == revision || s.current().pose.Position[1] != floorLevel+.5 {
		t.Fatal("must stand on the floor", s.current().pose.Position, s.status)
	}
	s.execute(platform.KeyZ, true)
	if len(prefabRoots(s)) != 1 {
		t.Fatal("one undo must take it away")
	}

	// Dragging it into the view.
	cube, _ := s.find(two.id)
	s.view.focus = cube.pose.Position
	s.redraw()
	r := s.viewRect(testSize)
	from := tile(t, s, "assets/box.prefab")
	s.hit(from, testSize, false)
	pt := image.Pt(r.Min.X+r.Dx()/5, r.Max.Y-40)
	s.dragTo(pt, testSize)
	until(t, s, a, "its size", func() bool { return s.assetDrag().model != nil })
	s.dragTo(center(r), testSize)
	if d := s.assetDrag(); d.why != nil || d.to.object != two.id {
		t.Fatal(d.why)
	}
	s.paint(testSize)
	s.dragTo(pt, testSize)
	d := s.assetDrag()
	want := s.seat(d.to, d.model.lo, d.model.hi)
	s.release()
	if len(prefabRoots(s)) != 2 || s.current().pose.Position != want {
		t.Fatal(s.current().pose.Position, want, s.status)
	}

	// A prefab can be duplicated, renamed, and deleted as a whole.
	s.execute(platform.KeyD, true)
	if len(prefabRoots(s)) != 3 || !s.isPrefabRoot(s.current().id) {
		t.Fatal("duplicate", s.status)
	}
	if err := s.renameObject(doc, s.current().id, "Third"); err != nil || s.current().name != "Third" {
		t.Fatal("rename", err)
	}
	s.execute(platform.KeyDelete, false)
	if len(prefabRoots(s)) != 2 {
		t.Fatal("delete", s.status)
	}
	s.execute(platform.KeyZ, true)
	if len(prefabRoots(s)) != 3 {
		t.Fatal("undo of delete")
	}

	// Not in the 2D view, and not while the game runs.
	s.execute(keyFlat, false)
	s.useAsset()
	if len(prefabRoots(s)) != 3 || !strings.Contains(s.status, "3D") {
		t.Fatal(s.status)
	}
	s.execute(keyFlat, false)
	s.execute(keyPlay, false)
	if s.play == nil || s.canMakePrefab() == nil {
		t.Fatal("made in Play")
	}
	s.execute(platform.KeyEscape, false)
}

func TestMakePrefabWithSun(t *testing.T) {
	s, _ := placeStudio(t)
	if !s.hasSun() {
		addObject(t, s, "Sun")
	}
	for i, n := range s.nodes {
		if n.name == "Sun" {
			s.pick(i, false)
		}
	}
	if err := s.canMakePrefab(); err == nil || !strings.Contains(err.Error(), "one sun") {
		t.Fatal(err)
	}
}

func TestReplaceWithPrefab(t *testing.T) {
	s, a := placeStudio(t)
	one, two := addCube(t, s, vec{4, 0, 2}), addCube(t, s, vec{8, 0, 2})
	s.pick(s.at(one.id), false)
	s.askPrefab()
	fillSheet(t, s, "box")
	scanned(t, s, a)
	s.pick(s.at(two.id), false)
	until(t, s, a, "prefab in the menu", func() bool {
		s.replaceMenu(image.Point{})
		for _, it := range s.menu.body.(*listBox).items {
			if it.label == "box" && it.note == "Prefab" {
				s.closeMenu()
				it.do()
				return true
			}
		}
		return false
	})
	roots := prefabRoots(s)
	if len(roots) != 2 || !slices.Contains(roots, s.current().id) || s.current().pose.Position != two.pose.Position {
		t.Fatal(s.status, len(roots), s.current().pose, two.pose)
	}
	if _, ok := s.find(two.id); ok {
		t.Fatal("the cube is still there")
	}
	s.execute(platform.KeyZ, true)
	if _, ok := s.find(two.id); !ok || len(prefabRoots(s)) != 1 {
		t.Fatal("one undo must bring the cube back")
	}
}
