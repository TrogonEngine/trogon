package studio

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/design/uiscreen"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// The whitelist deliberately excludes user identity, updates, shortcuts,
// appearance and every save/recovery preference. New sections are opt-in.
func (s *Settings) projectSections() []settingsSection {
	sections := s.sections()
	// A project can suggest widths, but side preference belongs to the user.
	for i := range sections {
		if sections[i].icon == "panel" {
			sections[i].rows = slices.DeleteFunc(sections[i].rows, func(row setting) bool { return row.id == "inspector-left" })
		}
	}
	return slices.DeleteFunc(sections, func(sec settingsSection) bool {
		switch sec.icon {
		case "panel", "screen", "cube", "camera", "grid-snap", "meter":
			return false
		}
		return true
	})
}

// Resolve overrides on a fresh copy. A bad value discards the full overlay.
func resolveStudio(user Settings, shared project.Settings) (Settings, error) {
	count := 0
	for _, sec := range user.projectSections() {
		for _, row := range sec.rows {
			raw, ok := shared.Studio[row.id]
			if !ok {
				continue
			}
			count++
			var to any = row.flag
			if row.number != nil {
				to = row.number
			}
			if strings.TrimSpace(string(raw)) == "null" || json.Unmarshal(raw, to) != nil {
				return Settings{}, fmt.Errorf("invalid override for %s", row.label)
			}
		}
	}
	if count != len(shared.Studio) {
		return Settings{}, errors.New("unsupported Studio override in project settings")
	}
	return user, user.validate()
}

func (e *studio) configureProject(s project.Settings) error {
	e.scoped = nil
	if len(s.Studio) == 0 {
		return nil
	}
	opts, err := resolveStudio(e.personal(), s)
	if err != nil {
		return err
	}
	e.scoped = &opts
	return nil
}

type projectDraft struct {
	projectFilters
	modules  []module.Page
	platform string
	profile  string
	profilePanel
	file      *project.FileSettings
	values    project.Settings
	paths     map[string][]string
	programs  []string
	locales   []string
	message   string
	failed    bool
	picker    *setting
	input     *string
	original  string
	cursor    int
	selectAll bool
}

func (e *studio) openProjectPanel() {
	if e.draft != nil {
		return
	}
	if !e.panelOpen {
		e.togglePanel()
	}
	if !e.panelOpen {
		return
	}
	e.page, e.resultPage, e.query, e.searching = 0, 0, "", false
	e.painted = image.Point{}
	d := &projectDraft{values: project.DefaultSettings(), profile: e.profileName, modules: e.modules}
	e.draft = d
	if e.shared != nil {
		d.profile = e.shared.ProfileName()
	}
	d.reload(e.root)
	if err := e.loadFavorites(); err != nil && !d.failed {
		d.info("Cannot read favourites. "+err.Error(), true)
	}
}

func (d *projectDraft) reload(root string) {
	f, err := project.ReadProfile(root, d.profile)
	if err == nil {
		_, err = resolveStudio(DefaultSettings(), f.Values)
	}
	if err == nil {
		err = f.Values.CheckModules(d.modules)
	}
	if err != nil {
		d.failed, d.message = true, "Cannot load settings. "+err.Error()
		return
	}
	d.file, d.values = f, f.Values
	d.values.CloneModules()
	d.values.Studio = maps.Clone(f.Values.Studio)
	d.values.Profiles = maps.Clone(f.Values.Profiles)
	d.profilePanel = profilePanel{}
	d.input, d.picker, d.failed, d.message = nil, nil, false, ""
	d.paths = make(map[string][]string)
	d.locales = nil
	dir, err := os.OpenRoot(root)
	if err == nil {
		defer dir.Close()
		var files []string
		files, err = world.SceneFiles(dir, ".scene", ".screen", ".character")
		for _, name := range files {
			ext := path.Ext(name)
			d.paths[ext] = append(d.paths[ext], name)
		}
	}
	if err == nil {
		d.programs, err = project.Programs(root)
	}
	if err == nil {
		var all []uiscreen.Locale
		all, err = uiscreen.Locales(os.DirFS(filepath.Join(root, uiscreen.LocaleDir)))
		for _, l := range all {
			d.locales = append(d.locales, l.Name)
		}
	}
	if err != nil {
		d.failed, d.message = true, err.Error()
	}
}

