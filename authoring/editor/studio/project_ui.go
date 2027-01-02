package studio

import (
	"image"
	"strings"
	"unicode"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func (d *projectDraft) insert(text string) {
	value := []rune(*d.input)
	if d.selectAll {
		value = nil
		d.cursor = 0
		d.selectAll = false
	}
	for _, ch := range text {
		if !unicode.IsPrint(ch) {
			continue
		}
		if len(value) >= 96 {
			d.failed, d.message = true, "Use up to 96 characters per field."
			break
		}
		value = append(value, 0)
		copy(value[d.cursor+1:], value[d.cursor:])
		value[d.cursor] = ch
		d.cursor++
	}
	*d.input = string(value)
}

func (e *studio) projectKey(key platform.Key, ctrl bool) bool {
	d := e.draft
	if d == nil {
		return false
	}
	if d.picker != nil {
		if key == platform.KeyEscape {
			e.closePicker()
			return true
		}
		if key == platform.KeyEnter {
			if e.query == "" && e.resultPage == d.picker.control.index/settingsRows {
				e.closePicker()
				return true
			}
			matches := d.pickRows(e.query)
			if len(matches) > 0 {
				d.picker.control.set(matches[min(len(matches)-1, e.resultPage*settingsRows)].control.index)
				e.closePicker()
			}
			return true
		}
		return false
	}
	if ctrl && key == platform.KeyS {
		e.applyProject()
		return true
	}
	if d.input == nil {
		return e.profileKey(key, ctrl)
	}
	e.painted = image.Point{}
	v := []rune(*d.input)
	switch {
	case key == platform.KeyEscape:
		*d.input = d.original
		d.input = nil
	case key == platform.KeyEnter:
		capture := d.input == &d.name
		d.input = nil
		if capture {
			e.profileAction("capture")
		}
	case key == platform.KeyTab || ctrl && key == platform.KeyF:
		d.input = nil
		return e.profileKey(key, ctrl)
	case ctrl && key == platform.KeyA:
		d.selectAll = true
	case ctrl && key == platform.KeyV && e.win != nil:
		if text, err := e.win.ClipboardRead(); err == nil {
			d.insert(text)
		}
	case ctrl && key == platform.KeyC && e.win != nil:
		_ = e.win.ClipboardWrite(*d.input)
	case key == platform.KeyLeft:
		d.selectAll = false
		d.cursor = max(0, d.cursor-1)
	case key == platform.KeyRight:
		d.selectAll = false
		d.cursor = min(len(v), d.cursor+1)
	case key == platform.KeyHome:
		d.selectAll = false
		d.cursor = 0
	case key == platform.KeyEnd:
		d.selectAll = false
		d.cursor = len(v)
	case key == platform.KeyBackspace || key == platform.KeyDelete:
		if d.selectAll {
			d.insert("")
		} else if key == platform.KeyBackspace && d.cursor > 0 {
			*d.input = string(append(v[:d.cursor-1], v[d.cursor:]...))
			d.cursor--
		} else if key == platform.KeyDelete && d.cursor < len(v) {
			*d.input = string(append(v[:d.cursor], v[d.cursor+1:]...))
		}
	}
	return true
}

func (e *studio) paintProjectControl(p painter, row setting, left, edge, cy int) {
	d, c := e.draft, row.control
	r := image.Rect(edge-268, cy-18, edge, cy+18)
	labelEnd := r.Min.X - 12
	if d.mode == "" && c.modified() {
		labelEnd -= 38
	}
	end := p.text(image.Rect(left, cy-23, labelEnd, cy), row.label, theme.Body, theme.Bright, true)
	if d.mode == "" && c.modified() {
		b := image.Rect(end+8, cy-25, end+36, cy+1)
		if p.over(b) {
			p.box(b, 4, theme.Raised, theme.Raised)
		}
		p.icon("undo", end+22, cy-12, 14, theme.Jade)
		p.register(b, button{name: "Inherit " + row.label, field: "project/" + row.id + "/inherit", do: c.reset})
	}
	p.text(image.Rect(left, cy, r.Min.X-12, cy+23), row.help, theme.Small, theme.Quiet, false)
	id := "project/" + row.id
	if c.text != nil {
		line, fg, bg := uint32(theme.Bevel), uint32(theme.Bright), uint32(theme.Coal)
		value := *c.text
		if d.input == c.text {
			line = theme.Jade
			if d.selectAll && value != "" {
				bg = theme.Selected
			} else {
				v := []rune(value)
				head := string(v[:d.cursor])
				for p.width(head, theme.Small, false) > r.Dx()-40 {
					head = string([]rune(head)[1:])
				}
				value = head + "|" + string(v[d.cursor:])
			}
		} else if value == "" {
			value, fg = "Optional", theme.Quiet
			if row.id == "profile-name" {
				value = "e.g. Lighting review"
			} else if row.id == "preset-name" {
				value = "e.g. Low power"
			}
		}
		p.box(r, 6, bg, line)
		p.text(r.Inset(10), value, theme.Small, fg, false)
		p.register(r, button{role: "textbox", name: row.label, value: *c.text, editing: d.input == c.text, field: id, do: func() {
			e.searching = false
			d.input, d.original, d.cursor, d.selectAll = c.text, *c.text, len([]rune(*c.text)), true
		}})
		return
	}
	p.box(r, 6, theme.Coal, theme.Bevel)
	value := c.choices[c.index]
	fg := uint32(theme.Bright)
	if strings.HasPrefix(value, "Inherit") {
		fg = theme.Soft
	}
	mid := image.Rect(r.Min.X+32, r.Min.Y, edge-32, r.Max.Y)
	if row.disabled {
		p.put(r, value, theme.Small, theme.Quiet, true, alignMid)
		return
	}
	if len(c.choices) > 1 {
		if p.over(mid) {
			p.box(mid.Inset(2), 4, theme.Raised, theme.Raised)
		}
		p.register(mid, button{role: "combobox", name: row.label, value: value, field: id + "/choose", do: func() {
			d.picker = &row
			e.searching, e.resultPage, e.query = true, c.index/settingsRows, ""
		}})
		p.icon("chevron-down", mid.Max.X-12, cy, 12, theme.Quiet)
		mid.Max.X -= 22
	}
	p.put(mid, value, theme.Small, fg, true, alignMid)
	for j, icon := range []string{"minus", "add"} {
		next := c.index + j*2 - 1
		x := r.Min.X + j*(r.Dx()-32)
		b := image.Rect(x, r.Min.Y, x+32, r.Max.Y)
		tint := uint32(theme.Bevel)
		if next >= 0 && next < len(c.choices) {
			tint = theme.Soft
			if p.over(b) {
				p.box(b.Inset(2), 4, theme.Raised, theme.Raised)
				tint = theme.Bright
			}
			p.register(b, button{name: stepLabel(row.label, j), value: value, field: id + "/" + icon, do: func() { c.set(next) }})
		}
		p.icon(icon, x+16, cy, 14, tint)
	}
}

func (e *studio) projectFooter(p painter, x, left, edge, bottom int) {
	d := e.draft
	rect := func(x, w int) image.Rectangle { return image.Rect(x, bottom-52, x+w, bottom-20) }
	p.button(rect(x+12, 96), action{icon: "refresh", label: "Reload"}, button{field: "project/reload", do: func() { d.reload(e.root) }})
	p.button(rect(x+114, 96), action{icon: "import-asset", label: "Presets", primary: d.mode == "presets" || d.mode == "import", off: d.file == nil}, button{field: "project/presets", do: e.openPresets})
	message, fg := d.message, uint32(theme.Quiet)
	if d.failed {
		fg = theme.Danger
	}
	if message == "" {
		message = d.target() + "   /   " + project.SettingsFile
		if missing := d.absentModules(d.values.Modules, d.values.Platforms[d.platform]); len(missing) > 0 {
			message = d.target() + " · Unavailable modules: " + strings.Join(missing, ", ")
		}
	}
	if d.mode == "import" {
		p.paragraph(left, edge-236, bottom-52, message, fg, 2)
		p.button(rect(edge-222, 90), action{label: "Discard"}, button{field: "project/preset/discard", do: e.openPresets})
		p.button(rect(edge-126, 126), action{label: "Use in draft", primary: true, off: len(e.projectChanges()) == 0}, button{field: "project/preset/stage", do: e.stagePreset})
		return
	}
	p.paragraph(left, edge-208, bottom-52, message, fg, 2)
	p.button(rect(edge-194, 90), action{label: "Cancel"}, button{field: "project/cancel", do: e.toggleSettings})
	p.button(rect(edge-94, 94), action{label: "Apply", primary: true, off: d.file == nil}, button{field: "project/apply", do: e.applyProject})
}

func (e *studio) picking() bool { return e.draft != nil && e.draft.picker != nil }

func (e *studio) closePicker() {
	e.draft.picker = nil
	e.query, e.searching, e.resultPage = "", false, 0
	e.painted = image.Point{}
}

func (d *projectDraft) pickRows(query string) []setting {
	query = strings.ToLower(strings.TrimSpace(query))
	var rows []setting
	for i, label := range d.picker.control.choices {
		if strings.Contains(strings.ToLower(label), query) {
			rows = append(rows, setting{label: label, control: &projectControl{index: i}})
		}
	}
	return rows
}

func (e *studio) paintChoice(p painter, row setting, left, edge, cy int) {
	c := e.draft.picker.control
	r := image.Rect(left, cy-24, edge, cy+24)
	selected := row.control.index == c.index
	if selected {
		p.box(r, 6, theme.Selected, theme.Selected)
		p.icon("check", left+20, cy, 16, theme.Jade)
	} else if p.over(r) {
		p.box(r, 6, theme.Steel, theme.Steel)
	}
	p.text(image.Rect(left+40, r.Min.Y, edge-10, r.Max.Y), row.label, theme.Body, theme.Bright, selected)
	p.register(r, button{role: "option", name: row.label, selected: selected, field: "project/choose/" + row.label, do: func() {
		c.set(row.control.index)
		e.closePicker()
	}})
}

// Presets change the draft as a group. Each setting remains editable.
func (e *studio) paintQuality(p painter, left, y int) {
	p.text(image.Rect(left, y, left+100, y+28), "Player quality", theme.Small, theme.Quiet, true)
	for i, item := range []struct {
		name   string
		values project.Rendering
	}{
		{"Low", project.Rendering{AntiAliasing: "off", Scale: 50, ShadowSize: 512, Cascades: 1}},
		{"Medium", project.Rendering{AntiAliasing: "fxaa", Scale: 75, ShadowSize: 1024, Cascades: 2}},
		{"High", project.Rendering{AntiAliasing: "auto", Scale: 100, ShadowSize: 2048, Cascades: 4}},
	} {
		x := left + 106 + i*96
		p.button(image.Rect(x, y, x+88, y+28), action{label: item.name, primary: e.draft.values.Rendering == item.values}, button{role: "radio", selected: e.draft.values.Rendering == item.values, field: "project/quality/" + item.name, do: func() { e.draft.values.Rendering = item.values }})
	}
}
