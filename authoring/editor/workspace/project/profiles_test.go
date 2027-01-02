package project_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
)

func TestProjectProfileIsolation(t *testing.T) {
	_, root, _ := fixture(t)
	f, err := project.ReadSettings(root)
	must(t, err)
	s := f.Values
	none := ""
	s.Name = "Shared"
	s.Startup = project.Startup{Scenes: []string{"test.scene"}, Screen: &none}
	s.Studio = map[string]json.RawMessage{"snap": []byte("true")}
	p := s.Snapshot()
	p.Studio["snap"][0] = 'x'
	p.Startup.Scenes[0] = "other.scene"
	*p.Startup.Screen = "other.screen"
	if string(s.Studio["snap"]) != "true" || s.Startup.Scenes[0] != "test.scene" || *s.Startup.Screen != "" {
		t.Fatal("snapshot aliases default settings")
	}
	p = s.Snapshot()
	p.Rendering.Scale = 50
	p.Window.Width = 1024
	p.Preview.Ambient = 80
	s.Profiles = map[string]project.Profile{"Art team": p, "QA": s.Snapshot()}
	must(t, f.Save(s))
	original := s.Snapshot()
	a, err := project.ReadProfile(root, "Art team")
	must(t, err)
	if a.ProfileName() != "Art team" || a.Values.Name != "Shared" || a.Values.Preview.Ambient != 80 {
		t.Fatal(a.Values)
	}
	w, r, err := launch.Config(a.Values)
	must(t, err)
	if w.Width != 1024 || r.ResolutionScale != .5 {
		t.Fatal("wrong launch setup", w, r)
	}
	copy := a.Values.WithProfile(a.Values.Profiles["QA"])
	copy.Studio["snap"][0] = 'x'
	if string(a.Values.Profiles["QA"].Studio["snap"]) != "true" {
		t.Fatal("loading changed another setup")
	}
	a.Values.Window.Width = 1920
	a.Values.Company = "Team"
	must(t, a.Save(a.Values))
	a.Values.Window.Height = 1080
	must(t, a.Save(a.Values))
	if f.Save(s) == nil {
		t.Fatal("stale default editor overwrote profile")
	}
	actual, err := project.ReadSettings(root)
	must(t, err)
	if !reflect.DeepEqual(actual.Values.Snapshot(), original) || !reflect.DeepEqual(actual.Values.Profiles["QA"], original) || actual.Values.Company != "Team" || actual.Values.Profiles["Art team"].Window.Height != 1080 || actual.Values.Profiles["Art team"].Window.Width != 1920 {
		t.Fatal("profile boundaries", actual.Values)
	}
	if _, err := project.ReadProfile(root, "absent"); err == nil {
		t.Fatal("missing profile silently fell back")
	}
}

func TestProjectProfilesRejectInvalid(t *testing.T) {
	for _, name := range []string{"", " ", "Default", "default", " abc", "one/two", "a\\b", "a\nb", strings.Repeat("a", 41)} {
		if project.CheckProfileName(name) == nil {
			t.Fatal("accepted", name)
		}
	}
	for _, setup := range []project.PreviewSettings{{Backdrop: 5}, {Near: -1}, {Elevation: 90}, {GridSpacing: 1}, {SunColor: 9}, {ShadowDistance: 501}, {Heading: 361}, {Ambient: 101}, {SunDirection: -1}} {
		s := project.DefaultSettings()
		p := s.Snapshot()
		p.Preview = setup
		s.Profiles = map[string]project.Profile{"bad": p}
		if s.Validate() == nil {
			t.Fatal("accepted bad profile", setup)
		}
	}
}
