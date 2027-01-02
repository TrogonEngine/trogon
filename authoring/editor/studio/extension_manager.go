package studio

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/studioext"
)

// Editing the list is local to the panel. Only a successful build changes
// the available installations, and only an explicit handoff changes Studio.
type extensionManager struct {
	e    *studio
	next []studioext.Source
}

func (e *studio) manageExtensions() {
	if err := e.canManageExtensions(); err != nil {
		e.fail(err)
		return
	}
	d := &extensionManager{e: e, next: slices.Clone(e.extensions.Sources)}
	d.show()
}

func (d *extensionManager) show() {
	e := d.e
	s := &sheet{name: "go-extensions", title: "Go extensions", width: 760, note: "Choose plugins for the next build. The current window stays unchanged."}
	if e.extensionReload != nil {
		d.watching()
		return
	}
	rows := []sheetRow{
		{label: "Add local plugin", note: "Choose a folder with go.mod", do: func() { d.local(-1) }},
		{label: "Add GitHub plugin", note: "Pin an exact version", do: func() { d.pin(-1) }},
		{label: "Installed builds", note: "Switch or roll back", do: d.history},
	}
	changed := !slices.Equal(d.next, e.extensions.Sources)
	if !changed && slices.ContainsFunc(d.next, func(s studioext.Source) bool { return s.Dir != "" }) {
		rows = append(rows, sheetRow{label: "Reload on next change", note: "Local plugin files", do: d.confirmWatch})
	}
	if changed {
		rows = append(rows, sheetRow{label: "Reset to running build", do: func() {
			d.next = slices.Clone(e.extensions.Sources)
			d.show()
		}})
	}
	if changed || len(d.next) > 0 {
		label := "Review and build"
		if !changed {
			label = "Rebuild Studio"
		}
		rows = append(rows, sheetRow{label: label, note: pluginCount(d.next), do: d.review})
	}
	if len(d.next) > 0 {
		rows = append(rows, sheetRow{label: "Plugins for next build", heading: true})
	}
	for i, src := range d.next {
		note := src.Version
		if src.Dir != "" {
			note = "Local"
		}
		if slices.Contains(e.extensions.Sources, src) {
			note += " · Linked"
		}
		rows = append(rows, sheetRow{label: src.Module, raw: true, note: note, do: func() { d.edit(i) }})
	}
	if len(e.extensions.Sources) > 0 {
		rows = append(rows, sheetRow{heading: true, label: "Enable or disable linked plugins in Project settings → Plugins."})
	}
	s.rows = func(string) []sheetRow { return rows }
	e.showSheet(s)
}

func pluginCount(sources []studioext.Source) string {
	switch len(sources) {
	case 0:
		return "No plugins"
	case 1:
		return "1 plugin"
	}
	return fmt.Sprintf("%d plugins", len(sources))
}

func (d *extensionManager) set(i int, src studioext.Source) error {
	next := slices.Clone(d.next)
	if i < 0 {
		next = append(next, src)
	} else {
		if next[i].Module != src.Module {
			return fmt.Errorf("choose a source for %s", next[i].Module)
		}
		next[i] = src
	}
	if err := studioext.Check(next); err != nil {
		return err
	}
	d.next = next
	d.show()
	return nil
}

func (d *extensionManager) local(i int) {
	root := d.e.root
	if i >= 0 && d.next[i].Dir != "" {
		root = d.next[i].Dir
	}
	dir, err := filepath.Abs(root)
	if err != nil {
		d.e.sheet.problem = sentence(err)
		return
	}
	d.e.pickFolder("Local Go plugin", dir, d.show, func(dir string) {
		src, err := studioext.Local(dir)
		if err == nil {
			err = d.set(i, src)
		}
		if err != nil {
			d.e.sheet.problem = sentence(err)
		}
	})
}

func (d *extensionManager) pin(i int) {
	s := &sheet{name: "go-extension-pin", title: "Pin a GitHub plugin", ask: "Module and version", done: "Use version", back: d.show, dismiss: d.show, note: "Enter the full path and version, such as github.com/team/tool@v1.2.3."}
	if i >= 0 {
		src := d.next[i]
		s.text = src.Module + "@" + src.Version
	}
	s.enter = func(text string) error {
		src, err := studioext.Pinned(strings.TrimSpace(text))
		if err != nil {
			return err
		}
		return d.set(i, src)
	}
	d.e.showSheet(s)
}

