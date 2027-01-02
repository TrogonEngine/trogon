package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestPresetCrossProjectReview(t *testing.T) {
	a, click := projectPanel(t)
	a.userDir = t.TempDir()
	first := digests(t, a.root)
	click("project")
	click("settings/shaded-cube")
	click("project/quality/Low")
	click("project/presets")
	click("project/preset-name")
	for _, r := range "Portable Low" {
		a.searchText(r)
	}
	click("project/preset/export")
	if a.draft.failed || a.draft.source != "Portable Low" {
		t.Fatal(a.draft.message)
	}
	click("project/preset/export")
	if !a.draft.failed {
		t.Fatal("allowed empty name")
	}
	a.draft.presetName = "Portable Low"
	click("project/preset/export")
	if !strings.Contains(a.draft.message, "already exists") {
		t.Fatal("overwrote preset", a.draft.message)
	}
	click("project/cancel")
	if !maps.Equal(first, digests(t, a.root)) {
		t.Fatal("export mutated project")
	}

	b, click := projectPanel(t)
	b.userDir = a.userDir
	before := digests(t, b.root)
	click("project")
	click("project/name")
	b.searchText('B')
	click("project/presets")
	click("project/preset/preview")
	d := b.draft
	if d.mode != "import" || d.values.Rendering.Scale != 100 || d.pending.Rendering.Scale != 50 || len(b.projectChanges()) != 4 {
		t.Fatal(d.message, b.projectChanges())
	}
	b.execute(platform.KeyS, true)
	if b.draft == nil || !maps.Equal(before, digests(t, b.root)) {
		t.Fatal("saved during preview")
	}
	click("project/preset/discard")
	if d.pending != nil || d.values.Name != "B" || d.values.Rendering.Scale != 100 {
		t.Fatal("discard changed draft")
	}
	click("project/preset/preview")
	click("project/preset/stage")
	if d.mode != "review" || d.values.Rendering.Scale != 50 || len(b.projectChanges()) != 5 {
		t.Fatal("wrong staged changes")
	}
	click("project/revert/player-aa")
	click("project/cancel")
	if !maps.Equal(before, digests(t, b.root)) {
		t.Fatal("cancel wrote project")
	}
	click("project")
	click("project/presets")
	click("project/preset/preview")
	click("project/preset/stage")
	click("project/revert/player-aa")
	click("project/apply")
	f, err := project.ReadSettings(b.root)
	if err != nil || f.Values.Rendering.Scale != 50 || f.Values.Rendering.AntiAliasing != "auto" || f.Values.Window != project.DefaultSettings().Window || f.Values.Name != "" {
		t.Fatal(f, err)
	}
}

func TestPresetScopesAndIsolation(t *testing.T) {
	e, click := projectPanel(t)
	e.modules = launch.RendererPages()
	click("project")
	d := e.draft
	d.values.Name = "Keep private"
	d.values.Company = "Also private"
	d.values.Profiles = map[string]project.Profile{"Other": d.values.Snapshot()}
	d.values.Window.Width = 1920
	d.values.Rendering.Scale = 75
	d.values.Preview.Near = 15
	d.values.Startup.Scenes = []string{"scenes/marker.scene"}
	empty := ""
	d.values.Startup.Screen = &empty
	d.values.GameScene = "scenes/platform.scene"
	d.values.Studio = map[string]json.RawMessage{"snap": []byte("false")}
	d.values.Modules = module.Values{"render.memory": json.RawMessage(`{"frames":3,"private":12}`), "unavailable": json.RawMessage(`[0]`), "render.pipeline": json.RawMessage(`{"prewarm":false}`)}
	for _, sc := range d.presetScopes() {
		data, err := d.encodePreset(sc.id)
		if err != nil || bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("Other")) || bytes.Contains(data, []byte("unavailable")) {
			t.Fatal(sc, err, string(data))
		}
		in, err := parsePreset(data)
		if err != nil {
			t.Fatal(err)
		}
		base := project.DefaultSettings()
		base.Name = "Receiver"
		base.Modules = module.Values{"render.memory": json.RawMessage(`{"ceiling_mib":128,"unknown":99}`), "unavailable": json.RawMessage(`["retained"]`)}
		d2 := *d
		d2.values = base
		candidate, err := d2.candidate(in)
		if err != nil || e.checkPreset(candidate) != nil || candidate.Name != base.Name || len(candidate.Profiles) > 0 || !bytes.Equal(candidate.Modules["unavailable"], base.Modules["unavailable"]) {
			t.Fatal(sc, candidate, err)
		}
		if string(base.Modules["render.memory"]) != `{"ceiling_mib":128,"unknown":99}` {
			t.Fatal("mutated original")
		}
		d2.values = candidate
		next, err := d2.encodePreset(sc.id)
		if err != nil || !bytes.Equal(data, next) {
			t.Fatal(sc, err, string(data), string(next))
		}
		if sc.id == "module/render.memory" && string(candidate.Modules["render.memory"]) != `{"frames":3,"unknown":99}` {
			t.Fatal("lost unknown sibling or kept cleared value")
		}
	}
}

