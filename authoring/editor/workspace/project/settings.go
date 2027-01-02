package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/content/assets/bake/vfs"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

const SettingsFile = "trogon.project.json"

// Settings are shared with the project. Studio interprets only an allowlist
// of editor overrides. A game can use the player defaults via project/launch.
type Settings struct {
	Geometry        assets.GeometryRules     `json:"geometry_rules,omitempty"`
	DisabledPlugins []string                 `json:"disabled_plugins,omitempty"`
	Modules         module.Values            `json:"modules,omitempty"`
	Platforms       map[string]module.Values `json:"platforms,omitempty"`
	baseModules     module.Values
	profileName     string
	SchemaVersion   int                        `json:"schema_version"`
	Name            string                     `json:"name,omitempty"`
	Company         string                     `json:"company,omitempty"`
	Version         string                     `json:"version,omitempty"`
	AppID           string                     `json:"app_id,omitempty"`
	GameScene       string                     `json:"game_scene,omitempty"`
	GameProgram     string                     `json:"game_program,omitempty"` // folder of the Go main package, "." for the project's own
	Window          Window                     `json:"window"`
	Rendering       Rendering                  `json:"rendering"`
	Startup         Startup                    `json:"startup"`
	Preview         PreviewSettings            `json:"preview,omitzero"`
	Profiles        map[string]Profile         `json:"profiles,omitempty"`
	Studio          map[string]json.RawMessage `json:"studio,omitempty"`
}

type Window struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Resizable bool `json:"resizable"`
	VSync     bool `json:"vsync"`
	MaxFPS    int  `json:"max_fps"`
}

type Rendering struct {
	AntiAliasing string `json:"anti_aliasing"`
	Scale        int    `json:"scale_percent"`
	ShadowSize   int    `json:"shadow_size"`
	Cascades     int    `json:"cascades"`
	BudgetMB     int    `json:"vram_mib"`
}

// Startup overrides Studio's launch defaults. A nil Screen keeps the
// default, while an explicit empty string opens without a screen.
type Startup struct {
	Scenes    []string `json:"scenes,omitempty"`
	Screen    *string  `json:"screen,omitempty"`
	Character string   `json:"character,omitempty"`
	Locale    string   `json:"locale,omitempty"`
}

func DefaultSettings() Settings {
	return Settings{SchemaVersion: 1, Window: Window{Width: 1280, Height: 720, Resizable: true, VSync: true},
		Rendering: Rendering{AntiAliasing: "auto", Scale: 100}}
}

// FileSettings retains the exact bytes seen at load time for a checked save.
// Use ReadSettings even when creating the first configuration.
type FileSettings struct {
	root     string
	original []byte
	profile  string
	base     Profile
	Values   Settings
}

const maxSettingsBytes = 64 << 10

func settingsData(dir string) ([]byte, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	info, err := r.Lstat(SettingsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("project settings must be a regular file")
	}
	f, err := r.Open(SettingsFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSettingsBytes+1))
	if len(data) > maxSettingsBytes {
		return nil, errors.New("project settings exceed 64 KiB")
	}
	return data, err
}

// ReadSettings does not create files or require an asset scan. CheckFiles
// verifies source references separately so stale paths can be repaired.
func ReadSettings(dir string) (*FileSettings, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	data, err := settingsData(root)
	if err != nil {
		return nil, err
	}
	s := DefaultSettings()
	if data != nil {
		if s, err = ParseSettings(data); err != nil {
			return nil, err
		}
	}
	return &FileSettings{root: root, original: data, Values: s}, nil
}

// ParseSettings reads the bytes of a settings file with the rules of
// [ReadSettings].
func ParseSettings(data []byte) (Settings, error) {
	if !utf8.Valid(data) || !json.Valid(data) {
		return Settings{}, errors.New("invalid project settings JSON")
	}
	s := DefaultSettings()
	s.SchemaVersion = 0
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&s); err != nil {
		return Settings{}, err
	}
	return s, s.Validate()
}

var pluginID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

// ValidPluginID accepts only identifiers, never file paths or commands.
func ValidPluginID(name string) bool { return pluginID.MatchString(name) }