func (d *extensionManager) edit(i int) {
	src := d.next[i]
	s := &sheet{name: "go-extension", title: "Edit plugin", width: 760, back: d.show, dismiss: d.show}
	rows := sourceRows([]studioext.Source{src})
	if strings.HasPrefix(src.Module, "github.com/") {
		rows = append(rows, sheetRow{label: "Change pinned version", do: func() { d.pin(i) }})
	}
	rows = append(rows,
		sheetRow{label: "Choose local copy", do: func() { d.local(i) }},
		sheetRow{label: "Remove from next build", do: func() {
			d.next = slices.Delete(d.next, i, i+1)
			d.show()
		}},
		sheetRow{label: "Back to plugins", do: d.show})
	s.rows = func(string) []sheetRow { return rows }
	d.e.showSheet(s)
}

func sourceRows(sources []studioext.Source) []sheetRow {
	if len(sources) == 0 {
		return []sheetRow{{heading: true, label: "This build contains no optional plugins."}}
	}
	var rows []sheetRow
	for _, src := range sources {
		rows = append(rows, sheetRow{heading: true, raw: true, label: src.Module, note: src.Version})
		if src.Dir != "" {
			rows = append(rows, sheetRow{heading: true, raw: true, label: src.Dir})
		}
	}
	return rows
}

func (d *extensionManager) history() {
	list, err := studioext.Installed(d.e.extensions.Cache)
	s := &sheet{name: "extension-builds", title: "Installed builds", width: 760, back: d.show, dismiss: d.show, note: "Choose a local Studio build to review its plugins."}
	if err != nil {
		s.problem = sentence(err)
	}
	var rows []sheetRow
	for _, b := range list {
		rows = append(rows, sheetRow{label: b.Built.Local().Format("02 Jan 2006 · 15:04:05") + " · " + b.ID[:10], note: pluginCount(b.Sources), do: func() { d.ready(b, d.history) }})
	}
	if len(list) == 0 {
		rows = append(rows, sheetRow{heading: true, label: "No Studio builds have been installed here yet."})
	}
	rows = append(rows, sheetRow{label: "Back to plugins", do: d.show})
	s.rows = func(string) []sheetRow { return rows }
	d.e.showSheet(s)
}

func (d *extensionManager) ready(b studioext.Installation, back func()) {
	e := d.e
	s := &sheet{name: "extension-ready", title: "Studio build · " + b.ID[:10], width: 760, back: back, dismiss: back, note: "Reopening saves your work and runs these plugins with Studio’s access."}
	rows := sourceRows(b.Sources)
	rows = append(rows, sheetRow{label: "Use this plugin list", note: "Edit before rebuilding", do: func() {
		d.next = slices.Clone(b.Sources)
		d.show()
	}}, sheetRow{label: "Show build folder", do: func() {
		if err := e.openFolder(filepath.Join(e.extensions.Cache, b.ID)); err != nil {
			s.problem = sentence(err)
		}
	}}, sheetRow{label: "Delete saved build", do: func() {
		d.confirmRemoval(b, func() { d.ready(b, back) })
	}}, sheetRow{label: "Back", key: "Esc", do: back})
	s.rows = func(string) []sheetRow { return rows }
	s.foot = []popupItem{
		{action{label: "Save and reopen", primary: true}, func() {
			e.closeSheet()
			if err := e.switchExtensions(b); err != nil {
				if e.canSheet() {
					s.problem = sentence(err)
					e.showSheet(s)
				} else {
					e.fail(err)
				}
			}
		}},
		{action{label: "Stay here"}, back},
	}
	e.showSheet(s)
}

func (d *extensionManager) review() {
	s := &sheet{name: "extension-review", title: "Build Studio with Go plugins", width: 760, back: d.show, dismiss: d.show, note: "Build only sources you trust. Go may download modules and their dependencies."}
	rows := sourceRows(d.next)
	rows = append(rows, sheetRow{label: "Back to plugins", key: "Esc", do: d.show})
	s.rows = func(string) []sheetRow { return rows }
	s.foot = []popupItem{
		{action{label: "Build Studio", primary: true}, func() { d.startBuild(studioext.Install) }},
		{action{label: "Cancel"}, d.show},
	}
	d.e.showSheet(s)
}

func (d *extensionManager) confirmRemoval(b studioext.Installation, back func()) {
	s := &sheet{name: "extension-remove", title: "Delete Studio build " + b.ID[:10] + "?", width: 760, back: back, dismiss: back, note: "This permanently removes the saved executable. Source folders stay on disk."}
	rows := sourceRows(b.Sources)
	s.rows = func(string) []sheetRow { return rows }
	s.foot = []popupItem{
		{action{label: "Keep build", primary: true}, back},
		{action{label: "Delete build"}, func() {
			if err := b.Remove(d.e.extensions.Cache); err != nil {
				s.problem = sentence(err)
				return
			}
			d.history()
		}},
	}
	d.e.showSheet(s)
}
