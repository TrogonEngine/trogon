package project

import (
	"maps"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
)

// ModuleLayers supplies the current setup followed by the optional target
// and transient launch values. Never persist launch arguments or preferences.
// Target names use Go OS names, e.g. "darwin", "linux" and "windows".
func (s Settings) ModuleLayers(target string, transient module.Values) []module.Layer {
	layers := []module.Layer{{Source: "Project", Values: s.Modules}}
	if s.profileName != "" {
		layers[0].Values = s.baseModules
		layers = append(layers, module.Layer{Source: "Profile " + s.profileName, Values: s.Modules})
	}
	if target != "" {
		layers = append(layers, module.Layer{Source: target, Values: s.Platforms[target], Platform: true})
	}
	if transient != nil {
		layers = append(layers, module.Layer{Source: "Launch", Values: transient})
	}
	return layers
}

// CloneModules isolates editable layers from the saved version used by Review.
// Named profiles are immutable snapshots until explicitly replaced.
func (s *Settings) CloneModules() {
	s.Modules = s.Modules.Clone()
	s.Platforms = maps.Clone(s.Platforms)
	for target, values := range s.Platforms {
		s.Platforms[target] = values.Clone()
	}
}

// CheckModules validates every persisted layer of registered providers.
// Unregistered providers and extra fields stay opaque. Hosts can resolve
// just the chosen setup instead when reading a project for play.
func (s Settings) CheckModules(pages []module.Page) error {
	layers := s.ModuleLayers("", nil)
	for _, name := range slices.Sorted(maps.Keys(s.Profiles)) {
		layers = append(layers, module.Layer{Source: "Profile " + name, Values: s.Profiles[name].Modules})
	}
	for _, target := range slices.Sorted(maps.Keys(s.Platforms)) {
		layers = append(layers, module.Layer{Source: target, Values: s.Platforms[target], Platform: true})
	}
	for _, page := range pages {
		if _, err := page.Resolve(layers...); err != nil {
			return err
		}
	}
	return nil
}