var targetOS = regexp.MustCompile(`^[a-z][a-z0-9]{0,31}$`)
var appID = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*(\.[A-Za-z_][A-Za-z0-9_-]*)+$`)

// ValidTarget reports whether name is a valid platform override key.
func ValidTarget(name string) bool { return targetOS.MatchString(name) }

// Validate checks runtime bounds without requiring source files on disk.
func (s Settings) Validate() error {
	if err := s.Geometry.Validate(); err != nil {
		return err
	}
	seen := make(map[string]bool)
	for _, id := range s.DisabledPlugins {
		if !ValidPluginID(id) || seen[id] {
			return errors.New("expected unique plugin identifiers")
		}
		seen[id] = true
	}
	for name := range s.Platforms {
		if !ValidTarget(name) {
			return fmt.Errorf("invalid platform name %q", name)
		}
	}
	if s.SchemaVersion != 1 {
		return errors.New("expected schema_version 1")
	}
	for _, v := range []string{s.Name, s.Company, s.Version, s.AppID, s.Startup.Locale} {
		if !utf8.ValidString(v) || utf8.RuneCountInString(v) > 96 || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return errors.New("use up to 96 printable characters per field")
		}
	}
	if s.AppID != "" && !appID.MatchString(s.AppID) {
		return errors.New("use an application ID like com.example.game")
	}
	w := s.Window
	if w.Width < 320 || w.Width > 7680 || w.Height < 200 || w.Height > 4320 {
		return errors.New("window size must be between 320 × 200 and 7680 × 4320")
	}
	if w.MaxFPS < 0 || w.MaxFPS > 500 {
		return errors.New("frame limit must be 0 to 500")
	}
	r := s.Rendering
	if !slices.Contains([]string{"auto", "off", "fxaa", "msaa4x", "spatial", "quality", "taa", "taa4x"}, r.AntiAliasing) || !slices.Contains([]int{50, 75, 100}, r.Scale) {
		return errors.New("invalid anti-aliasing mode or resolution scale")
	}
	if !slices.Contains([]int{0, 256, 512, 1024, 2048, 4096}, r.ShadowSize) || r.Cascades < 0 || r.Cascades > 4 {
		return errors.New("invalid shadow size or cascade count")
	}
	if r.BudgetMB < 0 || r.BudgetMB > 65536 {
		return errors.New("graphics budget must be 0 to 65536 MiB")
	}
	if err := s.Preview.validate(); err != nil {
		return err
	}
	if err := s.validateProfiles(); err != nil {
		return err
	}
	return s.paths(nil)
}

func (s Settings) paths(root *os.Root) error {
	check := func(name, ext string) error {
		if !fs.ValidPath(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, `\:,`) || path.Ext(name) != ext || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return fmt.Errorf("expected a relative %s path, got %q", ext, name)
		}
		if root == nil {
			return nil
		}
		if err := vfs.New(root.FS()).Check(name); err != nil {
			return err
		}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("expected a regular file at %q", name)
		}
		if ext == ".scene" {
			_, err = sceneMeta(root, name)
		}
		return err
	}
	if s.GameScene != "" {
		if err := check(s.GameScene, ".scene"); err != nil {
			return err
		}
	}
	if s.GameProgram != "" {
		err := validProgram(s.GameProgram)
		if err == nil && root != nil {
			err = checkProgram(root, s.GameProgram)
		}
		if err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, name := range s.Startup.Scenes {
		if seen[name] {
			return fmt.Errorf("duplicate startup scene %q", name)
		}
		seen[name] = true
		if err := check(name, ".scene"); err != nil {
			return err
		}
	}
	if screen := s.Startup.Screen; screen != nil && *screen != "" {
		if err := check(*screen, ".screen"); err != nil {
			return err
		}
	}
	if name := s.Startup.Character; name != "" {
		return check(name, ".character")
	}
	return nil
}

// CheckFiles validates the source paths and scene metadata used on startup.
func (s Settings) CheckFiles(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return s.paths(root)
}

// Save refuses to replace a file changed, removed or created since the read.
func (f *FileSettings) Save(s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if err := s.CheckFiles(f.root); err != nil {
		return err
	}
	disk, err := f.document(s)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > maxSettingsBytes {
		return errors.New("project settings exceed 64 KiB")
	}
	err = core.WriteProjectFile(filepath.Join(f.root, SettingsFile), data, func() error {
		current, err := settingsData(f.root)
		if err != nil {
			return err
		}
		if (current == nil) != (f.original == nil) || !bytes.Equal(current, f.original) {
			return errors.New("file changed on disk. Reload before applying")
		}
		return nil
	})
	if err == nil {
		f.Values, f.original = s, data
	}
	return err
}