func (e *studio) applyProject() {
	d := e.draft
	if d == nil || d.file == nil || d.picker != nil || d.mode == "import" {
		return
	}
	s := d.values
	pluginsChanged := !slices.Equal(s.DisabledPlugins, d.file.Values.DisabledPlugins)
	opts, err := resolveStudio(e.personal(), s)
	if err == nil && s.Startup.Locale != "" && !slices.Contains(d.locales, s.Startup.Locale) {
		err = errors.New("unknown screen locale")
	}
	if err == nil {
		err = s.CheckModules(d.modules)
	}
	if err == nil && len(e.optional) != 0 {
		_, err = e.composePlugins(s.DisabledPlugins)
	}
	if err == nil {
		err = d.file.Save(s)
	}
	if err != nil {
		d.failed, d.message = true, err.Error()
		e.painted = image.Point{}
		return
	}
	oldHeading := 0
	if e.shared != nil {
		oldHeading = e.shared.Values.Preview.Heading
	}
	headingChanged := s.Preview.Heading != oldHeading
	e.shared = d.file
	e.setProgram()
	e.scoped = nil
	if len(s.Studio) > 0 {
		e.scoped = &opts
	}
	e.view.configure(e.options())
	if e.win != nil {
		e.win.SetTitle(e.windowTitle())
	}
	e.toggleSettings()
	if err := e.applyGraphics(); err != nil {
		e.fail(fmt.Errorf("settings saved, graphics update failed: %w", err))
		return
	}
	if e.view.w != nil {
		if err := e.view.preview(s.Preview, headingChanged); err != nil {
			e.fail(fmt.Errorf("settings saved, preview failed: %w", err))
			return
		}
		e.redraw()
	}
	e.status = "Project settings saved    /    Startup changes apply on next open"
	if pluginsChanged {
		e.status = "Project saved. Restart Studio to apply plugin changes."
	}
}

// A project control writes into the draft. Arrow buttons move through
// choices, while a text input points directly to its draft field.
type projectControl struct {
	activation string
	text       *string
	number     *int
	initial    int
	choices    []string
	index      int
	set        func(int)
	reset      func()
}

func projectText(id, label, help string, field *string) setting {
	return setting{id: id, label: label, help: help, control: &projectControl{text: field, reset: func() { *field = "" }}}
}

func projectChoice(id, label, help string, names []string, index int, set func(int)) setting {
	return setting{id: id, label: label, help: help, control: &projectControl{choices: names, index: index, set: set, reset: func() { set(0) }}}
}

func projectPath(id, label, help, empty string, names []string, field *string) setting {
	values := append([]string{""}, names...)
	if !slices.Contains(values, *field) {
		values = append(values, *field)
	}
	names = append([]string{empty}, values[1:]...)
	return projectChoice(id, label, help, names, slices.Index(values, *field), func(i int) { *field = values[i] })
}

func (d *projectDraft) startup(e *studio) settingsSection {
	s := &d.values.Startup
	scenes := append([]string{"Default"}, d.paths[".scene"]...)
	current := strings.Join(s.Scenes, ",")
	selected := 0
	if len(s.Scenes) > 0 {
		selected = slices.Index(scenes, current)
		if selected < 0 {
			selected = len(scenes)
			scenes = append(scenes, current)
		}
	}
	open := make([]string, len(e.open))
	for i, sc := range e.open {
		open[i] = sc.Path
	}
	if len(open) > 1 && !slices.Contains(scenes, strings.Join(open, ",")) {
		scenes = append(scenes, strings.Join(open, ","))
	}
	labels := slices.Clone(scenes)
	for i, v := range labels {
		if strings.Contains(v, ",") {
			labels[i] = fmt.Sprintf("%d scenes · %s", strings.Count(v, ",")+1, strings.ReplaceAll(v, ",", ", "))
		}
	}
	screens := append([]string{"Default", "None"}, d.paths[".screen"]...)
	screen := 0
	if s.Screen != nil {
		screen = 1
		if *s.Screen != "" {
			screen = slices.Index(screens, *s.Screen)
			if screen < 0 {
				screen = len(screens)
				screens = append(screens, *s.Screen)
			}
		}
	}
	return settingsSection{"Maps & startup", "assets", []setting{
		projectPath("game-scene", "Game map", "Initial scene for game hosts.", "None", d.paths[".scene"], &d.values.GameScene),
		d.programSetting(),
		projectChoice("scenes", "Studio maps", "Choose a scene or the open set.", labels, selected, func(i int) {
			s.Scenes = nil
			if i > 0 {
				s.Scenes = strings.Split(scenes[i], ",")
			}
		}),
		projectChoice("screen-path", "Studio screen", "Default uses screens/hud.screen.", screens, screen, func(i int) {
			s.Screen = nil
			if i > 0 {
				v := ""
				if i > 1 {
					v = screens[i]
				}
				s.Screen = &v
			}
		}),
		projectPath("character", "Character preset", "Open a character for editing.", "None", d.paths[".character"], &s.Character),
		projectPath("locale", "Screen language", "Initial preview language.", "Default", d.locales, &s.Locale),
	}}
}

