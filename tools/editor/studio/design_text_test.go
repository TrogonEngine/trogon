package studio

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	uibutton "github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

const translated = `Stack {
    Text { id: hp; textKey: "hud.health"; x: 80; y: 60 }
    Text { id: days; textKey: "days"; x: 80; y: 160 }
    Text { id: hello; textKey: "hello"; x: 80; y: 260 }
    Text { id: own; text: "Own"; x: 80; y: 360 }
}
`

const (
	english = "{\n  \"hud.health\": \"Health\",\n  \"days\": {\"one\": \"{count} day\", \"other\": \"{count} days\"},\n  \"hello\": \"Hello {name}\"\n}\n"
	german  = "{\n    \"hud.health\": \"Leben\",\n    \"hud.other\": \"Anderes\"\n}\n"
)

type texts struct {
	layoutAuthor
	root string
}

func textStudio(t *testing.T) texts {
	t.Helper()
	root := t.TempDir()
	for name, text := range map[string]string{"ui/settings.screen": translated, "ui/other.screen": "Text { id: hp; textKey: \"hud.health\" }\n",
		"locale/en.json": english, "locale/de.json": german} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.s.paint(a.size)
	a.key(keyCanvas)
	a.step(0)
	return texts{a, root}
}

func (a texts) file(name string) string {
	a.t.Helper()
	data, err := os.ReadFile(filepath.Join(a.root, "locale", name))
	if err != nil {
		a.t.Fatal(err)
	}
	return string(data)
}

func (a texts) write(name, text string) {
	a.t.Helper()
	if err := os.WriteFile(filepath.Join(a.root, "locale", name), []byte(text), 0o644); err != nil {
		a.t.Fatal(err)
	}
}

func (a texts) language(name string) {
	a.t.Helper()
	d := &a.s.design
	for range d.locales {
		if d.locales[d.locale].Name == name {
			return
		}
		a.key(platform.KeyLeftControl, platform.KeyL)
	}
	if d.locales[d.locale].Name != name {
		a.t.Fatal("no language ", name)
	}
}

// open double-clicks a widget, and typed replaces its text and presses Enter.
func (a texts) open(id string) {
	a.t.Helper()
	at := a.middle(id)
	a.click(at)
	a.click(at)
}

func (a texts) typed(s string) {
	a.t.Helper()
	if !a.s.design.desk.Typing() {
		a.t.Fatal("no field is open: ", a.s.design.s.Message())
	}
	for _, r := range s {
		a.send(image.Pt(640, 400), core.InputEvent{Kind: core.InputText, Device: core.DeviceKeyboard, X: float32(r)})
	}
	a.key(platform.KeyEnter)
}

func (a texts) shows(key, want string) {
	a.t.Helper()
	if got, _ := a.s.design.s.Options().Data.Text(key); got != want {
		a.t.Errorf("%s shows %q, not %q", key, got, want)
	}
}

func (a texts) says(want string) {
	a.t.Helper()
	if got := a.s.design.s.Message(); !strings.Contains(got, want) {
		a.t.Errorf("it says %q, not %q", got, want)
	}
}

func (a texts) undo() { a.t.Helper(); a.key(platform.KeyLeftControl, platform.KeyZ) }
func (a texts) redo() { a.t.Helper(); a.key(platform.KeyLeftControl, platform.KeyY) }

func TestTranslatedTextInPlace(t *testing.T) {
	a := textStudio(t)
	d := &a.s.design
	a.language("de")
	wide := d.s.Rect(d.s.File().Root.Kids()[0]).Width()
	a.open("hp")
	a.typed("Lebensenergie \"voll\"")
	want := strings.Replace(german, `"Leben"`, `"Lebensenergie \"voll\""`, 1)
	if d.desk.Typing() || a.file("de.json") != want || a.file("en.json") != english {
		t.Fatalf("typing %v:\n%s", d.desk.Typing(), a.file("de.json"))
	}
	a.shows("hud.health", `Lebensenergie "voll"`)
	if now := d.s.Rect(d.s.File().Root.Kids()[0]).Width(); now <= wide {
		t.Error("the canvas still has the old text")
	}
	if !strings.HasPrefix(a.s.status, "Saved in de.json    /    Fits") {
		t.Error("nothing says whether it fits: ", a.s.status)
	}
	if d.s.Text() != translated || d.s.Dirty() {
		t.Error("the screen has changed:\n", d.s.Text())
	}

	// The test language is made from the English one.
	a.language("pseudo")
	a.open("hp")
	a.typed("Life")
	if !strings.Contains(a.file("en.json"), `"hud.health": "Life"`) || a.file("de.json") != want {
		t.Error(a.file("en.json"))
	}

	// A key that German lacks goes to the German file.
	a.language("de")
	a.open("hello")
	a.typed("Hallo {name}")
	if !strings.HasPrefix(a.s.status, "Added hello to de.json    /    ") {
		t.Error(a.s.status)
	}
	if a.file("de.json") != strings.Replace(want, `"Anderes"`, "\"Anderes\",\n    \"hello\": \"Hallo {name}\"", 1) {
		t.Error(a.file("de.json"))
	}
	for range 3 {
		a.undo()
		if !strings.HasPrefix(a.s.status, "Undone in ") || d.s.Message() != "" {
			t.Error(a.s.status, d.s.Message())
		}
	}
	if a.file("de.json") != german || a.file("en.json") != english {
		t.Error("undone:\n", a.file("de.json"), a.file("en.json"))
	}
}

