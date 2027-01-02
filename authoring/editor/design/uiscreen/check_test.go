package uiscreen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
)

func TestLocales(t *testing.T) {
	all, err := Locales(fstest.MapFS{
		"en.json": {Data: []byte(`{"menu.save": "Save"}`)}, "de.json": {Data: []byte(`{"menu.save": "Speichern"}`)}, "notes.txt": {},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range all {
		s, ok := l.Text("menu.save")
		if _, none := l.Text("menu.none"); !ok || none {
			t.Errorf("%s: it has %v, %v", l.Name, ok, none)
		}
		got = append(got, l.Name+" "+s)
	}
	if len(got) != 3 || got[0] != "en Save" || !strings.HasPrefix(got[1], "pseudo [Save") || got[2] != "de Speichern" {
		t.Errorf("got %q", got)
	}
	if all, err := Locales(fstest.MapFS{}); len(all) != 0 || err != nil {
		t.Errorf("no catalogues: %v, %v", all, err)
	}
	if _, err := Locales(fstest.MapFS{"en.json": {Data: []byte("{")}}); err == nil {
		t.Error("a broken catalogue is fine")
	}
}

func openScreen(t *testing.T, root, name string, o screen.Options) *Session {
	t.Helper()
	s, err := Open(start(t), root, name, o, document.Recovery{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// A button that is right in English is too small in German, and a row too
// wide for 4:3.
func TestCheck(t *testing.T) {
	root := t.TempDir()
	const src = `Column {
    Row {
        width: 110
        Button { id: save; textKey: "menu.save" }
        Button { id: no; textKey: "menu.no" }
    }
    Row { Spacer { id: left; width: 600 }; Spacer { id: right; width: 600 } }
}`
	if err := os.WriteFile(filepath.Join(root, "a.screen"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	en := Locale{"en", func(k string) (string, bool) { return map[string]string{"menu.save": "OK", "menu.no": "No"}[k], true }}
	de := Locale{"de", func(k string) (string, bool) {
		return map[string]string{"menu.save": "Speichern", "menu.no": "Verwerfen"}[k], true
	}}
	s := openScreen(t, root, "a.screen", screen.Options{Data: screen.Data{Text: en.Text}})
	for _, p := range s.Problems() {
		t.Errorf("at the chosen size: %s", p.Text)
	}
	got := strings.Join(s.Check([]Locale{en, de}), "\n")
	for _, want := range []string{"1280 × 720, de", "960 × 720, en"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %s in\n%s", want, got)
		}
	}
	if strings.Contains(got, "1280 × 720, en") || strings.Contains(got, "1680") {
		t.Errorf("got\n%s", got)
	}
}

// The example is right in all its languages.
func TestExample(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../examples/minimal")); err != nil {
		t.Fatal(err)
	}
	locales, err := Locales(os.DirFS(filepath.Join(root, LocaleDir)))
	if err != nil || len(locales) != 3 {
		t.Fatal(len(locales), err)
	}
	s := openScreen(t, root, "screens/hud.screen", screen.Options{
		Files: game.Files(os.DirFS(filepath.Join(root, "screens"))), Data: screen.Data{Text: locales[0].Text},
	})
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	for _, p := range s.Check(locales) {
		t.Error(p)
	}
}
