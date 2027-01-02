package studio

import (
	"image"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestProjectHomeTemplates(t *testing.T) {
	s, home := startStudio(t)
	size := image.Pt(960, 600)
	s.paint(size)
	for _, tpl := range project.Templates {
		field := "sheet/template/" + tpl.ID
		i := slices.IndexFunc(s.buttons, func(b button) bool { return b.field == field })
		if i < 0 || !s.buttons[i].bounds.In(s.layer.Rect) {
			t.Fatal("template not visible", tpl.ID)
		}
		for j, b := range s.buttons {
			if j != i && b.bounds.Overlaps(s.buttons[i].bounds) {
				t.Fatal(tpl.ID, "overlaps", b.field)
			}
		}
		s.hit(center(s.buttons[i].bounds), size, false)
		if s.sheet.name != "newproject" || s.template().ID != tpl.ID || s.next != "" {
			t.Fatal("expected the name field for", tpl.ID)
		}
		s.sheetKey(platform.KeyEscape, false)
		s.paint(size)
		if s.sheet.home == nil {
			t.Fatal("Back must return to Projects")
		}
	}
	clickField(t, s, "sheet/template/platformer")
	typeSheet(s, "My platformer")
	s.sheetKey(platform.KeyEnter, false)
	if s.next != filepath.Join(home, "My platformer") {
		t.Fatal(s.next, s.sheet.problem)
	}
}

func TestProjectHomeSearchAndNames(t *testing.T) {
	s, home := startStudio(t)
	opts := s.options()
	opts.Language = langPortuguese
	s.prefs = &opts
	var list []recentProject
	for _, name := range []string{"Lift", "Player", "Cube", "Floor", "Camera", "Sun"} {
		list = append(list, recentProject{filepath.Join(home, name), name})
	}
	if err := s.storeRecent(list); err != nil {
		t.Fatal(err)
	}
	s.openProjects()
	var snapshot AccessibilitySnapshot
	s.access.publish = func(a AccessibilitySnapshot) { snapshot = a }
	size := image.Pt(960, 600)
	s.paint(size)
	if s.sheet.shown < 5 {
		t.Fatal("too few recent projects", s.sheet.shown)
	}
	if !slices.ContainsFunc(snapshot.Controls, func(c AccessibleControl) bool {
		return c.ID == "row/sheet/projects/"+list[0].Path && c.Name == "Lift"
	}) {
		t.Fatal("the project name must not be translated")
	}
	s.sheetKey(platform.KeyPageDown, false)
	s.sheetKey(platform.KeyDown, false)
	s.paint(size)
	if s.sheet.index != 5 || s.sheet.top == 0 {
		t.Fatal("the keyboard did not reveal the last row")
	}
	for _, item := range list {
		s.editSheet(item.Name)
		s.paint(size)
		if len(s.sheet.all) != 1 || s.sheet.all[0].open() {
			t.Fatal("missing folder", item.Name)
		}
		clickField(t, s, "sheet/projects/"+item.Path+"/close")
	}
	s.paint(size)
	if s.sheet.text != "" || s.sheet.ask != "" || len(s.sheet.all) != 1 || !s.sheet.all[0].heading {
		t.Fatal("a stale filter hides the initial state")
	}
}