// Edits of the screen and of the language files are undone in the order in
// which they were made, and a new edit ends what could be redone.
func TestTranslatedTextUndoOrder(t *testing.T) {
	a := textStudio(t)
	d := &a.s.design
	a.language("de")
	type state struct{ screen, german string }
	now := func() state { return state{d.s.Text(), a.file("de.json")} }
	all := []state{now()}
	did := func() {
		t.Helper()
		if now() == all[len(all)-1] {
			t.Fatal("nothing has changed: ", d.s.Message())
		}
		all = append(all, now())
	}
	a.open("hp")
	a.typed("Eins")
	did()
	a.key(platform.KeyRight) // moves it
	did()
	a.open("hp")
	a.typed("Zwei")
	did()
	a.open("hp")
	a.typed("Drei")
	did()
	a.key(platform.KeyRight) // not one step with the first move
	did()
	for range 2 {
		for i := len(all) - 2; i >= 0; i-- {
			a.undo()
			if now() != all[i] {
				t.Fatalf("undo to %d:\n%s\n%s", i, d.s.Text(), a.file("de.json"))
			}
			if n := d.s.Selected(); n == nil || nodeID(n) != "hp" {
				t.Error("the selection is lost")
			}
		}
		a.undo() // nothing is left
		for i := 1; i < len(all); i++ {
			a.redo()
			if now() != all[i] {
				t.Fatalf("redo to %d:\n%s\n%s", i, d.s.Text(), a.file("de.json"))
			}
		}
	}
	a.shows("hud.health", "Drei")
	a.undo()
	a.undo()
	a.shows("hud.health", "Zwei")
	a.open("own")
	a.typed("New")
	a.redo()
	if a.shows("hud.health", "Zwei"); !strings.Contains(d.s.Text(), `"New"`) {
		t.Error("redo after a new edit")
	}
}

func TestTranslatedTextRefusals(t *testing.T) {
	a := textStudio(t)
	d := &a.s.design
	a.open("hello")
	a.typed("Hello")
	if !d.desk.Typing() || a.file("en.json") != english {
		t.Error("the placeholder is lost")
	}
	a.says("{name}")
	a.key(platform.KeyEscape)

	// Plural forms are named, with their file.
	a.open("days")
	if d.desk.Typing() || a.s.menu == nil || !strings.Contains(a.s.menu.title, "plural forms in en.json") {
		t.Error("plural forms open a field")
	}
	a.says("one, other")
	a.key(platform.KeyEscape)

	// Another program changes this text while the field is open.
	a.open("hp")
	theirs := strings.Replace(english, "Health", "Theirs", 1)
	a.write("en.json", theirs)
	a.typed("Mine")
	a.says("nother program")
	if a.file("en.json") != theirs {
		t.Error("their change is lost")
	}
	a.key(platform.KeyEscape)
	a.shows("hud.health", "Theirs")

	// It changes another one, which stays.
	a.open("hp")
	a.write("en.json", strings.Replace(theirs, "Hello", "Hi", 1))
	a.typed("Mine")
	mine := strings.Replace(strings.Replace(english, "Health", "Mine", 1), "Hello", "Hi", 1)
	if a.file("en.json") != mine {
		t.Error(a.file("en.json"))
	}
	a.shows("hello", "Hi {name}")

	// A broken file is left alone, and undo waits for it.
	a.write("en.json", "{\n  \"hud.health\": Mine\n}")
	a.undo()
	a.says("line 2")
	a.open("hp")
	if d.desk.Typing() {
		t.Error("a broken file opens")
	}
	a.write("en.json", mine)
	a.undo()
	a.shows("hud.health", "Theirs")

	// Undo does not take away what somebody else wrote, and goes on.
	a.redo()
	a.write("en.json", english)
	a.undo()
	a.says("stays as it is")
	if a.file("en.json") != english {
		t.Error("undo lost their change")
	}
	a.shows("hud.health", "Health")
}

// The menu and the inspector have the edit too, and the text is that of every
// screen. The steps of undo end with the screen.
func TestTranslatedTextMenuInspectorAndOtherScreen(t *testing.T) {
	a := textStudio(t)
	d := &a.s.design
	a.language("de")
	a.rightClick(a.middle("hp"))
	labels := ""
	for _, b := range a.s.buttons {
		if b.role == "menuitem" {
			labels += b.name + "\n"
		}
	}
	if !strings.Contains(labels, "Edit text in de.json\nUse a fixed text here instead\n") {
		t.Error(labels)
	}
	a.key(platform.KeyEscape)
	var edit *uibutton.Widget
	for _, b := range find[*uibutton.Widget](a.layoutAuthor) {
		if b.AccessibilityLabel() == "Edit text in de.json" {
			edit = b
		}
	}
	if edit == nil {
		t.Fatal("no button in the inspector")
	}
	c := edit.ScreenBounds().Center()
	a.click(d.editor.fromWidgets(c))
	a.typed("Kraft")
	if !strings.Contains(a.file("de.json"), `"Kraft"`) {
		t.Fatal(a.file("de.json"))
	}

	if err := a.s.switchScreen("ui/other.screen"); err != nil {
		t.Fatal(err)
	}
	a.s.paint(a.size)
	a.shows("hud.health", "Kraft")
	a.undo()
	if !strings.Contains(a.file("de.json"), `"Kraft"`) {
		t.Error("undo of another screen's step")
	}
	a.click(a.middle("hp"))
	a.key(platform.KeyEnter)
	a.typed("Leben")
	if a.file("de.json") != german || d.s.File().Root.Get("text").Kind != screen.NoValue {
		t.Error(a.file("de.json"))
	}
}
