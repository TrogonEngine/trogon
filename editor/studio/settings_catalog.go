package studio

import (
	"fmt"
	"slices"
)

// The same choices drive the UI, validation and per-section resets. Controls
// point into a disposable copy. A failed write leaves the active settings alone.
type setting struct {
	id, label, help string
	flag            *bool
	number          *int
	choices         []int
	format          func(int) string
	disabled        bool
	pictures        bool // choose from pictures of the values
	control         *projectControl
}

type settingsSection struct {
	title, icon string
	rows        []setting
}

func toggleOption(id, label, help string, value *bool) setting {
	return setting{id: id, label: label, help: help, flag: value}
}

func numberOption(id, label, help string, value *int, choices []int, format func(int) string) setting {
	return setting{id: id, label: label, help: help, number: value, choices: choices, format: format}
}

func namedOption(id, label, help string, value *int, names ...string) setting {
	ids := make([]int, len(names))
	for i := range ids {
		ids[i] = i
	}
	return numberOption(id, label, help, value, ids, func(i int) string { return names[i] })
}

func (row setting) seen() setting { row.pictures = true; return row }

func (row setting) when(enabled bool) setting { row.disabled = !enabled; return row }

func units(unit, zero string) func(int) string {
	return func(n int) string {
		if n == 0 && zero != "" {
			return zero
		}
		return fmt.Sprint(n) + unit
	}
}

func functionKey(n int) string {
	if n == 0 {
		return "Off"
	}
	return fmt.Sprintf("F%d", n)
}

// A drag can land between presets. Include the persisted size so both
// arrow directions remain useful, without accepting out-of-range input.
func dockOption(id, label string, value *int, presets ...int) setting {
	if *value >= presets[1] && *value <= presets[len(presets)-1] && !slices.Contains(presets, *value) {
		presets = append(presets, *value)
		slices.Sort(presets)
	}
	return numberOption(id, label, "Drag the divider in a scene to resize this panel.", value, presets, units(" pt", "Auto"))
}

