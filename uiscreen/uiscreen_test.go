package uiscreen

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/core"
	store "github.com/trogonengine/core/world"
	"github.com/trogonengine/editor/document"
	"github.com/trogonengine/ui/screen"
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
	t.Run("clean", func(t *testing.T) { saveOverExternalChange(t, false) })
	t.Run("edited", func(t *testing.T) { saveOverExternalChange(t, true) })
}

func saveOverExternalChange(t *testing.T, edited bool) {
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
	if edited {
		set(t, s, 1)
	}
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
	if data, err := os.ReadFile(path); err != nil || string(data) != s.Text() || s.Dirty() {
		t.Fatalf("confirmed overwrite failed: %q, %v", data, err)
	}
}

func TestOpenStaysInTheProject(t *testing.T) {
	if _, err := Open(nil, t.TempDir(), "../a.screen", screen.Options{}, document.Recovery{}); err == nil {
		t.Error("want an error for a path outside the project")
	}
}

func TestAutomaticSaveConflict(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.screen")
	if err := os.WriteFile(path, []byte("Column {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(start(t), root, "a.screen", screen.Options{}, document.Recovery{})
	if err != nil {
		t.Fatal(err)
	}
	set(t, s, 3)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("Row {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err = Open(start(t), root, "a.screen", screen.Options{}, document.Recovery{Replay: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	for i := range 4 {
		if i == 2 {
			if err := s.Save(); !errors.Is(err, ErrChanged) {
				t.Fatal("expected manual warning", err)
			}
		}
		if err := s.SaveAutomatic(); !errors.Is(err, document.ErrExternal) {
			t.Fatal(i, err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "Row {}\n" || !s.Dirty() {
			t.Fatal(err, string(data))
		}
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
}

func TestUntouchedScreenTemplate(t *testing.T) {
	root := t.TempDir()
	s, err := Open(start(t), root, "new.screen", screen.Options{}, document.Recovery{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if s.Edited() {
		t.Fatal("untouched template")
	}
	if err := s.FlushJournal(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAutomatic(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "new.screen")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created untouched file", err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "new.screen")); err != nil {
		t.Fatal(err)
	}
}
