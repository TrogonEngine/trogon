package studio

import (
	"fmt"
	"image"
	"maps"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type profilePanel struct {
	presetPanel
	mode, confirm  string
	name, selected string
	reviewPage     int
}

func (d *projectDraft) target() string {
	if d.profile != "" {
		return d.profile
	}
	return "Default"
}

func (e *studio) profilePage(mode string) {
	d := e.draft
	if d.confirm != "" {
		d.info("", false)
	}
	if mode != "import" {
		d.pending = nil
	}
	if d.mode == "import" || d.mode == "presets" {
		d.info("", false)
	}
	d.mode, d.confirm, d.reviewPage = mode, "", 0
	d.projectFilters = projectFilters{}
	d.picker, d.input = nil, nil
	e.searching, e.query, e.resultPage = false, "", 0
	e.painted = image.Point{}
}

func (e *studio) profileTabs(p painter, x, bottom int) {
	for i, item := range []struct{ id, label string }{{"profiles", "Profiles"}, {"review", "Review"}} {
		pos := x + 12 + i*102
		p.button(image.Rect(pos, bottom-82-ctlH, pos+96, bottom-82), action{label: item.label, primary: e.draft.mode == item.id}, button{field: "project/" + item.id, do: func() { e.profilePage(item.id) }})
	}
}

func (d *projectDraft) info(message string, failed bool) {
	d.message, d.failed = message, failed
}

func (e *studio) profileKey(key platform.Key, ctrl bool) bool {
	d := e.draft
	if d.mode == "" {
		return false
	}
	switch {
	case key == platform.KeyEscape:
		if d.confirm != "" {
			d.confirm = ""
			d.info("", false)
		} else if d.mode == "import" {
			e.openPresets()
		} else if d.mode == "compare" {
			e.profilePage("profiles")
		} else {
			e.profilePage("")
		}
	case ctrl && key == platform.KeyF:
		e.profilePage("")
		e.searching = true
	case key == platform.KeyRight:
		d.reviewPage++
	case key == platform.KeyLeft:
		d.reviewPage = max(0, d.reviewPage-1)
	}
	e.painted = image.Point{}
	return true
}

func (e *studio) paintProfilePage(p painter, x, y, left, edge, bottom int) {
	d := e.draft
	title := map[string]string{"presets": "Settings presets", "import": "Preview import", "profiles": "Project profiles", "review": "Review changes", "compare": "Compare profile"}[d.mode]
	p.text(image.Rect(left, y, edge-120, y+68), title, 17, theme.Bright, true)
	p.button(image.Rect(edge-94, y+18, edge, y+50), action{label: "Back"}, button{field: "project/back", do: func() {
		if d.mode == "import" {
			e.openPresets()
		} else if d.mode == "compare" {
			e.profilePage("profiles")
		} else {
			e.profilePage("")
		}
	}})
	if d.mode == "presets" {
		e.paintPresets(p, y, left, edge)
	} else if d.mode == "profiles" {
		e.paintProfiles(p, y, left, edge)
	} else {
		e.paintReview(p, y, left, edge)
	}
	p.hline(x+1, edge+25, bottom-70, theme.Seam)
	e.projectFooter(p, x, left, edge, bottom)
}

func (e *studio) paintProfiles(p painter, y, left, edge int) {
	d := e.draft
	p.text(image.Rect(left, y+59, edge, y+85), "Capture maps, player settings and your Studio setup. Project identity stays shared.", theme.Small, theme.Soft, false)
	p.hline(left, edge, y+96, theme.Seam)
	row := projectText("profile-name", "New profile", "Name a copy of the current draft.", &d.name)
	e.paintProjectControl(p, row, left, edge, y+133)
	p.button(image.Rect(edge-141, y+164, edge, y+196), action{label: "Save copy", icon: "save"}, button{field: "project/capture", do: func() { e.profileAction("capture") }})
	p.hline(left, edge, y+218, theme.Seam)
	names := slices.Sorted(maps.Keys(d.values.Profiles))
	if len(names) == 0 {
		p.put(image.Rect(left, y+261, edge, y+309), "No other profiles yet", theme.Title, theme.Soft, true, alignMid)
		p.put(image.Rect(left, y+307, edge, y+341), "Enter a name above, choose Save copy, then Apply.", theme.Body, theme.Quiet, false, alignMid)
		return
	}
	if !slices.Contains(names, d.selected) {
		d.selected = names[0]
	}
	choice := projectChoice("profile-select", "Saved profiles", "Select a snapshot to compare or load.", names, slices.Index(names, d.selected), func(i int) {
		d.selected, d.confirm = names[i], ""
		d.info("", false)
	})
	e.paintProjectControl(p, choice, left, edge, y+255)
	v := d.values.Profiles[d.selected]
	scene := strings.Join(v.Startup.Scenes, ", ")
	if scene == "" {
		scene = "Default maps"
	}
	p.box(image.Rect(left, y+294, edge, y+364), 6, theme.Coal, theme.Seam)
	p.text(image.Rect(left+14, y+299, edge-14, y+330), scene, theme.Body, theme.Bright, true)
	summary := fmt.Sprintf("%d × %d   /   %s   /   %d%% scale   /   %d Studio overrides", v.Window.Width, v.Window.Height, strings.ToUpper(v.Rendering.AntiAliasing), v.Rendering.Scale, len(v.Studio))
	p.text(image.Rect(left+14, y+328, edge-14, y+358), summary, theme.Small, theme.Soft, false)
	for i, a := range []struct{ id, label string }{{"compare", "Compare"}, {"load", "Load into draft"}, {"replace", "Replace"}, {"delete", "Delete"}} {
		l := left + i*152
		label := a.label
		if d.confirm == a.id {
			label = "Confirm " + strings.ToLower(a.id)
		}
		p.button(image.Rect(l, y+386, l+142, y+420), action{label: label, primary: d.confirm == a.id}, button{field: "project/" + a.id, do: func() { e.profileAction(a.id) }})
	}
	p.text(image.Rect(left, y+430, edge, y+463), "Apply saves changes to the project file. Cancel discards the draft.", theme.Small, theme.Quiet, false)
}

func (e *studio) profileAction(action string) {
	d := e.draft
	if d.file == nil {
		return
	}
	name := d.selected
	if action == "capture" {
		name = strings.TrimSpace(d.name)
		if err := project.CheckProfileName(name); err != nil {
			d.info(err.Error(), true)
			return
		}
		if _, exists := d.values.Profiles[name]; exists || name == d.profile {
			d.info("That name is in use. Choose another name.", true)
			return
		}
	} else if _, ok := d.values.Profiles[name]; !ok {
		return
	}
	if action == "replace" || action == "delete" || action == "load" {
		if d.confirm != action {
			d.confirm = action
			message := "Replace the saved copy of " + name + "?"
			if action == "delete" {
				message = "Remove " + name + " from the draft?"
			}
			if action == "load" {
				message = "Replace the current draft setup with " + name + "?"
			}
			d.info(message, false)
			return
		}
	}
	d.confirm = ""
	switch action {
	case "capture", "replace":
		if err := d.checkSetup(e.root, d.values); err != nil {
			d.info(err.Error(), true)
			return
		}
		if d.values.Profiles == nil {
			d.values.Profiles = map[string]project.Profile{}
		}
		d.values.Profiles[name] = d.values.Snapshot()
		d.selected, d.name = name, ""
		d.info("Profile in draft. Choose Apply to save.", false)
	case "compare", "load":
		s := d.values.WithProfile(d.values.Profiles[name])
		if _, err := resolveStudio(e.personal(), s); err != nil {
			d.info(err.Error(), true)
			return
		}
		if action == "compare" {
			d.info("", false)
			e.profilePage("compare")
			return
		}
		d.values = s
		d.info("Loaded "+name+" into the draft.", false)
		e.profilePage("review")
	case "delete":
		delete(d.values.Profiles, name)
		d.selected = ""
		d.info("Removed from draft. Choose Apply to save.", false)
	}
}

func (d *projectDraft) checkSetup(root string, s project.Settings) error {
	if err := s.CheckModules(d.modules); err != nil {
		return err
	}
	if err := s.Validate(); err != nil {
		return err
	}
	if s.Startup.Locale != "" && !slices.Contains(d.locales, s.Startup.Locale) {
		return fmt.Errorf("unknown screen locale %q", s.Startup.Locale)
	}
	return s.CheckFiles(root)
}