func (s *Settings) sections() []settingsSection {
	keys := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	size := units(" px", "Auto")
	return []settingsSection{
		{"Appearance", "light", []setting{
			namedOption("language", "Language", "Set the language of Studio. In UI Design, names and tips of widgets stay English.", &s.Language, languageNames...),
			namedOption("theme", "Studio theme", "Set the colour of Studio panels and controls.", &s.Theme, "Studio", "Midnight", "Graphite", "Contrast").seen(),
			namedOption("accent", "Accent colour", "Highlight selected rows, switches and icons.", &s.Accent, "Theme", "Jade", "Sky", "Amber", "Lilac", "Rose").seen(),
			numberOption("scale", "Interface scale", "Fit the controls to the available window space.", &s.ScalePercent, []int{80, 90, 100, 110, 125, 140, 150, 175, 200}, units("%", "")),
			toggleOption("hints", "Shortcut hints", "Show helpful keys in the status bar.", &s.ShortcutHints),
		}},
		{"Workspace", "panel", []setting{
			dockOption("hierarchy", "Hierarchy width", &s.HierarchyWidth, 0, minHierarchy, 240, 280, 320, maxHierarchy),
			dockOption("inspector", "Inspector width", &s.InspectorWidth, 0, minInspector, 260, 280, 320, 360, maxInspector),
			toggleOption("inspector-left", "Inspector on the left", "Swap the hierarchy and inspector in 2D and 3D.", &s.InspectorLeft),
			toggleOption("paths", "File paths", "Show project-relative paths in the top bar.", &s.ShowPaths),
			toggleOption("models", "Models list", "Show available models below the hierarchy.", &s.ShowModels),
			toggleOption("extensions", "Extensions list", "Show extension commands below the hierarchy.", &s.ShowExtensions),
		}},
		{"Startup", "screen", []setting{
			namedOption("start-view", "Opening view", "Use 3D if the requested file is unavailable.", &s.StartView, "3D", "2D", "Screen", "Character"),
			numberOption("width", "Window width", "Set the initial width of the Studio window.", &s.WindowWidth, []int{960, 1024, 1152, 1280, 1366, 1440, 1600, 1920, 2560}, size),
			numberOption("height", "Window height", "Set the initial height of the Studio window.", &s.WindowHeight, []int{600, 640, 720, 768, 800, 864, 900, 960, 1080, 1200, 1440}, size),
			numberOption("distance", "Camera distance", "Set the starting distance in the 3D editor.", &s.CameraDistance, []int{2, 4, 6, 8, 10, 12, 16, 24, 32, 48, 64}, units(" m", "")),
			toggleOption("title-project", "Project in window title", "Include the project folder in the desktop title.", &s.TitleProject),
		}},
		{"Viewport", "cube", []setting{
			toggleOption("grid3d", "3D floor grid", "Show a reference floor in scenes without terrain.", &s.Grid3D),
			toggleOption("grid2d", "2D grid", "Show metre lines behind the map.", &s.Grid2D),
			toggleOption("axes", "2D axes", "Draw the horizontal and vertical origin lines.", &s.Axes2D),
			toggleOption("axes3d", "3D view buttons", "Show the View menu, tools, view cube and object icons over the 3D view.", &s.Axes3D),
			toggleOption("highlight", "Selection highlight", "Outline selected objects and tiles.", &s.Highlight),
			numberOption("fov", "3D field of view", "Set the vertical angle of the editor camera.", &s.FieldOfView, []int{0, 30, 40, 45, 55, 60, 70, 75, 80, 90, 100}, units("°", "Default")),
		}},
		{"Navigation", "camera", []setting{
			numberOption("orbit", "Orbit speed", "Set how fast the right mouse button, Q and E turn the 3D view.", &s.OrbitPercent, speeds, units("%", "")),
			toggleOption("orbit-selection", "Turn around the selection", "Keep the selected object in place while the view turns.", &s.OrbitSelection),
			toggleOption("reverse-orbit", "Reverse orbit", "Swap the directions of the right mouse button, Q and E.", &s.ReverseOrbit),
			numberOption("zoom", "Zoom step", "Set the zoom increment for the wheel and − / + keys.", &s.ZoomPercent, []int{5, 10, 15, 20, 25, 30, 40, 50}, units("%", "")),
			toggleOption("wheel", "Mouse wheel zoom", "Scroll over the 2D or 3D viewport to zoom.", &s.WheelZoom),
			toggleOption("reverse-wheel", "Reverse wheel", "Reverse the direction of wheel zoom.", &s.ReverseWheel).when(s.WheelZoom),
		}},
		{"Editing", "grid-snap", []setting{
			toggleOption("snap", "Snap to grid", "Align dragged objects and newly added map pieces.", &s.GridSnap),
			numberOption("snap-step", "Snap spacing", "Use the move step or a separate snapping distance.", &s.SnapCM, []int{0, 1, 5, 10, 25, 50, 100, 200}, units(" cm", "Move step")).when(s.GridSnap),
			numberOption("snap-turn", "Snap angle", "Set how far a turn goes at once.", &s.TurnDegrees, turnSteps, units("°", "")).when(s.GridSnap),
			numberOption("move", "Move step", "Set the arrow key and inspector distance.", &s.MoveCM, distances, units(" cm", "")),
			toggleOption("drag", "Drag to move", "Turn off to select objects without moving them.", &s.DragToMove),
			toggleOption("focus", "Focus selection", "Centre the view when selecting a row or pressing Tab.", &s.FocusSelection),
		}},
		{"Shortcuts", "button", []setting{
			numberOption("play-key", "Play or stop", "Run a preview, screen or audition in Studio.", &s.PlayKey, keys[1:], functionKey),
			numberOption("save-key", "Save all", "Add a function key alongside Ctrl+S.", &s.SaveKey, keys, functionKey),
			numberOption("undo-key", "Undo", "Add a function key alongside Ctrl+Z.", &s.UndoKey, keys, functionKey),
			numberOption("redo-key", "Redo", "Add a function key alongside Ctrl+Y.", &s.RedoKey, keys, functionKey),
			numberOption("settings-key", "Studio settings", "Add a function key alongside Ctrl+comma.", &s.SettingsKey, keys, functionKey),
			toggleOption("button-keys", "Button shortcuts", "Show key labels on buttons and menu items.", &s.ButtonKeys),
		}},
		{"Saving & recovery", "save", []setting{
			toggleOption("autosave", "Autosave", "Save changes across all open views after a pause.", &s.Autosave),
			numberOption("save-time", "Save interval", "Start the timer with the first unsaved change.", &s.SaveSeconds, intervals, durationLabel).when(s.Autosave),
			toggleOption("save-blur", "Save on focus loss", "Save pending edits when switching away from Studio.", &s.SaveOnBlur),
			toggleOption("save-play", "Save before Play", "Wait for a successful save before starting a preview.", &s.SaveBeforePlay),
			toggleOption("restore", "Restore session", "Reopen the active scene, selections and journaled edits.", &s.RestoreSession),
		}},
		{"Studio updates", "refresh", []setting{
			toggleOption("update", "Automatic updates", "Check for Studio releases and prepare them.", &s.AutoUpdate),
			numberOption("check-time", "Check interval", "Check on launch and repeat while Studio is open.", &s.CheckMinutes, checkMinutes, func(n int) string { return durationLabel(n * 60) }).when(s.AutoUpdate),
			toggleOption("restart", "Restart when idle", "Turn off to apply compiled changes at next launch.", &s.AutoRestart).when(s.AutoUpdate),
			numberOption("idle-time", "Idle time", "Studio always saves before an automatic restart.", &s.RestartSeconds, intervals, durationLabel).when(s.AutoUpdate && s.AutoRestart),
			toggleOption("live", "Live reload", "Apply Studio theme and tool changes without restarting.", &s.LiveReload),
		}},
		{"Performance", "meter", []setting{
			toggleOption("vsync", "Vertical sync", "Match the Studio window to the display refresh rate.", &s.VSync),
			numberOption("fps", "Frame limit", "Cap frames drawn by Studio to reduce GPU usage.", &s.MaxFPS, []int{0, 24, 30, 45, 60, 75, 90, 120, 144, 165, 240}, units(" fps", "Unlimited")),
			toggleOption("power", "Prefer low-power GPU", "Request the integrated adapter when available.", &s.LowPower),
			namedOption("aa", "Anti-aliasing", "Smooth edges in the Studio viewport.", &s.AntiAliasing, "Best available", "Automatic", "FXAA", "Off"),
			toggleOption("shadows", "Preview shadows", "Allow the Studio preview light to cast shadows.", &s.PreviewShadows),
		}},
	}
}

func (s Settings) validate() error {
	for _, section := range s.sections() {
		for _, row := range section.rows {
			if row.number != nil && !slices.Contains(row.choices, *row.number) {
				return fmt.Errorf("invalid Studio setting %s", row.label)
			}
		}
	}
	seen := [13]bool{}
	for _, key := range s.functionKeys() {
		if key == 0 {
			continue
		}
		if seen[key] {
			return fmt.Errorf("F%d is already assigned", key)
		}
		seen[key] = true
	}
	return s.validateShortcuts()
}

func (s Settings) functionKeys() [5]int {
	return [5]int{s.PlayKey, s.SaveKey, s.UndoKey, s.RedoKey, s.SettingsKey}
}

func (s *Settings) resetSection(index int) {
	defaults := DefaultSettings()
	from := defaults.sections()[index]
	if from.title == "Shortcuts" {
		s.Shortcuts = ""
	}
	for i, row := range s.sections()[index].rows {
		if row.number != nil {
			*row.number = *from.rows[i].number
		} else {
			*row.flag = *from.rows[i].flag
		}
	}
}
