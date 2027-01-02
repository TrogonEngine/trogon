package screen_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
)

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Saving a file, or a form it uses, changes the window, and saving a mistake
// does not.
func TestScreenReloadsOnSave(t *testing.T) {
	dir, player := t.TempDir(), state.NewSignal("Ada")
	write(t, dir, "a.screen", `Column { TextField { id: name; value: player }; Title { id: t } }`)
	write(t, dir, "Title.screen", `Text { id: text; text: "one" }`)
	s := screen.Open("a.screen", screen.Options{Files: os.DirFS(dir), Data: screen.Data{Values: map[string]any{"player": player}}})
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	loads := 0
	s.OnLoad = func(error) { loads++ }
	s.Watch(time.Millisecond)
	a := app.New()
	a.SetRoot(s)
	a.Frame()
	a.Window().Context().RequestFocus(s.Widget("name"))

	wait := func(n int) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); loads < n; a.Frame() {
			if time.Now().After(end) {
				t.Fatalf("no reload %d", n)
			}
			time.Sleep(time.Millisecond)
		}
	}
	text := func() string { return s.Widget("t.text").(*primitives.TextWidget).Content() }

	old := s.Widget("name")
	write(t, dir, "Title.screen", `Text { id: text; text: "second" }`)
	wait(1)
	if text() != "second" {
		t.Errorf("text is %q", text())
	}
	field := s.Widget("name").(*textfield.Widget)
	if field == old || !a.Window().Context().IsFocused(field) {
		t.Error("the field lost the focus")
	}

	write(t, dir, "Title.screen", `Text { id: text; text: }`)
	wait(2)
	if s.Err() == nil || !strings.Contains(s.Err().Error(), "Title.screen:1:") || text() != "second" {
		t.Errorf("after a mistake: text %q, error %v", text(), s.Err())
	}

	write(t, dir, "Title.screen", `Text { id: text; text: "third time" }`)
	wait(3)
	if s.Err() != nil || text() != "third time" {
		t.Errorf("after the fix: text %q, error %v", text(), s.Err())
	}

	a.SetRoot(primitives.Box())
	write(t, dir, "Title.screen", `Text { id: text; text: "4" }`)
	for range 20 {
		time.Sleep(time.Millisecond)
		a.Frame()
	}
	if loads != 3 {
		t.Error("it reloads outside a window")
	}
}

func TestScreenShowsWhyItCannotStart(t *testing.T) {
	s := screen.Open("a.screen", screen.Options{Files: os.DirFS(t.TempDir())})
	if s.Err() == nil || s.View() != nil || len(s.Children()) != 1 || s.Widget("x") != nil {
		t.Fatal("want an error and a text with it")
	}
	if s.Reload() == nil {
		t.Error("want the error again")
	}
}

// An anchored screen leaves the rest of the window to what is below it.
func TestScreenAnchor(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.screen", `Spacer { id: box; width: 100; height: 50; anchor: bottomRight; x: 10; y: 5 }`)
	s := screen.Open("a.screen", screen.Options{Files: os.DirFS(dir)})
	a := app.New()
	a.Window().HandleResize(800, 600)
	a.SetRoot(s)
	a.Frame()
	got := s.View().Root.(*primitives.SizedWidget).Bounds()
	if size := s.Bounds().Size(); got.Max.X != size.Width-10 || got.Max.Y != size.Height-5 || got.Width() != 100 {
		t.Errorf("at %v in %v", got, size)
	}
}
