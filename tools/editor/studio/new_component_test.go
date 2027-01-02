package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestNewGoComponent(t *testing.T) {
	s := partStudio(t)
	s.root = t.TempDir()
	var opened []string
	s.out.openFile = func(path string, _ int) error { opened = append(opened, path); return nil }
	selectObjects(t, s, 1)
	before := docBytes(t, s)
	clickField(t, s, "part/add")
	s.menu.body.(*listBox).items[len(s.menu.body.(*listBox).items)-1].do()
	if s.sheet == nil || s.sheet.name != "newcomponent" {
		t.Fatal("no question")
	}
	typeSheet(s, "../bad")
	s.execute(platform.KeyEnter, false)
	if s.sheet.name != "newcomponent" || s.sheet.problem == "" || len(opened) != 0 {
		t.Fatal("took a bad name")
	}
	s.askNewComponent()
	typeSheet(s, "Health")
	s.execute(platform.KeyEnter, false)
	want := filepath.Join(s.root, "components", "health", "health.go")
	if s.sheet == nil || s.sheet.name != "madecomponent" || len(opened) != 1 || opened[0] != want {
		t.Fatal(s.status, opened)
	}
	data, err := os.ReadFile(want)
	if err != nil || !strings.Contains(string(data), "type Health struct") {
		t.Fatal(err)
	}
	clickField(t, s, "sheet/foot/Open the file")
	if len(opened) != 2 {
		t.Fatal("open again")
	}
	if string(before) != string(docBytes(t, s)) || s.scene.Document.Dirty() {
		t.Fatal("the scene must not change")
	}
}
