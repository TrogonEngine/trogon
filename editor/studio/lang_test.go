package studio

import (
	"strings"
	"testing"
)

func TestLanguages(t *testing.T) {
	if len(languages) != len(languageNames) {
		t.Fatal("a language without a name")
	}
	if _, err := readLanguage(portuguese); err != nil {
		t.Fatal(err)
	}
	l, err := readLanguage("# note\nSave\tSalvar\nCube\tCubo\ncube\tcubo\nAdded %w\tAdicionado: %w\nSelected %s\tSelecionado: %s\n%d objects\t%d objetos\nMoved %s by %d m\t%d m para %s\n")
	if err == nil {
		t.Fatal("marks in another order must be refused")
	}
	l, err = readLanguage("# note\nSave\tSalvar\nCube\tCubo\ncube\tcubo\nAdded %w\tAdicionado: %w\nSelected %s\tSelecionado: %s\n%d objects\t%d objetos\nMoved %s by %d m\tMoveu %s por %d m\nmany words\tmuitas palavras\n")
	if err != nil {
		t.Fatal(err)
	}
	for from, want := range map[string]string{
		"Save": "Salvar", "Save.": "Salvar.", "Added cube": "Adicionado: cubo", "Selected Cube": "Selecionado: Cube",
		"3 objects    /    Save": "3 objetos    /    Salvar", "many objects": "many objects", "Save\nCube": "Salvar\nCubo",
		"Moved Big Box by -1.5 m": "Moveu Big Box por -1.5 m", "Unknown words": "Unknown words", "Many words": "Muitas palavras", "12.5": "12.5",
	} {
		if got := l.say(from); got != want {
			t.Errorf("%q: %q, want %q", from, got, want)
		}
		if got := l.say(from); got != want {
			t.Errorf("again %q: %q", from, got)
		}
	}
	for _, bad := range []string{"Save", "Save\t", "Save\ta\nSave\tb", "%d a\tb"} {
		if _, err := readLanguage(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestPortugueseStudio(t *testing.T) {
	s := hierarchyStudio(t)
	o := s.options()
	o.Language = langPortuguese
	s.prefs = &o
	s.access.publish = func(a AccessibilitySnapshot) {
		for _, c := range a.Controls {
			if c.Name == "Save" {
				t.Error("the button still says Save")
			}
		}
	}
	s.paint(testSize)
	if got := (painter{e: s}).say("Save"); got != "Salvar" {
		t.Fatal(got)
	}
	if got := (painter{e: s}).own().say("Save"); got != "Save" {
		t.Fatal("an object named Save", got)
	}
	if strings.TrimSpace(portuguese) == "" {
		t.Fatal("empty")
	}
}

func TestSearchInPortuguese(t *testing.T) {
	s := hierarchyStudio(t)
	o := s.options()
	o.Language = langPortuguese
	s.prefs = &o
	l := &listBox{items: []listItem{{label: "Camera"}, {label: "Cube"}, {label: "Point light"}}}
	s.showBody("Add", testSize.Div(2), l)
	for query, want := range map[string]string{"camera": "Camera", "CÂM": "Camera", "cubo": "Cube", "luz pon": "Point light", "point": "Point light"} {
		l.search.text = query
		if rows := l.rows(); len(rows) != 1 || rows[0].label != want {
			t.Errorf("%q finds %v", query, rows)
		}
	}
	if !matches("salvar cena", s.both("Save scene as")) {
		t.Error("the command is not found")
	}
	if rows := s.matchingSettings(o.sections(), "idioma"); len(rows) != 1 {
		t.Error("the language setting", len(rows))
	}
}

// The language changes while a screen is open, and the panels of UI Design
// follow without losing the screen.
func TestDeskSpeaksPortuguese(t *testing.T) {
	a, _ := designSettings(t)
	s := a.s
	was, file := s.design.editor, s.design.s
	o := s.options()
	o.Language = langPortuguese
	s.apply = func(Settings) (Feeds, error) { return Feeds{}, nil }
	s.change(o)
	if s.design.editor == was || s.design.editor == nil || s.design.s != file || !s.design.on {
		t.Fatal("the view is not made again")
	}
	s.paint(testSize)
}

func TestTerrainToolsPortuguese(t *testing.T) {
	l := languages[langPortuguese]()
	for from, want := range map[string]string{
		"Move layer 2 to 1 · river": "Mover camada 2 para 1 · rio",
		"Brush presets":             "Predefinições de pincel",
		"Only grass":                "Somente grama",
		"Except path":               "Exceto caminho",
		"Terrain · sculpt":          "Terreno · escultura",
		"16 m patches · 96 m view · 24.5 m physics": "Trechos de 16 m · visão de 96 m · física de 24.5 m",
	} {
		if got := l.say(from); got != want {
			t.Errorf("%q: got %q, want %q", from, got, want)
		}
	}
}
