package studio

import (
	"bytes"
	"fmt"
	"image"
	"maps"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/extension"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/foundation/core"
)

// Studio registers the same renderer and audio descriptors a standalone game reads.
// Other plugins can contribute pages in Build in either order.
func registerPlayerSettings(a *core.App) error {
	for _, p := range launch.PlayerPages() {
		if err := extension.Settings(a).Register(p); err != nil {
			return err
		}
	}
	return nil
}

func isModule(s settingsSection) bool { return strings.HasPrefix(s.icon, "module/") }

func (d *projectDraft) moduleSections() []settingsSection {
	var pages []settingsSection
	for _, page := range d.modules {
		rows := d.moduleRows(page, d.platform)
		for i, chunk := 0, rows; len(chunk) > 0; i++ {
			title, id := page.Label, "module/"+page.ID
			if len(rows) > settingsRows {
				title += fmt.Sprintf(" · %d", i+1)
				id += fmt.Sprintf("/%d", i)
			}
			n := min(settingsRows, len(chunk))
			pages = append(pages, settingsSection{title, id, chunk[:n]})
			chunk = chunk[n:]
		}
	}
	return pages
}

func targetLabel(id string) string {
	switch id {
	case "linux":
		return "Linux"
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	default:
		return id
	}
}

func (d *projectDraft) moduleRows(page module.Page, target string) []setting {
	layers := d.values.ModuleLayers(target, nil)
	active := layers[len(layers)-1]
	current, err := page.Resolve(layers...)
	if err != nil {
		// Reload rejects invalid files before exposing them to the panel.
		return nil
	}
	base, _ := page.Resolve(layers[:len(layers)-1]...)
	var rows []setting
	for _, field := range page.Fields {
		v := current[field.ID]
		overridden := v.Source == active.Source
		names := []string{"Inherit · " + field.Display(base[field.ID].Value)}
		selected := 0
		for i, opt := range field.Options {
			names = append(names, field.Display(opt.Value))
			if overridden && opt.Value == v.Value {
				selected = i + 1
			}
		}
		id := "module/" + page.ID + "/" + field.ID
		help := targetLabel(v.Source) + " · " + field.Help
		if page.ID == "render.memory" && field.ID == "ceiling_mib" {
			_, cfg, err := launch.ConfigFor(d.values, target, nil)
			if err == nil && cfg.VRAMBudget != 0 {
				help = fmt.Sprintf("%s · Effective budget %d MiB", targetLabel(v.Source), cfg.VRAMBudget>>20)
			}
		}
		locked := target != "" && !field.PerPlatform
		if locked {
			help = "Set this for all platforms."
		}
		if !v.Enabled {
			for _, dep := range page.Fields {
				if dep.ID == field.Requires {
					help = "Requires " + dep.Label
				}
			}
		}
		row := projectChoice(id, field.Label, help, names, selected, func(index int) {
			if locked {
				return
			}
			var value any
			if index != 0 {
				value = field.Options[index-1].Value
			}
			if err := d.setModule(page, target, field.ID, value); err != nil {
				d.info(err.Error(), true)
			}
		})
		row.disabled = locked || !v.Enabled
		row.control.activation = page.ApplyAt
		rows = append(rows, row)
	}
	return rows
}

func (d *projectDraft) setModule(page module.Page, target, id string, value any) error {
	if target == "" {
		return page.Set(&d.values.Modules, id, value)
	}
	targets := d.values.Platforms
	v := targets[target]
	if err := page.Set(&v, id, value); err != nil {
		return err
	}
	if len(v) == 0 {
		delete(targets, target)
		if len(targets) == 0 {
			d.values.Platforms = nil
		}
	} else {
		if targets == nil {
			targets = make(map[string]module.Values)
			d.values.Platforms = targets
		}
		targets[target] = v
	}
	return nil
}

