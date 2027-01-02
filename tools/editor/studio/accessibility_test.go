package studio

import (
	"image"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func accessSnapshot(t *testing.T, e *studio) AccessibilitySnapshot {
	t.Helper()
	size := image.Pt(1280, 800)
	var s AccessibilitySnapshot
	e.access.publish = func(snapshot AccessibilitySnapshot) { s = snapshot }
	e.paint(size)
	if s.Size != size || s.Title == "" || len(s.Controls) == 0 {
		t.Fatal("missing Studio snapshot", s)
	}
	seen := map[string]bool{}
	for _, c := range s.Controls {
		if c.ID == "" || seen[c.ID] || c.Name == "" || c.Role == "" || c.Bounds.Empty() || !c.Bounds.In(e.layer.Rect) {
			t.Errorf("invalid or repeated control %+v", c)
		}
		seen[c.ID] = true
	}
	return s
}

func TestAccessControls(t *testing.T) {
	e := openForUpdate(t, sampleProject(t), nil)
	e.execute(keyFlat, false) // the 2D view lists what it can add
	s := accessSnapshot(t, e)
	var enabled []string
	var save, marker AccessibleControl
	for i, c := range s.Controls {
		if !c.Disabled {
			enabled = append(enabled, c.ID)
		}
		if c.Name == "Save" {
			save = c
		}
		if b := e.buttons[e.access.order[i]]; b.key == platform.KeyN && b.ctrl {
			marker = c
		}
	}
	if !save.Disabled || marker.ID == "" {
		t.Fatal("expected disabled Save and add marker", s.Controls)
	}
	status := e.status
	e.hit(center(save.Bounds), s.Size, false)
	if e.status == status || e.status != "Everything is saved." {
		t.Fatal("disabled Save must only say why", e.status)
	}
	e.execute(platform.KeyEnter, true)
	if e.access.focus != enabled[0] {
		t.Fatal("wrong initial focus", e.access.focus)
	}
	e.access.shift = true
	e.execute(platform.KeyTab, false)
	e.access.shift = false
	if e.access.focus != enabled[len(enabled)-1] {
		t.Fatal("reverse wrap", e.access.focus)
	}
	for _, id := range enabled {
		e.execute(platform.KeyTab, false)
		if e.access.focus != id {
			t.Fatalf("focus %q want %q", e.access.focus, id)
		}
	}
	for range enabled {
		if e.access.focus == marker.ID {
			break
		}
		e.execute(platform.KeyRight, false)
	}
	s = accessSnapshot(t, e)
	focused := 0
	for _, c := range s.Controls {
		if c.Focused {
			focused++
			if c.ID != marker.ID {
				t.Fatal("focus mismatch", c)
			}
		}
	}
	if focused != 1 {
		t.Fatal("focus count", focused)
	}
	pt := marker.Bounds.Min.Add(image.Pt(1, 1))
	if e.layer.RGBAAt(pt.X, pt.Y) != rgba(theme.Jade) {
		t.Fatal("missing focus ring")
	}
	s.Controls[0].Name = "modified"
	before := len(e.nodes)
	e.execute(platform.KeyEnter, false)
	e.execute(platform.KeyEnter, false)
	if len(e.nodes) != before+1 {
		t.Fatal("action did not run exactly once", len(e.nodes), before)
	}
	if again := accessSnapshot(t, e); again.Controls[0].Name == "modified" || e.access.focus != marker.ID {
		t.Fatal("snapshot alias or lost focus")
	}
	e.execute(platform.KeyDelete, false)
	if len(e.nodes) != before+1 {
		t.Fatal("Delete reached scene behind focused control")
	}
	e.execute(platform.KeyEscape, false)
	if e.access.focus != "" {
		t.Fatal("Escape did not return to scene")
	}
}

func TestAccessModalAndEntry(t *testing.T) {
	e, _ := projectPanel(t)
	e.execute(platform.KeyPeriod, true)
	s := accessSnapshot(t, e)
	if s.Title != "Project settings" {
		t.Fatal("wrong panel", s.Title)
	}
	e.execute(platform.KeyEnter, true)
	for range s.Controls {
		if e.access.focus == "project/name" {
			break
		}
		e.execute(platform.KeyTab, false)
	}
	accessSnapshot(t, e)
	e.execute(platform.KeyEnter, false)
	if e.draft.input == nil || e.access.focus != "" {
		t.Fatal("did not transfer to text input")
	}
	e.searchText('X')
	e.execute(platform.KeyEnter, true)
	if e.draft.input != nil || e.access.focus != "" {
		t.Fatal("entry commit hijacked by controls")
	}
	e.execute(platform.KeyF, true)
	e.searchText('n')
	e.execute(platform.KeyEnter, true)
	if e.access.focus != "" || e.searching || e.query != "n" {
		t.Fatal("search commit hijacked by controls")
	}
	e.execute(platform.KeyEscape, false)
	e.execute(platform.KeyEscape, false)
	e.char.draft = &dialogueDraft{index: -1}
	s = accessSnapshot(t, e)
	for _, c := range s.Controls {
		if !strings.HasPrefix(c.ID, "dialogue/") {
			t.Fatal("exposed control behind modal", c)
		}
	}
	e.execute(platform.KeyTab, false)
	if e.access.focus != "" || e.char.draft.field != 1 {
		t.Fatal("modal did not own Tab")
	}
	e.execute(platform.KeyEscape, false)
	if e.char.draft != nil {
		t.Fatal("modal did not own Escape")
	}
}

func TestAccessViewsAndSettings(t *testing.T) {
	e, _ := projectPanel(t)
	e.apply = func(Settings) (Feeds, error) { return Feeds{}, nil }
	for _, view := range []int{1, 2, 0} {
		e.show(view)
		s := accessSnapshot(t, e)
		e.execute(platform.KeyEnter, true)
		if s.Title != views[view].name || e.access.focus == "" {
			t.Fatal("failed to focus", s.Title)
		}
		e.execute(platform.KeyEscape, false)
	}
	e.execute(platform.KeyComma, true)
	e.execute(platform.KeyF, true)
	for _, r := range "shortcut hints" {
		e.searchText(r)
	}
	e.execute(platform.KeyEnter, false)
	s := accessSnapshot(t, e)
	e.execute(platform.KeyEnter, true)
	for range s.Controls {
		if e.access.focus == "settings/hints" {
			break
		}
		e.execute(platform.KeyTab, false)
	}
	accessSnapshot(t, e)
	e.execute(platform.KeyEnter, false)
	s = accessSnapshot(t, e)
	for _, c := range s.Controls {
		if c.Focused && c.ID == "settings/hints" && c.Role == "switch" && !c.Selected && c.Value == "false" && !e.options().ShortcutHints {
			return
		}
	}
	t.Fatal("missing updated switch", s.Controls)
}

func TestCompactToolbarNames(t *testing.T) {
	e := openForUpdate(t, sampleProject(t), nil)
	var s AccessibilitySnapshot
	e.access.publish = func(snapshot AccessibilitySnapshot) { s = snapshot }
	e.paint(image.Pt(960, 600))
	for _, name := range []string{"Save", "Play", "Minimize window", "Maximize window", "Close window"} {
		seen := false
		for _, c := range s.Controls {
			if c.Name == name {
				seen = true
				break
			}
		}
		if !seen {
			t.Errorf("missing compact control %q", name)
		}
	}
}
