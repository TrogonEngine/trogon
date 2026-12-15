package uiscreen

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gogpu/ui/screen"
	"github.com/trogonengine/core"
	store "github.com/trogonengine/core/world"
	"github.com/trogonengine/editor/document"
)

func start(t *testing.T) *core.App {
	t.Helper()
	a := core.NewApp(store.New())
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	return a
}

func set(t *testing.T, s *Session, gap float64) {
	t.Helper()
	s.Select(s.File().Root)
	if err := errors.Join(s.Set("gap", screen.NumberValue(gap)), s.Record()); err != nil {
		t.Fatal(err)
	}
}

// Edits survive a crash, and a save ends in the file.
func TestRecoverAndSave(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "ui", "menu.screen")
	s, err := Open(start(t), root, "ui/menu.screen", screen.Options{}, document.Recovery{})
	if err != nil {
		t.Fatal(err)
	}
	set(t, s, 7)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != s.Text() || s.Dirty() {
		t.Fatalf("saved %s", data)
	}
	set(t, s, 9)
	want := s.Text()
	if err := s.Close(); err != nil { // as in a crash: not saved
		t.Fatal(err)
	}

	if _, err := Open(start(t), root, "ui/menu.screen", screen.Options{}, document.Recovery{}); !errors.Is(err, document.ErrRecovery) {
		t.Fatalf("want the unsaved edits reported, got %v", err)
	}
	s, err = Open(start(t), root, "ui/menu.screen", screen.Options{}, document.Recovery{Replay: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if s.Text() != want || !s.Dirty() {
		t.Errorf("recovered %s", s.Text())
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != want {
		t.Errorf("saved %s", data)
	}
}

func TestSaveReportsAChangeOnDisk(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.screen")
	if err := os.WriteFile(path, []byte("Column {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(start(t), root, "a.screen", screen.Options{}, document.Recovery{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	set(t, s, 1)
	if err := os.WriteFile(path, []byte("Row {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); !errors.Is(err, ErrChanged) {
		t.Fatalf("got %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "Row {}\n" {
		t.Error("it replaced the change")
	}
	if err := s.Save(); err != nil {
		t.Error(err)
	}
}

func TestOpenStaysInTheProject(t *testing.T) {
	if _, err := Open(nil, t.TempDir(), "../a.screen", screen.Options{}, document.Recovery{}); err == nil {
		t.Error("want an error for a path outside the project")
	}
}

// A look that is saved is a form beside the screen. It replaces nothing.
func TestSaveLook(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ui", "title.screen"), []byte(`Text { text: "Hi"; Gold { scale: 0.5 } }`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(start(t), root, "ui/title.screen", screen.Options{}, document.Recovery{})
	if err != nil {
		t.Fatal(err)
	}
	s.Select(s.File().Root)
	if err := s.SaveLook("MyGold"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "ui", "MyGold.screen"))
	if err != nil || !strings.Contains(string(data), "Gold") || !strings.Contains(string(data), "0.5") {
		t.Errorf("saved %q, %v", data, err)
	}
	for _, name := range []string{"MyGold.screen", "../MyGold.screen", "title.screen"} {
		if err := s.WriteFile(name, "x"); err == nil {
			t.Errorf("%s is written", name)
		}
	}
}
