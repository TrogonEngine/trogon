package studio

import "github.com/trogonengine/trogon/foundation/core/contracts/platform"

// Art documents are separate from scene history. Keep their shortcuts,
// footer and save prompt local to the sheet, including the window close icon.
func (e *studio) artSheet(s *sheet, changed func() bool, save func(), restore func(bool)) {
	s.foot = []popupItem{
		{action{label: "Save", primary: true, key: "Ctrl+S"}, save},
		{action{label: "Redo"}, func() { restore(true) }},
		{action{label: "Undo"}, func() { restore(false) }},
	}
	key := s.key
	s.key = func(k platform.Key, ctrl bool) bool {
		if ctrl {
			switch k {
			case platform.KeyS:
				save()
			case platform.KeyY:
				restore(true)
			case platform.KeyZ:
				restore(e.access.shift)
			default:
				return false
			}
			return true
		}
		return key != nil && key(k, false)
	}
	s.back = func() {
		if !changed() {
			e.closeSheet()
			return
		}
		back := func() { e.showSheet(s) }
		q := &sheet{name: s.name + "-leave", title: "Save changes before closing?", back: back, dismiss: back}
		q.rows = func(string) []sheetRow {
			return []sheetRow{
				{label: "Save and close", do: func() { back(); save() }},
				{label: "Keep editing", do: back},
				{label: "Discard changes", do: e.closeSheet},
			}
		}
		e.showSheet(q)
	}
	s.dismiss = s.back
	e.showSheet(s)
}
