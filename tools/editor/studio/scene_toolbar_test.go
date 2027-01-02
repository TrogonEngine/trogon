package studio

import (
	"image"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestEmptySceneAddObject(t *testing.T) {
	s := exampleStudio(t)
	s.execute(platform.KeyDelete, false)
	if len(s.nodes) != 0 {
		t.Fatal("expected an empty scene")
	}
	opts := s.options()
	opts.Shortcuts = "add.open Ctrl+Shift+H"
	s.prefs = &opts
	for _, name := range []string{"Cube", "Tile"} {
		s.paint(testSize)
		add := func(b button) bool { return b.field == "empty/add" }
		i := slices.IndexFunc(s.buttons, add)
		if i < 0 || !s.buttons[i].bounds.In(s.viewRect(s.size)) || s.buttons[i].shortcut != "Ctrl+Shift+H" {
			t.Fatal("the empty view should offer the remapped command")
		}
		s.hit(center(s.buttons[i].bounds), s.size, false)
		if s.menu == nil || s.menu.title != addTitle {
			t.Fatal("missing object picker")
		}
		menuPress(t, s, name)
		s.paint(testSize)
		if len(s.nodes) != 1 || slices.ContainsFunc(s.buttons, add) {
			t.Fatal("the empty prompt stayed after adding", name)
		}
		s.execute(platform.KeyZ, true)
		s.execute(keyFlat, false)
	}
}

func TestStudioToolbarLabels(t *testing.T) {
	s := exampleStudio(t)
	opts := s.options()
	opts.Language = langPortuguese
	s.prefs = &opts
	for _, w := range []int{960, 1179, 1180, 1440} {
		s.paint(image.Pt(w, 600))
		for _, word := range []string{"Salvar", "Jogar", "Mover", "Girar", "Escala", "Personagem", "marker.scene"} {
			shown := false
			for k := range s.labels.live {
				if k.text == word {
					shown = true
					break
				}
			}
			if !shown {
				t.Errorf("%q missing or cut at width %d", word, w)
			}
		}
	}
}
