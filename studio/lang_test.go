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
	l, err = readLanguage("# note\nSave\tSalvar\nCube\tCubo\ncube\tcubo\nAdded %w\tAdicionado: %w\nSelected %s\tSelecionado: %s\n%d objects\t%d objetos\nMoved %s by %d m\tMoveu %s por %d m\n")
	if err != nil {
		t.Fatal(err)
	}
	for from, want := range map[string]string{
		"Save": "Salvar", "Save.": "Salvar.", "Added cube": "Adicionado: cubo", "Selected Cube": "Selecionado: Cube",
		"3 objects    /    Save": "3 objetos    /    Salvar", "many objects": "many objects", "Save\nCube": "Salvar\nCubo",
		"Moved Big Box by -1.5 m": "Moveu Big Box por -1.5 m", "Unknown words": "Unknown words", "12.5": "12.5",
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
