package studio

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
)

// Settings belong to the user, never to the project being opened.
type Settings struct {
	SaveOnBlur     bool `json:"save_on_blur"`
	SaveBeforePlay bool `json:"save_before_play"`
	Theme          int  `json:"theme"`
	Language       int  `json:"language"`
	Accent         int  `json:"accent"`
	ScalePercent   int  `json:"scale_percent"`
	ButtonKeys     bool `json:"button_keys"`
	HierarchyWidth int  `json:"hierarchy_width"`
	InspectorWidth int  `json:"inspector_width"`
	InspectorLeft  bool `json:"inspector_left"`
	ShowModels     bool `json:"show_models"`
	ShowExtensions bool `json:"show_extensions"`
	ShowPaths      bool `json:"show_paths"`
	StartView      int  `json:"start_view"`
	WindowWidth    int  `json:"window_width"`
	WindowHeight   int  `json:"window_height"`
	CameraDistance int  `json:"camera_distance"`
	TitleProject   bool `json:"title_project"`
	VSync          bool `json:"vsync"`
	MaxFPS         int  `json:"max_fps"`
	LowPower       bool `json:"low_power"`
	AntiAliasing   int  `json:"anti_aliasing"`
	PreviewShadows bool `json:"preview_shadows"`
	SnapCM         int  `json:"snap_cm"`
	DragToMove     bool `json:"drag_to_move"`
	FocusSelection bool `json:"focus_selection"`
	Grid3D         bool `json:"grid_3d"`
	Grid2D         bool `json:"grid_2d"`
	Axes2D         bool `json:"axes_2d"`
	Axes3D         bool `json:"axes_3d"`
	Highlight      bool `json:"highlight"`
	FieldOfView    int  `json:"field_of_view"`
	ReverseOrbit   bool `json:"reverse_orbit"`
	ZoomPercent    int  `json:"zoom_percent"`
	WheelZoom      bool `json:"wheel_zoom"`
	ReverseWheel   bool `json:"reverse_wheel"`
	PlayKey        int  `json:"play_key"`
	SaveKey        int  `json:"save_key"`
	UndoKey        int  `json:"undo_key"`
	RedoKey        int  `json:"redo_key"`
	SettingsKey    int  `json:"settings_key"`
	AutoUpdate     bool `json:"auto_update"`
	CheckMinutes   int  `json:"check_minutes"`
	AutoRestart    bool `json:"auto_restart"`
	RestartSeconds int  `json:"restart_seconds"`
	LiveReload     bool `json:"live_reload"`
	Autosave       bool `json:"autosave"`
	SaveSeconds    int  `json:"save_seconds"`
	RestoreSession bool `json:"restore_session"`
	GridSnap       bool `json:"grid_snap"`
	TurnDegrees    int  `json:"turn_degrees"`
	SnapObjects    bool `json:"snap_objects"` // corners land on those of other objects
	OrbitSelection bool `json:"orbit_selection"`
	MoveCM         int  `json:"move_cm"`
	OrbitPercent   int  `json:"orbit_percent"`
	ShortcutHints  bool `json:"shortcut_hints"`
	TourDone       bool `json:"tour_done"` // the first steps were seen or closed
	// Shortcuts holds the keys that differ from Studio's own, as text so
	// that settings stay comparable. See parseShortcuts.
	Shortcuts string `json:"shortcuts,omitempty"`
}

var checkMinutes = []int{15, 30, 60, 120, 360, 720, 1440}
var intervals = []int{15, 30, 60, 120, 300, 600, 900, 1800}
var turnSteps = []int{1, 5, 10, 15, 30, 45, 90}
var distances = []int{1, 5, 10, 25, 50, 100}
var speeds = []int{25, 50, 75, 100, 125, 150, 200}

func DefaultSettings() Settings {
	return Settings{
		ScalePercent:   100,
		ButtonKeys:     true,
		ShowModels:     true,
		ShowExtensions: true,
		WindowWidth:    1280,
		WindowHeight:   800,
		CameraDistance: 8,
		VSync:          true,
		PreviewShadows: true,
		DragToMove:     true,
		Grid3D:         true,
		Grid2D:         true,
		Axes2D:         true,
		Axes3D:         true,
		Highlight:      true,
		ZoomPercent:    20,
		WheelZoom:      true,
		PlayKey:        5,
		AutoUpdate:     true,
		CheckMinutes:   60,
		AutoRestart:    true,
		RestartSeconds: 60,
		LiveReload:     true,
		Autosave:       true,
		SaveSeconds:    300,
		RestoreSession: true,
		GridSnap:       true,
		TurnDegrees:    15,
		OrbitSelection: true,
		MoveCM:         25,
		OrbitPercent:   100,
		ShortcutHints:  true,
	}
}

func SettingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("expected an absolute configuration directory")
	}
	return filepath.Join(dir, "Trogon", "Studio", "settings.json"), nil
}

func ReadSettings(path string) (Settings, error) {
	s := DefaultSettings()
	data, err := os.ReadFile(path)
	if path != "" && errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err == nil {
		ptr := &s
		err = json.Unmarshal(data, &ptr)
		if err == nil && ptr == nil {
			err = errors.New("expected Studio settings")
		}
	}
	if err == nil {
		err = s.validate()
	}
	if err != nil {
		// A damaged preferences file must never silently re-enable writes.
		s = DefaultSettings()
		s.AutoUpdate, s.Autosave, s.RestoreSession = false, false, false
		return s, err
	}
	return s, nil
}

func (s Settings) Write(path string) error {
	if err := s.validate(); err != nil {
		return err
	}
	if path == "" {
		return errors.New("no user settings directory")
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return core.WriteFileAtomic(path, append(data, '\n'))
}

// Feeds are replaced when an update or live reload preference changes.
type Feeds struct {
	Ready <-chan string
	Live  <-chan LiveChange
}

type preferences struct {
	userDir            string
	starred            []string
	profileName        string
	shared             *project.FileSettings
	scoped             *Settings
	draft              *projectDraft
	prefs              *Settings
	apply              func(Settings) (Feeds, error)
	panelOpen          bool
	query              string
	resultPage         int
	searching          bool
	page               int
	prefsMessage       string
	prefsFailed        bool
	saveDue, lastInput time.Time
}

func (e *studio) options() Settings {
	if e.scoped != nil {
		return *e.scoped
	}
	return e.personal()
}

func (e *studio) personal() Settings {
	if e.prefs == nil {
		return DefaultSettings()
	}
	return *e.prefs
}

func (e *studio) stepSize() float32 { return float32(e.tools().MoveCM) / 100 }

func (e *studio) setIdle() {
	e.idle = 0
	if s := e.options(); s.AutoUpdate && s.AutoRestart {
		e.idle = time.Duration(s.RestartSeconds) * time.Second
	}
	e.quietSince = time.Time{}
}

func (e *studio) change(s Settings) {
	e.painted = image.Point{}
	if e.apply == nil {
		return
	}
	old := e.personal()
	var feeds Feeds
	err := s.validate()
	if err == nil {
		feeds, err = e.apply(s)
	}
	if err != nil {
		e.prefsFailed = true
		e.prefsMessage = fmt.Sprintf("Could not save settings. %v", err)
		return
	}
	e.prefsFailed = false
	e.prefsMessage = "Changes saved"
	if s.WindowWidth != old.WindowWidth || s.WindowHeight != old.WindowHeight || s.StartView != old.StartView ||
		s.CameraDistance != old.CameraDistance || s.TitleProject != old.TitleProject || s.VSync != old.VSync ||
		s.MaxFPS != old.MaxFPS || s.LowPower != old.LowPower || s.AntiAliasing != old.AntiAliasing {
		e.prefsMessage = "Saved. This change takes effect next time Studio opens."
	}
	e.prefs = &s
	if s.Language != old.Language {
		e.speakDesk()
	}
	if e.shared != nil {
		_ = e.configureProject(e.shared.Values)
	}
	e.view.configure(e.options())
	if e.view.w != nil {
		e.redraw()
	}
	e.setIdle()
	if old.Autosave != s.Autosave || old.SaveSeconds != s.SaveSeconds {
		e.saveDue = time.Time{}
	}
	if old.AutoUpdate != s.AutoUpdate || old.LiveReload != s.LiveReload || old.CheckMinutes != s.CheckMinutes {
		e.updateReady, e.live = feeds.Ready, feeds.Live
	}
	if !s.AutoUpdate {
		e.updateVersion = ""
	}
	if old.LiveReload != s.LiveReload {
		if e.base == nil {
			e.initLive()
		}
		if !s.LiveReload {
			e.applyLive(LiveChange{})
		}
	}
}

// autoSave leaves a short quiet period after typing, even when a save is overdue.
func (e *studio) autoSave(now time.Time, input bool) {
	if input {
		e.lastInput = now
	}
	if e.saving != nil {
		e.pollSave()
		return
	}
	if e.prefs == nil || !e.prefs.Autosave || !e.unsaved() {
		e.saveDue = time.Time{}
		return
	}
	if e.saveDue.IsZero() {
		e.saveDue = now.Add(time.Duration(e.prefs.SaveSeconds) * time.Second)
	}
	if now.Before(e.saveDue) || e.busy() || now.Sub(e.lastInput) < 2*time.Second {
		return
	}
	e.saveDue = time.Time{}
	if e.saveGroup != nil {
		e.startAutosave()
		return
	}
	e.autosaved(e.saveAll(true))
}
