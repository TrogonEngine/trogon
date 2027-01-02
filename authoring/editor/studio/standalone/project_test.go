package standalone

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/studio"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

func TestProjectStartupPrecedence(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../examples/minimal")); err != nil {
		t.Fatal(err)
	}
	cfg := func(resume *studio.Resume, args ...string) (studio.Config, []error) {
		c := studio.Config{Project: root, Resume: resume}
		flags := flag.NewFlagSet("studio", flag.ContinueOnError)
		flags.StringVar(&c.Scenes, "scene", "scenes/marker.scene", "")
		flags.StringVar(&c.Screen, "screen", "screens/hud.screen", "")
		flags.StringVar(&c.Character, "character", "", "")
		if err := flags.Parse(args); err != nil {
			t.Fatal(err)
		}
		warnings := configureProject(&c, flags)
		return c, warnings
	}
	demo, w := cfg(nil)
	if len(w) > 0 || demo.Screen != "screens/lists.screen" {
		t.Fatal(demo, w)
	}
	if err := os.Remove(filepath.Join(root, project.SettingsFile)); err != nil {
		t.Fatal(err)
	}
	original, w := cfg(nil)
	if len(w) > 0 || original.Scenes != "scenes/marker.scene" || original.Screen != "screens/hud.screen" {
		t.Fatal(original, w)
	}
	f := original.ProjectSettings
	s := f.Values
	none := ""
	s.Startup = project.Startup{Scenes: []string{"scenes/platform.scene", "scenes/marker.scene"}, Screen: &none}
	if err := f.Save(s); err != nil {
		t.Fatal(err)
	}
	got, w := cfg(nil)
	if len(w) > 0 || got.Scenes != "scenes/platform.scene,scenes/marker.scene" || got.Screen != "" {
		t.Fatal(got, w)
	}
	got, w = cfg(nil, "-scene=scenes/grove.scene", "-screen=screens/custom.screen", "-character=p.character")
	if len(w) > 0 || got.Scenes != "scenes/grove.scene" || got.Screen != "screens/custom.screen" || got.Character != "p.character" {
		t.Fatal(got, w)
	}
	got, w = cfg(&studio.Resume{Scenes: original.Scenes, Screen: original.Screen, CharacterPath: "old.character"}, "-scene=scenes/grove.scene")
	if len(w) > 0 || got.Scenes != original.Scenes || got.Screen != original.Screen || got.Character != "old.character" {
		t.Fatal(got, w)
	}
	if err := os.Remove(filepath.Join(root, "scenes/platform.scene")); err != nil {
		t.Fatal(err)
	}
	got, w = cfg(nil)
	if len(w) != 1 || got.Scenes != original.Scenes || got.Screen != "" {
		t.Fatal("stale scene should leave other choices intact", got, w)
	}
	if err := os.WriteFile(filepath.Join(root, project.SettingsFile), []byte("bad JSON"), 0600); err != nil {
		t.Fatal(err)
	}
	got, w = cfg(nil, "-screen=")
	if len(w) != 1 || got.Screen != "" || got.ProjectSettings != nil {
		t.Fatal("invalid config changed flags", got, w)
	}
}

func TestProjectFirstScene(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../examples/minimal")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "scenes/marker.scene")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.scene"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		recover, explicit bool
		want              string
	}{
		{false, false, "scenes/grove.scene"}, {true, false, "scenes/marker.scene"}, {false, true, "custom.scene"},
	} {
		cfg := studio.Config{Project: root, Recover: tc.recover}
		flags := flag.NewFlagSet("studio", flag.ContinueOnError)
		flags.StringVar(&cfg.Scenes, "scene", "scenes/marker.scene", "")
		if tc.explicit {
			if err := flags.Parse([]string{"-scene=custom.scene"}); err != nil {
				t.Fatal(err)
			}
		}
		if warnings := configureProject(&cfg, flags); len(warnings) != 0 || cfg.Scenes != tc.want {
			t.Fatal(cfg, warnings)
		}
	}
}

func TestProjectProfileFlagsAndHandoff(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../examples/minimal")); err != nil {
		t.Fatal(err)
	}
	f, err := project.ReadSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	s := f.Values
	p := s.Snapshot()
	none := ""
	p.Startup = project.Startup{Scenes: []string{"scenes/platform.scene"}, Screen: &none}
	s.Profiles = map[string]project.Profile{"QA": p}
	if err := f.Save(s); err != nil {
		t.Fatal(err)
	}
	flags := flag.NewFlagSet("studio", flag.ContinueOnError)
	c := studio.Config{Project: root, Profile: "QA", Screen: "screens/hud.screen"}
	flags.StringVar(&c.Scenes, "scene", "scenes/marker.scene", "")
	if warnings := configureProject(&c, flags); len(warnings) != 0 || c.Scenes != "scenes/platform.scene" || c.Screen != "" || c.ProjectSettings.ProfileName() != "QA" {
		t.Fatal(c, warnings)
	}
	if err := flags.Parse([]string{"-scene=scenes/grove.scene"}); err != nil {
		t.Fatal(err)
	}
	if w := configureProject(&c, flags); len(w) != 0 || c.Scenes != "scenes/grove.scene" {
		t.Fatal(c, w)
	}
	c.Resume = &studio.Resume{Scenes: "scenes/marker.scene", Screen: "screens/hud.screen"}
	if w := configureProject(&c, flags); len(w) != 0 || c.Scenes != c.Resume.Scenes || c.Screen != c.Resume.Screen {
		t.Fatal(c, w)
	}
	unknown := studio.Config{Project: root, Profile: "missing"}
	if err := loadProject(&unknown); err == nil {
		t.Fatal("opened wrong profile")
	}
}
