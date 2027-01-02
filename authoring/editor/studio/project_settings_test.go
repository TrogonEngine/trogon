package studio

import (
	"encoding/json"
	"image"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func projectPanel(t *testing.T) (*studio, func(string)) {
	t.Helper()
	// Test settings from a project without any startup overrides.
	root := sampleProject(t)
	if err := os.Remove(filepath.Join(root, project.SettingsFile)); err != nil {
		t.Fatal(err)
	}
	e := openForUpdate(t, root, nil)
	prefs := DefaultSettings()
	e.prefs = &prefs
	e.apply = func(Settings) (Feeds, error) {
		t.Fatal("project draft reached personal preferences")
		return Feeds{}, nil
	}
	size := image.Pt(960, 600)
	return e, func(id string) {
		t.Helper()
		e.paint(size)
		for _, b := range e.buttons {
			if !b.bounds.In(e.layer.Rect) {
				t.Fatal("control out of bounds", b.field, b.bounds)
			}
			if b.field == id {
				e.hit(center(b.bounds), size, false)
				return
			}
		}
		t.Fatal("missing control", id)
	}
}

func TestProjectPanelApplyAndInherit(t *testing.T) {
	e, click := projectPanel(t)
	initial := e.personal()
	before := digests(t, e.root)
	e.execute(platform.KeyPeriod, true)
	if e.draft == nil || !e.busy() {
		t.Fatal("draft must block automatic restart")
	}
	click("project/name")
	for _, r := range "Éclair" {
		e.searchText(r)
	}
	e.execute(platform.KeyLeft, false)
	e.execute(platform.KeyBackspace, false)
	e.searchText('i')
	e.execute(platform.KeyEnter, false)
	click("settings/assets")
	click("project/scenes/choose")
	for _, r := range "plat" {
		e.searchText(r)
	}
	e.execute(platform.KeyEnter, false)
	click("project/screen-path/add")
	click("settings/shaded-cube")
	click("project/quality/Medium")
	click("settings/cube")
	click("project/grid3d/add")
	if !maps.Equal(before, digests(t, e.root)) || !e.options().Grid3D {
		t.Fatal("draft leaked into disk or viewport")
	}
	click("project/apply")
	if e.panelOpen || e.options().Grid3D || !e.view.hideGrid || e.personal() != initial {
		t.Fatal("wrong settings scope")
	}
	if e.path != "scenes/marker.scene,scenes/platform.scene" || e.screenPath != "screens/hud.screen" {
		t.Fatal("changed active sources")
	}
	r, err := e.snapshot()
	if err != nil || r.Scenes != e.path || r.Screen != e.screenPath {
		t.Fatal("handoff lost active files", err)
	}
	f, err := project.ReadSettings(e.root)
	if err != nil {
		t.Fatal(err)
	}
	s := f.Values
	if s.Name != "Éclair" || s.Startup.Scenes[0] != "scenes/platform.scene" || s.Startup.Screen == nil || *s.Startup.Screen != "" || s.Rendering.Scale != 75 {
		t.Fatalf("saved %#v", s)
	}
	e.apply = func(s Settings) (Feeds, error) {
		if !s.Grid3D {
			t.Fatal("project override leaked into user file")
		}
		return Feeds{}, nil
	}
	e.execute(platform.KeyComma, true)
	click("settings/light")
	click("settings/theme/1")
	if e.options().Grid3D || e.options().Theme != 1 {
		t.Fatal("personal setting masked or override lost")
	}
	click("settings/project")
	click("settings/cube")
	click("project/grid3d/inherit")
	e.execute(platform.KeyS, true)
	if !e.options().Grid3D || e.view.hideGrid || len(e.shared.Values.Studio) != 0 {
		t.Fatal("reset did not inherit")
	}
}

func TestProjectPanelCancelReloadAndConflict(t *testing.T) {
	e, click := projectPanel(t)
	before := digests(t, e.root)
	click("project")
	click("project/version")
	e.searchText('2')
	click("project/cancel")
	if !maps.Equal(before, digests(t, e.root)) {
		t.Fatal("cancel wrote to project")
	}
	e.execute(platform.KeyPeriod, true)
	click("project/app-id")
	e.searchText('!')
	click("project/apply")
	if e.draft == nil || !e.draft.failed || !maps.Equal(before, digests(t, e.root)) {
		t.Fatal("invalid value committed")
	}
	click("settings/section-reset")
	manifest := filepath.Join(e.root, project.SettingsFile)
	external := `{"schema_version":1,"name":"External"}`
	if err := os.WriteFile(manifest, []byte(external), 0600); err != nil {
		t.Fatal(err)
	}
	click("project/apply")
	if e.draft == nil || !strings.Contains(e.draft.message, "changed on disk") {
		t.Fatal("missed conflict")
	}
	click("project/reload")
	if e.draft.values.Name != "External" {
		t.Fatal("reload lost external changes")
	}
	click("project/name")
	e.searchText('a')
	e.execute(platform.KeyEscape, false)
	if e.draft.values.Name != "External" {
		t.Fatal("escape failed to revert text")
	}
	click("project/cancel")
	if err := os.WriteFile(manifest, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	e.execute(platform.KeyPeriod, true)
	click("project/apply")
	if e.draft == nil || !e.draft.failed {
		t.Fatal("invalid manifest was replaced")
	}
}

func TestProjectControlCatalog(t *testing.T) {
	e, click := projectPanel(t)
	e.execute(platform.KeyPeriod, true)
	seen := map[string]bool{}
	d := e.draft
	for _, sec := range d.sections(e) {
		if len(sec.rows) > settingsRows {
			t.Fatal(sec.title)
		}
		click("settings/" + sec.icon)
		for _, row := range sec.rows {
			if seen[row.id] {
				t.Fatal("duplicate control", row.id)
			}
			seen[row.id] = true
			c := row.control
			if c.text != nil {
				*c.text = "org.example.test"
			} else {
				for i := range c.choices {
					c.set(i)
					if err := d.values.Validate(); err != nil {
						t.Fatal(row.id, i, err)
					}
					if _, err := resolveStudio(e.personal(), d.values); err != nil {
						t.Fatal(row.id, i, err)
					}
				}
			}
		}
		click("settings/section-reset")
		if len(d.values.Studio) == 0 {
			d.values.Studio = nil
		}
		if !reflect.DeepEqual(d.values, project.DefaultSettings()) {
			t.Fatalf("reset %s: %#v", sec.title, d.values)
		}
	}
	if len(seen) != 65 || !seen["outdoor"] || !seen["weather"] {
		t.Fatal("unexpected settings count", len(seen))
	}
	for id, value := range map[string]string{"update": "false", "save-time": "15", "autosave": "true", "live": "true", "settings-key": "1", "theme": "1", "snap": "null", "move": "-1", "paths": "123"} {
		s := project.DefaultSettings()
		s.Studio = map[string]json.RawMessage{id: json.RawMessage(value)}
		if _, err := resolveStudio(e.personal(), s); err == nil {
			t.Fatal("accepted", id)
		}
	}
}