// Both dropdowns use the normal filterable value picker. The rail stays
// the same height as providers and fields are added.
func (e *studio) moduleBar(p painter, pages []settingsSection, left, y int) {
	d := e.draft
	first := slices.IndexFunc(pages, isModule)
	labels := make([]string, 0, len(pages)-first)
	for _, s := range pages[first:] {
		labels = append(labels, s.title)
	}
	selector := func(x, width int, id, title string, options []string, index int, change func(int)) {
		row := projectChoice(id, title, "", options, index, change)
		p.button(image.Rect(x, y, x+width, y+28), action{label: options[index], icon: "chevron-down"}, button{field: "project/" + id, do: func() {
			d.input = nil
			d.picker = &row
			e.searching, e.resultPage, e.query = true, index/settingsRows, ""
		}})
	}
	selector(left, 202, "modules", "Module", labels, e.page-first, func(i int) { e.page = first + i })
	if pages[e.page].icon == pluginSection {
		return
	}
	targets := []string{"", "linux", "windows", "darwin"}
	for _, name := range slices.Sorted(maps.Keys(d.values.Platforms)) {
		if !slices.Contains(targets, name) {
			targets = append(targets, name)
		}
	}
	if !slices.Contains(targets, d.platform) {
		targets = append(targets, d.platform)
	}
	names := append([]string{"All platforms", "Linux", "Windows", "macOS"}, targets[4:]...)
	selector(left+210, 152, "target", "Target", names, slices.Index(targets, d.platform), func(i int) { d.platform = targets[i] })
}

// Compare stored overrides for every target, even when a different target
// is visible. A changed inherited value is not an additional edit.
func (d *projectDraft) moduleChanges(before, after project.Settings) []projectChange {
	targets := map[string]bool{"": true}
	for name := range before.Platforms {
		targets[name] = true
	}
	for name := range after.Platforms {
		targets[name] = true
	}
	var changes []projectChange
	for _, target := range slices.Sorted(maps.Keys(targets)) {
		if target != "" && d.mode == "compare" {
			continue
		}
		for _, page := range d.modules {
			read := func(s project.Settings) map[string]module.Resolved {
				layers := s.ModuleLayers(target, nil)
				values, _ := page.Resolve(layers[len(layers)-1])
				return values
			}
			old, now := read(before), read(after)
			for _, field := range page.Fields {
				from, to := old[field.ID], now[field.ID]
				if from.Value == to.Value && from.Source == to.Source {
					continue
				}
				label, id := field.Label, "module/"+page.ID+"/"+field.ID
				if target != "" {
					label = targetLabel(target) + " · " + label
					id += "/" + target
				}
				display := func(v module.Resolved) string {
					if v.Source == "Default" {
						return "Inherit"
					}
					return field.Display(v.Value)
				}
				changes = append(changes, projectChange{id, label, display(from), display(to), func() {
					value := from.Value
					if from.Source == "Default" {
						value = nil
					}
					if err := d.setModule(page, target, field.ID, value); err != nil {
						d.info(err.Error(), true)
					}
				}})
			}
		}
	}
	return append(changes, d.absentChanges(before.Modules, after.Modules)...)
}

// A missing provider must not silently lose data during a profile load.
// Compare its payload as one unit, without interpreting or displaying it.
func (d *projectDraft) absentModules(sets ...module.Values) []string {
	ids := map[string]bool{}
	for _, set := range sets {
		for id := range set {
			ids[id] = true
		}
	}
	for _, page := range d.modules {
		delete(ids, page.ID)
	}
	return slices.Sorted(maps.Keys(ids))
}

func (d *projectDraft) absentChanges(before, after module.Values) []projectChange {
	var changes []projectChange
	for _, id := range d.absentModules(before, after) {
		a, b := before[id], after[id]
		if bytes.Equal(a, b) {
			continue
		}
		from, to := "Stored", "Replaced"
		if a == nil {
			from, to = "—", "Added"
		}
		if b == nil {
			to = "Removed"
		}
		changes = append(changes, projectChange{"absent/" + id, id, from, to, func() {
			if a == nil {
				delete(d.values.Modules, id)
				return
			}
			if d.values.Modules == nil {
				d.values.Modules = module.Values{}
			}
			d.values.Modules[id] = bytes.Clone(a)
		}})
	}
	return changes
}
