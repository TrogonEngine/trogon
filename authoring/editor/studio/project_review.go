package studio

import (
	"fmt"
	"image"
	"maps"
	"reflect"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type projectChange struct {
	id, label, before, after string
	revert                   func()
}

func (c *projectControl) display() string {
	if c.text != nil {
		if *c.text == "" {
			return "—"
		}
		return *c.text
	}
	return c.choices[c.index]
}

// Use the same formatters as the editable controls. Dynamic file lists and
// custom numbers can differ between drafts, so restore their actual values.
func (d *projectDraft) revertField(id string, src project.Settings, old, current *projectControl) {
	switch id {
	case "game-scene":
		d.values.GameScene = src.GameScene
	case "game-program":
		d.values.GameProgram = src.GameProgram
	case "scenes":
		d.values.Startup.Scenes = slices.Clone(src.Startup.Scenes)
	case "screen-path":
		d.values.Startup.Screen = src.Snapshot().Startup.Screen
	case "character":
		d.values.Startup.Character = src.Startup.Character
	case "locale":
		d.values.Startup.Locale = src.Startup.Locale
	default:
		switch {
		case current.text != nil:
			*current.text = *old.text
		case current.number != nil:
			*current.number = *old.number
		default:
			current.set(old.index)
		}
	}
}

func (e *studio) projectChanges() []projectChange {
	d := e.draft
	if d.file == nil {
		return nil
	}
	before, after := *d, *d
	preview := d.mode == "import"
	if preview {
		after.values = *d.pending
	} else if d.mode == "compare" {
		after.values = d.values.WithProfile(d.values.Profiles[d.selected])
	} else {
		before.values = d.file.Values
	}
	var changes []projectChange
	original := before.sections(e)
	// Controls bind to the real draft only when the user can revert a row.
	target := d
	if d.mode == "compare" || preview {
		target = &after
	}
	for i, section := range target.sections(e) {
		if isModule(section) && section.icon != pluginSection {
			continue
		}
		for j, row := range section.rows {
			old, cur := original[i].rows[j].control, row.control
			from, to := old.display(), cur.display()
			if old.text != nil && *old.text != *cur.text || from != to {
				changes = append(changes, projectChange{row.id, row.label, from, to, func() { d.revertField(row.id, before.values, old, cur) }})
			}
		}
	}
	changes = append(changes, d.moduleChanges(before.values, after.values)...)
	if d.mode == "compare" || preview {
		return changes
	}
	names := maps.Clone(before.values.Profiles)
	if names == nil {
		names = make(map[string]project.Profile)
	}
	maps.Copy(names, d.values.Profiles)
	for _, name := range slices.Sorted(maps.Keys(names)) {
		old, exists := before.values.Profiles[name]
		cur, kept := d.values.Profiles[name]
		if exists && kept && reflect.DeepEqual(old, cur) {
			continue
		}
		from, to := "Saved", "Updated"
		if !exists {
			from, to = "—", "New"
		}
		if !kept {
			to = "Removed"
		}
		changes = append(changes, projectChange{"profile/" + name, "Profile · " + name, from, to, func() {
			if exists {
				if d.values.Profiles == nil {
					d.values.Profiles = make(map[string]project.Profile)
				}
				d.values.Profiles[name] = old
			} else {
				delete(d.values.Profiles, name)
			}
		}})
	}
	return changes
}

func (e *studio) paintReview(p painter, y, left, edge int) {
	d := e.draft
	changes := e.projectChanges()
	comparing := d.mode == "compare" || d.mode == "import"
	from, to := "Saved", "Draft"
	if comparing {
		from, to = "Draft", d.selected
		if d.mode == "import" {
			to = "Preset"
		}
	}
	last := max(0, (len(changes)-1)/settingsRows)
	d.reviewPage = min(d.reviewPage, last)
	unit := "change"
	if comparing {
		unit = "difference"
	}
	if len(changes) != 1 {
		unit += "s"
	}
	note := fmt.Sprintf("%d %s   /   %s", len(changes), unit, d.target())
	p.text(image.Rect(left+202, y, edge-105, y+68), note, theme.Small, theme.Quiet, false)
	p.hline(left, edge, y+69, theme.Seam)
	p.text(image.Rect(left, y+70, left+184, y+115), "Setting", theme.Small, theme.Quiet, true)
	p.text(image.Rect(left+186, y+70, left+336, y+115), from, theme.Small, theme.Quiet, true)
	p.text(image.Rect(left+345, y+70, edge-110, y+115), to, theme.Small, theme.Jade, true)
	if last > 0 {
		p.put(image.Rect(edge-82, y+70, edge-28, y+115), fmt.Sprintf("%d / %d", d.reviewPage+1, last+1), theme.Small, theme.Soft, true, alignMid)
		for i, label := range []string{"‹", "›"} {
			next := d.reviewPage + 2*i - 1
			if next < 0 || next > last {
				continue
			}
			x := edge - 108 + i*80
			p.button(image.Rect(x, y+78, x+28, y+106), action{label: label}, button{field: fmt.Sprintf("project/review/%d", next), do: func() { d.reviewPage = next }})
		}
	}
	p.hline(left, edge, y+115, theme.Seam)
	if len(changes) == 0 {
		message := "No unsaved changes"
		if comparing {
			message = "This profile matches your draft"
			if d.mode == "import" {
				message = "This preset matches your draft"
			}
		}
		p.put(image.Rect(left, y+248, edge, y+304), message, theme.Title, theme.Soft, true, alignMid)
		return
	}
	first := d.reviewPage * settingsRows
	for i, c := range changes[first:min(first+settingsRows, len(changes))] {
		cy := y + 151 + i*72
		if i > 0 {
			p.hline(left, edge, cy-36, theme.Seam)
		}
		p.text(image.Rect(left, cy-22, left+176, cy+22), c.label, theme.Body, theme.Bright, true)
		p.text(image.Rect(left+186, cy-22, left+336, cy+22), c.before, theme.Small, theme.Soft, false)
		end := edge
		if !comparing {
			end -= 94
			p.button(image.Rect(edge-84, cy-15, edge, cy+15), action{label: "Revert"}, button{field: "project/revert/" + c.id, do: func() { c.revert(); d.info("", false) }})
		}
		p.text(image.Rect(left+345, cy-22, end, cy+22), c.after, theme.Small, theme.Jade, true)
	}
}