func (d *projectDraft) override(row setting) setting {
	names := []string{"Inherit"}
	choices := row.choices
	n := 0
	if row.flag != nil {
		choices = []int{0, 1}
		names = append(names, "Off", "On")
		if *row.flag {
			n = 1
		}
	} else {
		n = *row.number
		for _, v := range choices {
			names = append(names, row.format(v))
		}
	}
	index := 0
	if _, ok := d.values.Studio[row.id]; ok {
		index = slices.Index(choices, n) + 1
	} else {
		names[0] += " · " + names[slices.Index(choices, n)+1]
	}
	return projectChoice(row.id, row.label, row.help, names, index, func(i int) {
		if i == 0 {
			delete(d.values.Studio, row.id)
			return
		}
		if d.values.Studio == nil {
			d.values.Studio = map[string]json.RawMessage{}
		}
		var value any = choices[i-1]
		if row.flag != nil {
			value = i == 2
		}
		d.values.Studio[row.id], _ = json.Marshal(value)
	})
}

func playerNumber(id, label, help string, field *int, initial int, choices []int, format func(int) string) setting {
	if !slices.Contains(choices, *field) {
		choices = append(choices, *field)
		slices.Sort(choices)
	}
	names := make([]string, len(choices))
	for i, v := range choices {
		names[i] = format(v)
	}
	row := projectChoice(id, label, help, names, slices.Index(choices, *field), func(i int) { *field = choices[i] })
	row.control.number = field
	row.control.initial = initial
	row.control.reset = func() { *field = initial }
	return row
}

func playerSwitch(id, label, help string, field *bool) setting {
	index := 0
	if !*field {
		index = 1
	}
	return projectChoice(id, label, help, []string{"On", "Off"}, index, func(i int) { *field = i == 0 })
}

func (d *projectDraft) sections(e *studio) []settingsSection {
	s := &d.values
	w, r := &s.Window, &s.Rendering
	defaults := project.DefaultSettings()
	aa := []string{"auto", "off", "fxaa", "msaa4x", "spatial", "quality", "taa", "taa4x"}
	sections := []settingsSection{
		{"General", "flag", []setting{
			projectText("name", "Project name", "Window title and player name.", &s.Name),
			projectText("company", "Company", "Publisher or team name.", &s.Company),
			projectText("version", "Project version", "Your project's version label.", &s.Version),
			projectText("app-id", "Application ID", "For example, com.example.game.", &s.AppID),
		}},
		d.startup(e),
		{"Player window", "play", []setting{
			playerNumber("player-width", "Width", "Initial client width.", &w.Width, defaults.Window.Width, []int{640, 800, 960, 1024, 1152, 1280, 1366, 1440, 1600, 1920, 2560, 3440, 3840}, units(" px", "")),
			playerNumber("player-height", "Height", "Initial client height.", &w.Height, defaults.Window.Height, []int{360, 480, 540, 600, 720, 768, 800, 900, 1080, 1200, 1440, 2160}, units(" px", "")),
			playerSwitch("resizable", "Resizable", "Allow players to resize the window.", &w.Resizable),
			playerSwitch("player-vsync", "Vertical sync", "Pace frames to the display.", &w.VSync),
			playerNumber("player-fps", "Frame limit", "Cap the frame rate.", &w.MaxFPS, 0, []int{0, 24, 30, 45, 60, 75, 90, 120, 144, 165, 240}, units(" fps", "Unlimited")),
		}},
		{"Rendering", "shaded-cube", []setting{
			projectChoice("player-aa", "Anti-aliasing", "Smooth edges in the player.", []string{"Automatic", "Off", "FXAA", "MSAA 4×", "Spatial", "Quality", "Temporal", "Temporal 4×"}, slices.Index(aa, r.AntiAliasing), func(i int) { r.AntiAliasing = aa[i] }),
			playerNumber("render-scale", "Resolution scale", "Scale scene passes only.", &r.Scale, 100, []int{50, 75, 100}, units("%", "")),
			playerNumber("shadow-size", "Shadow resolution", "Size of each shadow map.", &r.ShadowSize, 0, []int{0, 256, 512, 1024, 2048, 4096}, units(" px", "Engine default")),
			playerNumber("cascades", "Sun cascades", "Split sun shadows by distance.", &r.Cascades, 0, []int{0, 1, 2, 3, 4}, units("", "Engine default")),
			playerNumber("budget", "Video memory budget", "Limit texture detail under load.", &r.BudgetMB, 0, []int{0, 256, 512, 1024, 2048, 4096, 8192, 16384}, units(" MiB", "Device limit")),
		}},
	}
	sections = append(sections, previewSections(&s.Preview)...)
	opts, _ := resolveStudio(e.personal(), *s)
	for _, sec := range opts.projectSections() {
		for i, row := range sec.rows {
			sec.rows[i] = d.override(row)
		}
		sections = append(sections, sec)
	}
	sections = append(sections, d.moduleSections()...)
	return append(sections, d.pluginSections(e.optional)...)
}
