package studio

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/filehistory"
)

// historyStudio opens a project that keeps the history of its files.
func historyStudio(t *testing.T) (*studio, *core.App) {
	t.Helper()
	e, a := libraryStudio(t, map[string][]byte{"rules.txt": []byte("one\ntwo\nthree\n")})
	e.showFileHistory()
	clickField(t, e, "sheet/foot/Keep file history")
	until(t, e, a, "first copy", func() bool { return e.versions.ready })
	return e, a
}

func writeProject(t *testing.T, e *studio, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.root, name), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readProject(t *testing.T, e *studio, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(e.root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func sheetText(e *studio) string {
	var out []string
	for _, r := range e.sheet.all {
		out = append(out, r.icon+" "+r.label+" "+r.off)
	}
	return strings.Join(out, "\n")
}

// picture keeps what is on screen, for a person to look at.
func picture(t *testing.T, e *studio, name string) {
	t.Helper()
	dir := os.Getenv("TROGON_STUDIO_PICTURES")
	if dir == "" {
		return
	}
	e.paint(testSize)
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, e.layer); err != nil {
		t.Fatal(err)
	}
}

func TestFileHistory(t *testing.T) {
	e, a := historyStudio(t)
	name := "assets/rules.txt"
	writeProject(t, e, name, "one\nTWO\nthree\nfour\n")
	until(t, e, a, "change", func() bool { return strings.Contains(sheetText(e), "rules.txt") })
	picture(t, e, "history")
	row := func() string {
		for _, r := range e.versions.rows {
			if r.Path == name {
				return fmt.Sprint(r.Seq)
			}
		}
		t.Fatal("no change of the file")
		return ""
	}
	clickField(t, e, "sheet/files-changed/"+row())
	until(t, e, a, "versions", func() bool { return len(e.sheet.all) == 2 })
	if !e.sheet.all[0].mark || !strings.HasPrefix(e.sheet.all[1].note, "First version") {
		t.Errorf("%+v", e.sheet.all)
	}
	picture(t, e, "versions")
	clickField(t, e, "sheet/versions/"+e.sheet.all[1].id)
	until(t, e, a, "comparison", func() bool { return strings.Contains(sheetText(e), "TWO") })
	if got := sheetText(e); !strings.Contains(got, "minus two") || !strings.Contains(got, "add TWO") || !strings.Contains(got, "add four") {
		t.Error(got)
	}
	picture(t, e, "compare")
	clickField(t, e, "sheet/foot/Go back to this version")
	until(t, e, a, "rollback", func() bool { return e.sheet.name == "files-changed" })
	if got := readProject(t, e, name); got != "one\ntwo\nthree\n" {
		t.Errorf("rolled back to %q", got)
	}
	picture(t, e, "undo")
	clickField(t, e, "sheet/foot/Undo the rollback")
	until(t, e, a, "undo", func() bool { return e.status == "The rollback is undone" })
	if got := readProject(t, e, name); got != "one\nTWO\nthree\nfour\n" {
		t.Errorf("undone to %q", got)
	}
	if e.canUndoRollback() {
		t.Error("undo twice")
	}
}

// A search finds a file whose last change is older than all in the list.
func TestFileHistoryOldChange(t *testing.T) {
	e := hierarchyStudio(t)
	l, err := filehistory.Open(e.root, filehistory.Config{}) // in memory
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := l.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	paths := []string{"old.txt"}
	for i := range historyListed + 10 {
		paths = append(paths, fmt.Sprintf("%d.txt", i))
	}
	for _, p := range paths {
		writeProject(t, e, p, "new")
	}
	if err := l.Update(paths); err != nil {
		t.Fatal(err)
	}
	e.versions.on, e.versions.ready = true, true
	if e.versions.rows, e.versions.since, err = allChanges(l); err != nil {
		t.Fatal(err)
	}
	e.showFileHistory()
	list := e.sheet.rows("")
	if last := list[len(list)-1]; !strings.HasPrefix(last.label, "Older changes") {
		t.Errorf("the list ends with %q", last.label)
	}
	if found := e.sheet.rows("old.txt"); len(found) != 2 || found[1].label != "old.txt" || found[1].do == nil {
		t.Errorf("%+v", found)
	}
	if found := e.sheet.rows("nowhere"); len(found) != 1 || found[0].label != "No changes of a file with this name" {
		t.Errorf("%+v", found)
	}
}

// A second click while the files go back is refused, however often it comes.
func TestFileHistorySecondClick(t *testing.T) {
	e, a := historyStudio(t)
	name := "assets/rules.txt"
	first := e.versions.rows
	writeProject(t, e, name, "changed\n")
	until(t, e, a, "change", func() bool { return len(e.versions.rows) > len(first) && e.versions.rows[0].Path == name })
	seq := e.versions.rows[0].Seq - 1
	e.rollBack(seq, name, false)
	for range 3 {
		e.rollBack(seq, name, false)
		if !e.versions.busy {
			t.Fatal("a refused click ends the rollback that runs")
		}
		if e.sheet.problem != "Wait for the other rollback" {
			t.Fatalf("refused with %q", e.sheet.problem)
		}
	}
	until(t, e, a, "rollback", func() bool { return strings.HasPrefix(e.status, "Rolled back") })
	if got := readProject(t, e, name); got != "one\ntwo\nthree\n" || e.versions.busy || !e.canUndoRollback() {
		t.Errorf("rolled back to %q, busy %v, undo %v", got, e.versions.busy, e.canUndoRollback())
	}
}

// Rolling everything back also shows the older scene in the open view.
func TestFileHistoryScene(t *testing.T) {
	e, a := historyStudio(t)
	before, n := readProject(t, e, "marker.scene"), len(e.nodes)
	e.closeSheet()
	e.execute(platform.KeyN, true)
	if len(e.nodes) == n {
		t.Fatal("nothing added")
	}
	e.showFileHistory()
	e.rollBack(0, "", false)
	if e.sheet.problem != "Save or undo your changes first" {
		t.Errorf("unsaved: %q", e.sheet.problem)
	}
	if err := e.saveAll(false); err != nil {
		t.Fatal(err)
	}
	writeProject(t, e, "assets/new.txt", "new")
	until(t, e, a, "changes", func() bool {
		got := sheetText(e)
		return strings.Contains(got, "marker.scene") && strings.Contains(got, "new.txt")
	})
	var first string
	for _, r := range e.versions.rows {
		if !strings.HasSuffix(r.Path, ".meta") {
			first = fmt.Sprint(r.Seq)
		}
	}
	clickField(t, e, "sheet/files-changed/"+first+"/undo")
	until(t, e, a, "plan", func() bool { return len(e.sheet.foot) == 2 })
	if got := sheetText(e); !strings.Contains(got, "marker.scene") || !strings.Contains(got, "trash assets/new.txt") {
		t.Error(got)
	}
	picture(t, e, "plan")
	clickField(t, e, "sheet/foot/"+e.sheet.foot[0].label)
	until(t, e, a, "rollback", func() bool { return e.sheet != nil && e.sheet.name == "files-changed" })
	if len(e.nodes) != n || e.unsaved() || readProject(t, e, "marker.scene") != before {
		t.Errorf("%d objects, want %d; unsaved %v; %s", len(e.nodes), n, e.unsaved(), e.status)
	}
	if _, err := os.Stat(filepath.Join(e.root, "assets/new.txt")); !os.IsNotExist(err) {
		t.Error("the new file stays", err)
	}
	// The scene goes on being edited and saved.
	e.closeSheet()
	e.execute(platform.KeyN, true)
	if err := e.saveAll(false); err != nil {
		t.Error(err)
	}
}

// The open screen follows a rollback, and the history goes on after a restart.
func TestFileHistoryScreen(t *testing.T) {
	e, a := historyStudio(t)
	e.closeSheet()
	old := `Column { Text { text: "old" } }`
	writeProject(t, e, "menu.screen", old)
	if err := e.openScreenFile("menu.screen"); err != nil {
		t.Fatal(err)
	}
	until(t, e, a, "added", func() bool { return len(e.versions.rows) > 0 && e.versions.rows[0].Path == "menu.screen" })
	seq := e.versions.rows[0].Seq
	e.rollBack(seq-1, "", false)
	until(t, e, a, "refusal", func() bool { return strings.Contains(e.status, "Close it first") })
	writeProject(t, e, "menu.screen", `Column { Text { text: "newer" } }`)
	until(t, e, a, "edit", func() bool { return e.versions.rows[0].Seq > seq })
	if err := e.reloadScreen(); err != nil || !strings.Contains(e.design.s.Text(), "newer") {
		t.Fatal(err, e.design.s.Text())
	}
	e.rollBack(seq, "menu.screen", false)
	until(t, e, a, "rollback", func() bool { return strings.HasPrefix(e.status, "Rolled back") })
	if readProject(t, e, "menu.screen") != old || !strings.Contains(e.design.s.Text(), `"old"`) || !e.design.on || e.unsaved() {
		t.Errorf("%q on %v unsaved %v", e.design.s.Text(), e.design.on, e.unsaved())
	}
}

func TestDiffLines(t *testing.T) {
	show := func(a, b string) string {
		var out strings.Builder
		for _, l := range diffLines(splitLines([]byte(a)), splitLines([]byte(b))) {
			if l.kind == 0 {
				l.kind = '~'
			}
			fmt.Fprintf(&out, "%c%s ", l.kind, l.text)
		}
		return strings.TrimSpace(out.String())
	}
	for _, c := range [][3]string{
		{"a\nb\nc", "a\nb\nc", ""},
		{"", "a", "+a"},
		{"a\n", "", "-a"},
		{"a\nb\nc", "a\nx\nc", " a -b +x  c"},
		{"1\n2\n3\n4\n5\n6\n7\n8", "0\n1\n2\n3\n4\n5\n6\n7\n9", "+0  1  2 ~  6  7 -8 +9"},
	} {
		if got := show(c[0], c[1]); got != strings.TrimSpace(c[2]) {
			t.Errorf("%q to %q: %q, want %q", c[0], c[1], got, c[2])
		}
	}
	long := strings.Repeat("x\n", 3000)
	if got := diffLines(splitLines([]byte("a\n"+long+"b")), splitLines([]byte("c\n"+strings.Repeat("y\n", 3000)+"d"))); len(got) != 6004 {
		t.Error(len(got))
	}
}

func TestReloadCharacter(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	e := a.s
	data := readProject(t, e, "mesh.character")
	writeProject(t, e, "mesh.character", data+"\n")
	if err := e.reloadCharacter(); err != nil || !e.char.on || e.char.ed.Dirty() || e.char.ed.Path() != "mesh.character" {
		t.Fatal(err, e.char.on)
	}
	e.paint(testSize)
	writeProject(t, e, "mesh.character", "{")
	if err := e.reloadCharacter(); err == nil || e.char.on {
		t.Fatal("shows a broken character", err)
	}
	e.paint(testSize)
}

// Studio goes on with the history of a project that has one. Two at once
// would write over each other.
func TestFileHistoryOpens(t *testing.T) {
	e, a := historyStudio(t)
	e.versions = fileHistory{}
	e.openFileHistory(core.NewTaskGroup(t.Context(), "second", nil))
	if !e.versions.on {
		t.Fatal("not opened")
	}
	until(t, e, a, "refusal", func() bool { return e.versions.err != nil })
	if got := e.versions.err.Error(); got != "another Studio keeps the history of this project" || e.versions.on {
		t.Error(got)
	}
}

func TestFileHistoryPortuguese(t *testing.T) {
	l := languages[langPortuguese]()
	for from, want := range map[string]string{
		"Kept since today 10:32": "Guardado desde hoje 10:32", "Today 10:32 compared with now": "Hoje 10:32 comparado com agora",
		"As before a.txt changed, yesterday 09:01": "Como antes de a.txt mudar, ontem 09:01", "Roll back 2 files": "Reverter 2 arquivos",
	} {
		if got := l.say(from); got != want {
			t.Errorf("%q: %q", from, got)
		}
	}
}
