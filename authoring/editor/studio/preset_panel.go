package studio

import (
	"errors"
	"image"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type presetPanel struct {
	scope                     int
	presetName, source        string
	names                     []string
	pending                   *project.Settings
	importScope, importTarget string
}

func (e *studio) openPresets() {
	d := e.draft
	if d.file == nil {
		return
	}
	e.profilePage("presets")
	d.info("", false)
	names, err := e.presetFiles(e.presetFolder())
	if err != nil {
		d.info(err.Error(), true)
		return
	}
	d.names = names
	if len(names) > 0 && !slices.Contains(names, d.source) {
		d.source = names[0]
	}
}

// Validate into a separate setup. No project file or draft is changed until
// the user has reviewed the differences and explicitly staged the import.
func (e *studio) previewPreset(data []byte) error {
	d := e.draft
	in, err := parsePreset(data)
	if err != nil {
		return err
	}
	s, err := d.candidate(in)
	if err != nil {
		return err
	}
	if err = e.checkPreset(s); err != nil {
		return err
	}
	d.pending = &s
	d.importScope, d.importTarget = in.Scope, in.Target
	e.profilePage("import")
	d.info("Preview only. Use in draft to review before saving.", false)
	if in.Target != "" {
		d.info("Target "+targetLabel(in.Target)+" · Changes affect every profile.", false)
	}
	return nil
}

func (e *studio) stagePreset() {
	d := e.draft
	if d.mode != "import" || d.pending == nil || len(e.projectChanges()) == 0 {
		return
	}
	if err := e.checkPreset(*d.pending); err != nil {
		d.info(err.Error(), true)
		return
	}
	d.values = *d.pending
	if strings.HasPrefix(d.importScope, "module/") {
		d.platform = d.importTarget
	}
	e.profilePage("review")
	d.info("Preset in draft. Apply saves the project.", false)
}

func (e *studio) presetAction(action string) error {
	d := e.draft
	if d.file == nil || d.mode != "presets" {
		return errors.New("open Presets first")
	}
	if (action == "copy" || action == "paste") && e.win == nil {
		return errors.New("clipboard unavailable")
	}
	switch action {
	case "paste":
		text, err := e.win.ClipboardRead()
		if err != nil {
			return err
		}
		return e.previewPreset([]byte(text))
	case "preview":
		data, err := e.readPreset(e.presetFolder(), d.source)
		if err != nil {
			return err
		}
		return e.previewPreset(data)
	case "export", "copy":
		scope := d.presetScopes()[d.scope].id
		if err := e.checkPreset(d.values); err != nil {
			return err
		}
		data, err := d.encodePreset(scope)
		if err != nil {
			return err
		}
		if action == "copy" {
			if err := e.win.ClipboardWrite(string(data)); err != nil {
				return err
			}
			d.info("Preset JSON copied to the clipboard.", false)
			return nil
		}
		if err := e.writePreset(e.presetFolder(), d.presetName, data); err != nil {
			return err
		}
		d.source, d.presetName = d.presetName, ""
		e.openPresets()
		if !d.failed {
			d.info("Saved "+d.source+".json in your presets folder.", false)
		}
	}
	return nil
}

func (e *studio) paintPresets(p painter, y, left, edge int) {
	d := e.draft
	actionButton := func(id, title string, x, top, width int, active bool) {
		p.button(image.Rect(x, y+top, x+width, y+top+32), action{label: title, primary: active}, button{field: "project/preset/" + id, do: func() {
			if err := e.presetAction(id); err != nil {
				d.info(err.Error(), true)
			}
		}})
	}
	p.text(image.Rect(left, y+60, edge, y+88), "Export one group from the current draft. Identity and personal settings stay private.", theme.Small, theme.Soft, false)
	p.hline(left, edge, y+96, theme.Seam)
	var labels []string
	for _, scope := range d.presetScopes() {
		labels = append(labels, scope.label)
	}
	row := projectChoice("preset-scope", "Export group", "Modules use the selected platform.", labels, d.scope, func(i int) { d.scope = i })
	e.paintProjectControl(p, row, left, edge, y+131)
	row = projectText("preset-name", "Preset name", "Use a new name for each export.", &d.presetName)
	e.paintProjectControl(p, row, left, edge, y+194)
	actionButton("copy", "Copy JSON", edge-254, 229, 116, false)
	actionButton("export", "Export preset", edge-130, 229, 130, true)
	p.hline(left, edge, y+285, theme.Seam)
	if len(d.names) > 0 {
		row = projectChoice("preset-source", "Saved presets", "Choose a file to preview its changes.", d.names, slices.Index(d.names, d.source), func(i int) { d.source = d.names[i] })
		e.paintProjectControl(p, row, left, edge, y+321)
		actionButton("preview", "Preview import", edge-140, 359, 140, false)
	} else {
		p.text(image.Rect(left, y+294, edge, y+348), "No saved presets. Export a group here or paste JSON from another project.", theme.Body, theme.Soft, false)
	}
	actionButton("paste", "Preview clipboard", edge-314, 359, 166, false)
	folder := e.presetFolder()
	if e.userDir == "" {
		folder = "Clipboard only. This host has no user settings directory."
	}
	p.text(image.Rect(left, y+409, edge, y+429), "Presets folder", theme.Caption, theme.Quiet, true)
	p.text(image.Rect(left, y+430, edge, y+460), folder, theme.Small, theme.Soft, false)
}
