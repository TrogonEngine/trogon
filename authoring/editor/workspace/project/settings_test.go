package project_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

func TestProjectSettingsCheckedSave(t *testing.T) {
	_, root, _ := fixture(t)
	file := filepath.Join(root, project.SettingsFile)
	f, err := project.ReadSettings(root)
	must(t, err)
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("reading created a file", err)
	}
	other, err := project.ReadSettings(root)
	must(t, err)
	s := f.Values
	s.Name = "São Paulo"
	s.AppID = "org.example.trogon"
	none := ""
	s.GameScene = "test.scene"
	s.Startup = project.Startup{Scenes: []string{"test.scene"}, Screen: &none}
	must(t, f.Save(s))
	if other.Save(other.Values) == nil {
		t.Fatal("overwrote newly created file")
	}
	s.Company = "Creative team"
	must(t, f.Save(s))
	got, err := project.ReadSettings(root)
	must(t, err)
	if !reflect.DeepEqual(got.Values, s) {
		t.Fatalf("round trip differs: %#v", got.Values)
	}
	external := []byte(`{"schema_version":1,"version":"other"}`)
	must(t, os.WriteFile(file, external, 0600))
	if f.Save(s) == nil {
		t.Fatal("overwrote external changes")
	}
	data, err := os.ReadFile(file)
	must(t, err)
	if string(data) != string(external) {
		t.Fatal("modified external changes")
	}
	must(t, os.Remove(file))
	if got.Save(s) == nil {
		t.Fatal("replaced deleted manifest")
	}
}

func TestProjectSettingsRejectInvalid(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, project.SettingsFile)
	for _, data := range []string{"", "null", "{}", "[]", `{"schema_version":1}{}`, `{"schema_version":2}`, `{"schema_version":1,"update":true}`,
		`{"schema_version":1,"window":{"width":-1}}`, `{"schema_version":1,"window":{"max_fps":501}}`,
		`{"schema_version":1,"rendering":{"scale_percent":90}}`, `{"schema_version":1,"rendering":{"cascades":5}}`,
		`{"schema_version":1,"rendering":{"vram_mib":-1}}`, `{"schema_version":1,"rendering":{"anti_aliasing":"bad"}}`,
		`{"schema_version":1,"app_id":"bad id"}`, strings.Repeat(" ", 65536) + `{"schema_version":1}`} {
		must(t, os.WriteFile(manifest, []byte(data), 0600))
		if _, err := project.ReadSettings(root); err == nil {
			t.Fatalf("accepted %.80q", data)
		}
	}
}

func TestProjectSettingsSources(t *testing.T) {
	_, root, _ := fixture(t)
	f, err := project.ReadSettings(root)
	must(t, err)
	for _, v := range []string{"../outside.scene", "/absolute.scene", "c:/test.scene", "x\\test.scene", "./test.scene", "test.screen", "a,b.scene", "missing.scene", ""} {
		s := f.Values
		s.Startup.Scenes = []string{v}
		if f.Save(s) == nil {
			t.Fatalf("accepted %q", v)
		}
	}
	s := f.Values
	s.Startup.Scenes = []string{"test.scene", "test.scene"}
	if f.Save(s) == nil {
		t.Fatal("duplicate scene")
	}
	s.Startup.Scenes = []string{"test.scene"}
	must(t, os.WriteFile(filepath.Join(root, "test.scene.meta"), []byte("invalid"), 0600))
	if f.Save(s) == nil {
		t.Fatal("invalid sidecar")
	}
	if err := os.Symlink(filepath.Join(root, "test.scene"), filepath.Join(root, project.SettingsFile)); err != nil {
		t.Skip(err)
	}
	if _, err := project.ReadSettings(root); err == nil {
		t.Fatal("read symbolic link")
	}
	if f.Save(project.DefaultSettings()) == nil {
		t.Fatal("replaced symbolic link")
	}
}