func TestPresetPlatformAndConflict(t *testing.T) {
	e, click := projectPanel(t)
	e.modules = launch.RendererPages()
	click("project")
	click("project/presets")
	d := e.draft
	const in = `{"scope":"module/render.memory","target":"windows","values":{"frames":3}}`
	if err := e.previewPreset([]byte(in)); err != nil {
		t.Fatal(err)
	}
	changes := e.projectChanges()
	if len(changes) != 1 || !strings.HasPrefix(changes[0].label, "Windows") || d.values.Platforms != nil {
		t.Fatal(changes)
	}
	e.execute(platform.KeyEscape, false)
	if d.pending != nil || d.mode != "presets" {
		t.Fatal("Esc didn't discard")
	}
	if err := e.previewPreset([]byte(in)); err != nil {
		t.Fatal(err)
	}
	click("project/preset/stage")
	if d.platform != "windows" || d.values.Modules != nil || len(d.values.Platforms) != 1 {
		t.Fatal("bad scope")
	}
	path := filepath.Join(e.root, project.SettingsFile)
	disk := []byte(`{"schema_version":1,"company":"External"}`)
	if err := os.WriteFile(path, disk, 0600); err != nil {
		t.Fatal(err)
	}
	click("project/apply")
	after, _ := os.ReadFile(path)
	if !d.failed || !strings.Contains(d.message, "changed on disk") || !bytes.Equal(after, disk) {
		t.Fatal(d.message)
	}
}

func TestPresetRejectsUnsafeOrIncompatibleData(t *testing.T) {
	e, click := projectPanel(t)
	e.modules = launch.RendererPages()
	e.userDir = t.TempDir()
	click("project")
	click("project/presets")
	d := e.draft
	before := digests(t, e.root)
	for _, s := range []string{
		`{}`, `{"scope":"studio","values":{"update":true}}`,
		`{"scope":"window","target":"linux","values":{}}`,
		`{"scope":"window","values":{"width":0}}`,
		`{"scope":"rendering","values":{"cascades":null}}`,
		`{"scope":"window","values":{"width":800,"width":1200}}`,
		`{"scope":"window","values":{"app_id":"com.example.test"}}`,
		`{"scope":"window","values":{},"profiles":{}}`,
		`{"scope":"startup","values":{"game_scene":"../scenes/test.scene"}}`,
		`{"scope":"startup","values":{"startup":{"screen":"screens/missing.screen"}}}`,
		`{"scope":"startup","values":{"startup":{"locale":"missing"}}}`,
		`{"scope":"module/unknown","values":{}}`,
		`{"scope":"module/render.memory","values":{"frames":9}}`,
		`{"scope":"module/render.memory","values":{"new_key":1}}`,
		`{"scope":"module/render.memory","target":"../bad","values":{"frames":3}}`,
		`{"scope":"preview","values":{"elevation_deg":100}}`,
		strings.Repeat(" ", maxPresetBytes+1),
	} {
		if err := e.previewPreset([]byte(s)); err == nil || d.pending != nil || d.mode != "presets" || !reflect.DeepEqual(d.values, project.DefaultSettings()) {
			t.Fatalf("bad import %.120s: %v", s, err)
		}
	}
	for _, name := range []string{"../bad", "a/b", `a\b`, ".", " ", strings.Repeat("a", 49)} {
		if err := e.writePreset(e.presetFolder(), name, nil); err == nil {
			t.Fatal("accepted filename", name)
		}
	}
	if !maps.Equal(before, digests(t, e.root)) {
		t.Fatal("failed import touched project")
	}
	if _, err := os.Stat(e.presetFolder()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created library before export")
	}
}

func TestFavoritesFiltersAndReset(t *testing.T) {
	e, click := projectPanel(t)
	e.userDir = t.TempDir()
	e.modules = launch.RendererPages()
	before := digests(t, e.root)
	click("project")
	d := e.draft
	ids := func() []string {
		var got []string
		for _, r := range e.projectMatches(d.sections(e)) {
			got = append(got, r.id)
		}
		return got
	}
	click("project/filter/modified")
	if got := ids(); len(got) > 0 {
		t.Fatal("modified defaults", got)
	}
	click("settings/play")
	click("project/favorite/player-width")
	click("project/player-width/add")
	click("project/player-height/add")
	click("settings/settings")
	click("project/favorite/module/render.memory/frames")
	click("project/filter/favourites")
	if got := ids(); !slices.Equal(got, []string{"player-width", "module/render.memory/frames"}) {
		t.Fatal(got)
	}
	click("project/filter/modified")
	if got := ids(); !slices.Equal(got, []string{"player-width"}) {
		t.Fatal(got)
	}
	click("project/player-width/inherit")
	if len(ids()) != 0 || d.values.Window.Width != 1280 {
		t.Fatal("reset failed")
	}
	click("project/cancel")
	if !maps.Equal(before, digests(t, e.root)) {
		t.Fatal("favorites reached project")
	}
	b, click := projectPanel(t)
	b.userDir = e.userDir
	click("project")
	click("project/filter/favourites")
	b.execute(platform.KeyF, true)
	for _, r := range "width" {
		b.searchText(r)
	}
	if got := b.projectMatches(b.draft.sections(b)); len(got) != 1 || got[0].id != "player-width" {
		t.Fatal("favorite lost")
	}
	click("project/favorite/player-width")
	if !slices.Equal(b.starred, []string{"module/render.memory/frames"}) {
		t.Fatal("lost absent plugin favorite", b.starred)
	}
}

func TestModifiedKeepsTextWhileEditing(t *testing.T) {
	e, click := projectPanel(t)
	click("project")
	click("project/name")
	e.searchText('A')
	click("project/filter/modified")
	click("project/name")
	e.execute(platform.KeyBackspace, false)
	d := e.draft
	rows := e.projectMatches(d.sections(e))
	if d.values.Name != "" || len(rows) != 1 || rows[0].id != "name" {
		t.Fatalf("lost focused field after clearing %q", d.values.Name)
	}
	e.searchText('B')
	e.execute(platform.KeyEnter, false)
	if d.values.Name != "B" {
		t.Fatal("could not retype the name")
	}
	click("project/name/inherit")
	if len(e.projectMatches(d.sections(e))) != 0 {
		t.Fatal("reset field still shown")
	}
}
