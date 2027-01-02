package uiscreen

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
)

func start(t *testing.T) *core.App {
	t.Helper()
	a := core.NewApp(store.NewPlugin())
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
		if err := s.WriteFile(name, "", "x"); err == nil {
			t.Errorf("%s is written", name)
		}
	}
}

// put writes the files of a folder ui and opens ui/title.screen.
func put(t *testing.T, files map[string]string) (root string, s *Session) {
	t.Helper()
	root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(root, "ui", name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, open(t, root, document.Recovery{})
}

func open(t *testing.T, root string, r document.Recovery) *Session {
	t.Helper()
	s, err := Open(start(t), root, "ui/title.screen", screen.Options{}, r)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func holds(t *testing.T, root, name, want string) {
	t.Helper()
	if data, err := os.ReadFile(filepath.Join(root, "ui", name)); err != nil || !strings.Contains(string(data), want) {
		t.Errorf("%s holds %q, %v", name, data, err)
	}
}

func ok(t *testing.T, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

const (
	title = "Text {\n    text: \"Hi\"\n    Warm {}\n}\n"
	warm  = "Effects {\n    // as a fire\n    Glow { color: \"#f80\" }\n}\n"
)

// The changes of a look survive a crash, and nothing asks for them once they are
// saved or given up.
func TestRecoverLook(t *testing.T) {
	root, s := put(t, map[string]string{"title.screen": title, "Warm.screen": warm})
	s.Select(s.File().Root)
	ok(t, s.EditLook("Warm"), s.Add("Shine {}"), s.Record(), s.Close()) // as in a crash
	holds(t, root, "Warm.screen", warm)
	if _, err := Open(start(t), root, "ui/title.screen", screen.Options{}, document.Recovery{}); !errors.Is(err, document.ErrRecovery) {
		t.Fatalf("want the unsaved look reported, got %v", err)
	}

	s = open(t, root, document.Recovery{Replay: true})
	if d, there := s.LookDraft(); !there || d.Name != "Warm" || !strings.Contains(d.Text, "Shine") || !strings.Contains(d.Text, "// as a fire") {
		t.Fatalf("recovered %+v", d)
	}
	ok(t, s.DoneLook(), s.Record())
	holds(t, root, "Warm.screen", "Shine")
	ok(t, s.Close())

	s = open(t, root, document.Recovery{})
	ok(t, s.EditLook("Warm"), s.Add("Fill {}"), s.Record(), s.CancelLook(), s.Record(), s.Close())
	s = open(t, root, document.Recovery{})
	defer func() { _ = s.Close() }()
	if _, there := s.LookDraft(); there || s.Dirty() {
		t.Error("Cancel leaves a draft")
	}
}

// Save writes the look too, and asks before it replaces the change of somebody
// else.
func TestSaveWithALook(t *testing.T) {
	root, s := put(t, map[string]string{"title.screen": title, "Warm.screen": warm})
	defer func() { _ = s.Close() }()
	s.Select(s.File().Root)
	ok(t, s.EditLook("Warm"), s.Add("Shine {}"), s.Save())
	holds(t, root, "Warm.screen", "Shine")
	if s.Dirty() {
		t.Error("there is something left to save")
	}
	ok(t, s.Add("Fill {}"), s.Record())
	ok(t, os.WriteFile(filepath.Join(root, "ui", "Warm.screen"), []byte("Glow {}\n"), 0o644))
	if err := s.Save(); !errors.Is(err, designer.ErrChanged) {
		t.Fatalf("got %v", err)
	}
	holds(t, root, "Warm.screen", "Glow {}\n")
	ok(t, s.Save())
	holds(t, root, "Warm.screen", "Fill")
	if all, _ := os.ReadDir(filepath.Join(root, "ui")); len(all) != 2 {
		t.Errorf("the folder has %v", all)
	}
}

// A look that cannot be opened again is kept, also when the screen is saved.
func TestRecoverLook_Broken(t *testing.T) {
	root, s := put(t, map[string]string{"title.screen": title, "Warm.screen": warm, "Part.screen": "Effects { Glow {} }\n"})
	s.Select(s.File().Root)
	ok(t, s.EditLook("Warm"), s.Add("Part {}"), s.Record(), s.Close())
	part := filepath.Join(root, "ui", "Part.screen")
	ok(t, os.WriteFile(part, []byte("Effects {"), 0o644))

	s = open(t, root, document.Recovery{Replay: true})
	if s.Message() == "" {
		t.Error("it does not say what is wrong")
	}
	s.Select(s.File().Root)
	ok(t, s.Set("text", screen.StringValue("Ho")), s.Record(), s.Save(), s.Close())
	holds(t, root, "title.screen", "Ho")

	ok(t, os.WriteFile(part, []byte("Effects { Glow {} }\n"), 0o644))
	s = open(t, root, document.Recovery{Replay: true})
	defer func() { _ = s.Close() }()
	if d, there := s.LookDraft(); !there || !strings.Contains(d.Text, "Part {}") {
		t.Errorf("recovered %+v", d)
	}
}

// Autosave writes the screen and leaves the look that is being changed for its
// author, who still gets it back after a crash.
func TestAutomaticSaveWithALook(t *testing.T) {
	root, s := put(t, map[string]string{"title.screen": title, "Warm.screen": warm})
	s.Select(s.File().Root)
	ok(t, s.Set("text", screen.StringValue("Ho")), s.EditLook("Warm"), s.Add("Shine {}"), s.Record())
	ok(t, s.SaveAutomatic())
	holds(t, root, "title.screen", "Ho")
	holds(t, root, "Warm.screen", warm)
	recorded, _, _ := s.journal.Text()
	for range 3 {
		ok(t, s.SaveAutomatic()) // nothing new to write
	}
	if text, draft, err := s.journal.Text(); err != nil || text != recorded || draft == nil || !strings.Contains(draft.Text, "Shine") {
		t.Fatalf("the journal holds %+v, %v", draft, err)
	}
	ok(t, s.Close()) // as in a crash

	s = open(t, root, document.Recovery{Replay: true})
	defer func() { _ = s.Close() }()
	if d, there := s.LookDraft(); !there || !strings.Contains(d.Text, "Shine") {
		t.Fatalf("recovered %+v", d)
	}
	ok(t, s.Save())
	holds(t, root, "Warm.screen", "Shine")
}

// A look stays recoverable when the screen cannot be saved.
func TestFailedSaveKeepsTheLook(t *testing.T) {
	root, s := put(t, map[string]string{"title.screen": title, "Warm.screen": warm})
	s.Select(s.File().Root)
	ok(t, s.Set("text", screen.StringValue("Ho")), s.EditLook("Warm"), s.Add("Shine {}"), s.Record())
	dir := filepath.Join(root, "ui")
	ok(t, os.Chmod(dir, 0o500))
	err := s.SaveAutomatic()
	ok(t, os.Chmod(dir, 0o700))
	if err == nil {
		t.Skip("the folder can be written without permission")
	}
	if _, draft, err := s.journal.Text(); err != nil || draft == nil {
		t.Fatalf("the journal holds %+v, %v", draft, err)
	}
	ok(t, s.Close())
}
