package studio

import "github.com/trogonengine/trogon/authoring/editor/workspace/project"

func (e *studio) sdkSettings() {
	s := &sheet{name: "sdk", title: "Project engine", note: "Updates go.work. Rebuild the game to apply."}
	apply := func(dir string, copy bool) {
		if err := project.SelectSDK(e.root, dir, copy); err != nil {
			e.fail(err)
			return
		}
		e.closeSheet()
		e.status = "Project engine selected"
	}
	s.rows = func(string) []sheetRow {
		pick := func(copy bool) {
			e.pickFolder("Select engine checkout", e.root, e.sdkSettings, func(name string) { apply(name, copy) })
		}
		return []sheetRow{
			{label: "Use the version pinned in go.mod", do: func() { apply("", false) }},
			{label: "Use a local checkout", do: func() { pick(false) }},
			{label: "Embed an editable copy in engine-sdk", do: func() { pick(true) }},
		}
	}
	e.showSheet(s)
}
