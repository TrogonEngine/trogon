package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
)

// Profile captures the working setup. Project identity stays shared, and
// neither the catalog nor personal Studio preferences can be nested here.
type Profile struct {
	Modules   module.Values              `json:"modules,omitempty"`
	GameScene string                     `json:"game_scene,omitempty"`
	Window    Window                     `json:"window"`
	Rendering Rendering                  `json:"rendering"`
	Startup   Startup                    `json:"startup"`
	Preview   PreviewSettings            `json:"preview,omitzero"`
	Studio    map[string]json.RawMessage `json:"studio,omitempty"`
}

// PreviewSettings affects only Studio's 3D preview world. Zero selects the built-in
// look for each field. None of these values are authored scene components.
type PreviewSettings struct {
	Outdoor int `json:"outdoor_look,omitempty"`
	Weather int `json:"weather,omitempty"`

	Backdrop       int  `json:"backdrop,omitempty"`
	SunColor       int  `json:"sun_color,omitempty"`
	SunDirection   int  `json:"sun_direction,omitempty"`
	Ambient        int  `json:"ambient_percent,omitempty"`
	ShadowDistance int  `json:"shadow_distance_m,omitempty"`
	Elevation      int  `json:"elevation_deg,omitempty"`
	Heading        int  `json:"heading_deg,omitempty"`
	Near           int  `json:"near_cm,omitempty"`
	GridSpacing    int  `json:"grid_cm,omitempty"`
	HideAxes       bool `json:"hide_axes,omitempty"`
}

func (p PreviewSettings) validate() error {
	if p.Outdoor < 0 || p.Outdoor > 5 || p.Weather < 0 || p.Weather > 3 || p.Backdrop < 0 || p.Backdrop > 4 || p.SunColor < 0 || p.SunColor > 3 || p.SunDirection < 0 || p.SunDirection > 4 || p.Ambient < 0 || p.Ambient > 100 || p.ShadowDistance < 0 || p.ShadowDistance > 500 {
		return errors.New("invalid Studio preview lighting")
	}
	if p.Elevation < 0 || p.Elevation > 89 || p.Heading < 0 || p.Heading > 360 || p.Near < 0 || p.Near > 50 || p.GridSpacing != 0 && (p.GridSpacing < 5 || p.GridSpacing > 1000) {
		return errors.New("invalid Studio preview camera or floor")
	}
	return nil
}

// CheckProfileName accepts display names, never file paths.
func CheckProfileName(name string) error {
	if name == "" || strings.TrimSpace(name) != name || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 40 || strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 || strings.ContainsAny(name, `/\`) || strings.EqualFold(name, "Default") {
		return errors.New("choose a profile name of 1–40 characters, excluding Default and slashes")
	}
	return nil
}

// Snapshot returns an independent copy, including the screen option, scene
// list and JSON values backing Studio overrides.
func (s Settings) Snapshot() Profile {
	p := Profile{Modules: s.Modules.Clone(), GameScene: s.GameScene, Window: s.Window, Rendering: s.Rendering, Startup: s.Startup, Preview: s.Preview, Studio: maps.Clone(s.Studio)}
	p.Startup.Scenes = slices.Clone(p.Startup.Scenes)
	if p.Startup.Screen != nil {
		v := *p.Startup.Screen
		p.Startup.Screen = &v
	}
	for k, v := range p.Studio {
		p.Studio[k] = bytes.Clone(v)
	}
	return p
}

// WithProfile overlays one snapshot without changing the project identity.
func (s Settings) WithProfile(p Profile) Settings {
	s.Modules = p.Modules
	s.GameScene, s.Window, s.Rendering = p.GameScene, p.Window, p.Rendering
	s.Startup, s.Preview, s.Studio = p.Startup, p.Preview, p.Studio
	s.Profiles = maps.Clone(s.Profiles)
	copy := s.Snapshot()
	s.Startup, s.Studio, s.Modules = copy.Startup, copy.Studio, copy.Modules
	return s
}

func (s Settings) validateProfiles() error {
	for _, name := range slices.Sorted(maps.Keys(s.Profiles)) {
		if err := CheckProfileName(name); err != nil {
			return err
		}
		v := s
		v.Profiles = nil
		if err := v.WithProfile(s.Profiles[name]).Validate(); err != nil {
			return fmt.Errorf("profile %q: %w", name, err)
		}
	}
	return nil
}

// ReadProfile binds a file to one named setup. Its Values expose that setup
// and the other snapshots. Save puts the edited setup back under the same
// name and preserves the default setup. An empty name selects the defaults.
func ReadProfile(dir, name string) (*FileSettings, error) {
	f, err := ReadSettings(dir)
	if err != nil || name == "" {
		return f, err
	}
	p, ok := f.Values.Profiles[name]
	if !ok {
		return nil, fmt.Errorf("project profile %q does not exist", name)
	}
	f.profile, f.base = name, f.Values.Snapshot()
	f.Values = f.Values.WithProfile(p)
	f.Values.baseModules, f.Values.profileName = f.base.Modules, name
	delete(f.Values.Profiles, name)
	return f, nil
}

// ProfileName is empty when this file edits the default setup.
func (f *FileSettings) ProfileName() string { return f.profile }

func (f *FileSettings) document(s Settings) (Settings, error) {
	if f.profile == "" {
		return s, nil
	}
	if _, ok := s.Profiles[f.profile]; ok {
		return Settings{}, errors.New("cannot replace the open profile with a snapshot")
	}
	disk := s.WithProfile(f.base)
	if disk.Profiles == nil {
		disk.Profiles = make(map[string]Profile)
	}
	disk.Profiles[f.profile] = s.Snapshot()
	return disk, nil
}
