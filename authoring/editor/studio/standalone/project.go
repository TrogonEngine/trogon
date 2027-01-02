package standalone

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/studio"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Resolve each explicit flag independently, including an empty -screen.
// During an update, recovery belongs to the old window's actual session.
func configureProject(cfg *studio.Config, flags *flag.FlagSet) []error {
	explicit := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	f, err := project.ReadProfile(cfg.Project, cfg.Profile)
	var warnings []error
	if err != nil {
		warnings = append(warnings, err)
	} else {
		cfg.ProjectSettings = f
		startup := f.Values.Startup
		use := func(key string, files project.Startup, value string, dest *string) {
			if explicit[key] || cfg.Resume != nil {
				return
			}
			if err := (project.Settings{Startup: files}).CheckFiles(cfg.Project); err != nil {
				warnings = append(warnings, fmt.Errorf("%s: %w", key, err))
				return
			}
			*dest = value
		}
		if len(startup.Scenes) > 0 {
			use("scene", project.Startup{Scenes: startup.Scenes}, strings.Join(startup.Scenes, ","), &cfg.Scenes)
		}
		if startup.Screen != nil {
			use("screen", project.Startup{Screen: startup.Screen}, *startup.Screen, &cfg.Screen)
		}
		if startup.Character != "" {
			use("character", project.Startup{Character: startup.Character}, startup.Character, &cfg.Character)
		}
	}
	cfg.KeepScenes = !explicit["scene"] && !cfg.StartPage
	if r := cfg.Resume; r != nil && r.Scenes != "" {
		cfg.Scenes, cfg.Screen, cfg.Character = r.Scenes, r.Screen, r.CharacterPath
	} else if !explicit["scene"] && !cfg.Recover && cfg.Resume == nil && !strings.Contains(cfg.Scenes, ",") {
		// A project without the example map needs a way into Project settings.
		// Never substitute a different scene for a requested recovery journal.
		if _, err := os.Lstat(filepath.Join(cfg.Project, cfg.Scenes)); errors.Is(err, os.ErrNotExist) {
			if name := firstScene(cfg.Project); name != "" {
				cfg.Scenes = name
			}
		}
	}
	return warnings
}

func loadProject(cfg *studio.Config) error {
	for _, err := range configureProject(cfg, flag.CommandLine) {
		// Never open the wrong project setup after a typo. During an update
		// the previous session's open files take precedence even if a profile
		// was removed on disk.
		if cfg.Profile != "" && cfg.ProjectSettings == nil && cfg.Resume == nil {
			return err
		}
		fmt.Fprintln(os.Stderr, project.SettingsFile, err)
	}
	return nil
}

func firstScene(root string) string {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return ""
	}
	defer dir.Close()
	names, err := world.SceneFiles(dir, ".scene")
	if err != nil {
		return ""
	}
	for _, name := range names {
		if (project.Settings{GameScene: name}).CheckFiles(root) == nil {
			return name
		}
	}
	return ""
}
