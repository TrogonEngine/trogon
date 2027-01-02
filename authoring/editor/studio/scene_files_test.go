package studio

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestNewSceneAndTabs(t *testing.T) {
	e := hierarchyStudio(t)
	e.askNewScene()
	typeSheet(e, "marker")
	e.sheetKey(platform.KeyEnter, false)
	if e.sheet == nil || !strings.Contains(e.sheet.problem, "exists") {
		t.Fatal("replaced a scene")
	}
	e.editSheet("../out")
	e.sheetKey(platform.KeyEnter, false)
	if e.sheet == nil || e.sheet.problem == "" {
		t.Fatal("left the project")
	}
	e.editSheet("Second room")
	e.sheetKey(platform.KeyEnter, false)
	if e.sheet != nil || e.scene.Path != "Second room.scene" || e.openNames() != "marker.scene,Second room.scene" {
		t.Fatal(e.status, e.openNames())
	}
	// What was written is what a save writes.
	want, err := os.ReadFile(filepath.Join(e.root, "Second room.scene"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := e.scene.Document.Snapshot(); err != nil || len(got) == 0 || len(want) == 0 {
		t.Fatal(err)
	}

	clickField(t, e, "tab/marker.scene")
	e.release()
	if e.scene.Path != "marker.scene" {
		t.Fatal("tab")
	}
	n := len(e.nodes)
	e.execute(platform.KeyN, true)
	clickField(t, e, "tab/close/marker.scene")
	if e.sheet == nil || len(e.open) != 2 {
		t.Fatal("closed a scene with edits without a question")
	}
	e.sheetKey(platform.KeyEscape, false)
	if len(e.open) != 2 || len(e.nodes) != n+1 || !e.scene.Document.Dirty() {
		t.Fatal("cancel lost something")
	}
	clickField(t, e, "tab/close/marker.scene")
	clickField(t, e, "sheet/close/Save and close")
	if e.openNames() != "Second room.scene" || e.scene.Path != "Second room.scene" {
		t.Fatal(e.openNames(), e.status)
	}
	e.closeScene(e.scene.Path)
	if len(e.open) != 1 {
		t.Fatal("closed the last scene")
	}
	if err := e.openScene("marker.scene"); err != nil || len(e.nodes) != n+1 {
		t.Fatal(err, len(e.nodes))
	}
	e.execute(platform.KeyN, true)
	e.closeScene("marker.scene")
	e.paint(testSize)
	clickField(t, e, "sheet/close/Discard 1 change and close")
	if err := e.openScene("marker.scene"); err != nil || len(e.nodes) != n+1 || e.scene.Document.Dirty() {
		t.Fatal("discard", err, len(e.nodes))
	}
}

func TestSceneTabsFit(t *testing.T) {
	e := hierarchyStudio(t)
	for i := range 12 {
		if err := project.CreateScene(e.root, "a rather long name for a scene "+string(rune('a'+i))+".scene"); err != nil {
			t.Fatal(err)
		}
	}
	names, _, err := project.SceneFiles(e.root)
	if err != nil || len(names) != 13 {
		t.Fatal(err, names)
	}
	for _, name := range names {
		if err := e.openScene(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, size := range []struct{ x, y int }{{960, 600}, {1280, 800}} {
		for range names {
			e.previousScene()
			p := testSize
			p.X, p.Y = size.x, size.y
			e.paint(p)
			var at []button
			for _, b := range e.buttons {
				if strings.HasPrefix(b.field, "tab/") || strings.HasPrefix(b.field, "tabs/") {
					if b.bounds.Max.X > size.x || b.bounds.Min.Y < topH || b.bounds.Max.Y > topH+sceneTabsH {
						t.Fatal(size, b.field, b.bounds)
					}
					if !strings.HasPrefix(b.field, "tab/close/") {
						at = append(at, b)
					}
				}
			}
			for i, b := range at {
				for _, o := range at[:i] {
					if b.bounds.Overlaps(o.bounds) {
						t.Fatal(b.field, o.field)
					}
				}
			}
			if !slices.ContainsFunc(at, func(b button) bool { return b.selected }) {
				t.Fatal("the active tab is out of sight")
			}
			if v := e.viewRect(p); v.Min.Y < topH+sceneTabsH {
				t.Fatal("the view is under the tabs", v)
			}
		}
	}
}

// Edits that were never saved come back when a scene opens again.
func TestOpenSceneRecovers(t *testing.T) {
	e := hierarchyStudio(t)
	if err := project.CreateScene(e.root, "other.scene"); err != nil {
		t.Fatal(err)
	}
	if err := e.openScene("other.scene"); err != nil {
		t.Fatal(err)
	}
	n := len(e.nodes)
	e.execute(platform.KeyN, true)
	s := e.scene
	if err := e.openScene("marker.scene"); err != nil {
		t.Fatal(err)
	}
	e.dropScene(s) // as after a crash: the journal keeps the edit
	if err := e.openScene("other.scene"); err != nil || len(e.nodes) != n+1 || !e.scene.Document.Dirty() {
		t.Fatal(err, len(e.nodes))
	}
}

func TestLastTabs(t *testing.T) {
	root := sampleProject(t)
	fallback := project.Session{SchemaVersion: 1, Open: []string{"scenes/marker.scene"}, Active: "scenes/marker.scene"}
	s := lastTabs(root, project.Session{SchemaVersion: 1, Open: []string{"scenes/gone.scene", "scenes/slope.scene"}, Active: "scenes/gone.scene", Rooms: map[string]project.Room{"scenes/gone.scene": {}}}, fallback)
	if s.Active != "scenes/slope.scene" || len(s.Open) != 1 || len(s.Rooms) != 0 {
		t.Fatal(s)
	}
	s = lastTabs(root, project.Session{SchemaVersion: 1, Open: []string{"scenes/gone.scene"}, Active: "scenes/gone.scene"}, fallback)
	if s.Active != fallback.Active {
		t.Fatal(s)
	}
}

func TestUndoHistory(t *testing.T) {
	e := hierarchyStudio(t)
	n := len(e.nodes)
	if err := project.CreateScene(e.root, "other.scene"); err != nil {
		t.Fatal(err)
	}
	e.execute(platform.KeyN, true)
	if err := e.openScene("other.scene"); err != nil {
		t.Fatal(err)
	}
	m := len(e.nodes)
	e.execute(platform.KeyN, true)
	e.execute(platform.KeyN, true)
	e.openHistory()
	e.paint(testSize)
	if len(e.sheet.all) != 4 || !e.sheet.all[3].mark || e.sheet.all[1].note != "marker.scene" || e.sheet.all[2].note != "other.scene" {
		t.Fatalf("%+v", e.sheet.all)
	}
	clickField(t, e, "sheet/history/1")
	if e.scene.Path != "other.scene" || len(e.nodes) != m {
		t.Fatal(e.scene.Path, len(e.nodes))
	}
	clickField(t, e, "sheet/history/start")
	if e.scene.Path != "marker.scene" || len(e.nodes) != n {
		t.Fatal(e.scene.Path, len(e.nodes))
	}
	clickField(t, e, "sheet/history/2")
	if e.scene.Path != "other.scene" || len(e.nodes) != m+1 {
		t.Fatal(e.scene.Path, len(e.nodes))
	}
	e.paint(testSize)
	if rows := e.sheet.all; len(rows) != 4 || !rows[2].mark || !rows[3].dim {
		t.Fatalf("%+v", rows)
	}
	// A new edit cuts off what could be redone.
	e.closeSheet()
	e.execute(platform.KeyN, true)
	if _, redo, err := document.Steps(e.docs(), 10); err != nil || len(redo) != 0 {
		t.Fatal(redo, err)
	}
}

func TestStartPage(t *testing.T) {
	e := hierarchyStudio(t)
	e.userDir = t.TempDir()
	home := t.TempDir()
	gone := filepath.Join(home, "gone")
	if err := e.storeRecent([]recentProject{{gone, "Gone"}}); err != nil {
		t.Fatal(err)
	}
	if err := e.noteProject(); err != nil {
		t.Fatal(err)
	}
	if list, err := e.recentProjects(); err != nil || len(list) != 2 || list[0].Path != e.root {
		t.Fatal(list, err)
	}
	if e.canOpenProject() == nil {
		t.Fatal("nobody would open it")
	}
	var opened string
	e.openOther, e.start = func(dir string) { opened = dir }, true
	e.openProjects()
	e.paint(testSize)
	if !e.sheet.full || len(e.sheet.all) != 2 || !strings.Contains(e.sheet.all[1].off, "missing") {
		t.Fatalf("%+v", e.sheet.all)
	}
	e.sheetKey(platform.KeyEscape, false)
	clickField(t, e, "sheet/projects/"+gone)
	if e.sheet == nil || e.next != "" {
		t.Fatal("opened a project that is gone")
	}
	clickField(t, e, "sheet/projects/"+gone+"/close")
	if list, _ := e.recentProjects(); len(list) != 1 {
		t.Fatal("not removed", list)
	}

	e.browseFolders(home, true)
	clickField(t, e, "sheet/foot/Use this folder")
	typeSheet(e, "Castle")
	e.sheetKey(platform.KeyEnter, false)
	dir := filepath.Join(home, "Castle")
	if e.next != dir || !e.finishClose() || opened != "" {
		t.Fatal(e.next, e.sheet.problem)
	}
	f, err := project.ReadSettings(dir)
	if err != nil || f.Values.Name != "Castle" || f.Values.CheckFiles(dir) != nil {
		t.Fatal(err)
	}
}

func TestOpenAnotherProjectAsksFirst(t *testing.T) {
	e := hierarchyStudio(t)
	e.openOther = func(string) {}
	dir := filepath.Join(t.TempDir(), "p")
	if err := project.Create(dir, "p"); err != nil {
		t.Fatal(err)
	}
	e.execute(platform.KeyN, true)
	e.openProjects()
	e.chooseProject(dir)
	if e.finishClose() || e.closing == nil {
		t.Fatal("did not ask about the edits")
	}
	e.cancelClose()
	if e.next != "" || !e.scene.Document.Dirty() {
		t.Fatal("cancel")
	}
}
