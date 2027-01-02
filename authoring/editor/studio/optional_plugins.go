package studio

import (
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
)

// Check the actual application graph before saving a selection. Only plugins
// supplied in memory by the host are candidates. Absent IDs remain on disk.
func (e *studio) composePlugins(disabled []string) ([]core.Plugin, error) {
	enabled := slices.Clone(e.required)
	seen := make(map[string]bool)
	for _, p := range e.required {
		if p != nil {
			seen[p.ID()] = true
		}
	}
	for _, p := range e.optional {
		if p == nil || !project.ValidPluginID(p.ID()) || seen[p.ID()] {
			return nil, fmt.Errorf("optional plugins need valid, unique IDs")
		}
		seen[p.ID()] = true
		if !slices.Contains(disabled, p.ID()) {
			enabled = append(enabled, p)
		}
	}
	if _, err := core.Resolve(enabled); err != nil {
		return nil, fmt.Errorf("check enabled plugins: %w", err)
	}
	return enabled, nil
}

const pluginSection = "module/@plugins"

func (d *projectDraft) pluginSections(optional []core.Plugin) []settingsSection {
	var pages []settingsSection
	for i, p := range optional {
		if i%settingsRows == 0 {
			label := "Plugins"
			if len(optional) > settingsRows {
				label += fmt.Sprintf(" · %d", len(pages)+1)
			}
			pages = append(pages, settingsSection{title: label, icon: pluginSection})
		}
		id := p.ID()
		index := 0
		if slices.Contains(d.values.DisabledPlugins, id) {
			index = 1
		}
		row := projectChoice("plugin/"+id, id, "All setups · Restart Studio to apply.", []string{"Enabled", "Disabled"}, index, func(next int) {
			// Draft, file and profiles can share the original slice.
			ids := slices.Clone(d.values.DisabledPlugins)
			idx := slices.Index(ids, id)
			if next == 0 && idx >= 0 {
				ids = slices.Delete(ids, idx, idx+1)
			} else if next == 1 && idx < 0 {
				ids = append(ids, id)
				slices.Sort(ids)
			}
			d.values.DisabledPlugins = ids
		})
		row.control.activation = "Studio restart"
		last := &pages[len(pages)-1]
		last.rows = append(last.rows, row)
	}
	return pages
}
