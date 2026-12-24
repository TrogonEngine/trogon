package studio

import (
	"image"

	theme "github.com/trogonengine/ui/style/studio"
)

// paintFileButtons draws the icons beside the name of the open file, from x1
// to the left, and returns what is left for the name.
func (e *studio) paintFileButtons(p painter, x1 int) int {
	if e.play != nil || e.design.live != nil || e.program != nil {
		return x1
	}
	const side, mid = 32, topH / 2
	for _, it := range []struct {
		icon string
		b    button
	}{
		{"more-options", button{name: "Studio menu", field: "menu", do: e.openMainMenu}},
		{"settings", button{name: "Project settings", shortcut: "Ctrl+.", field: "project", do: e.openProjectPanel}},
		{"assets", button{name: "Open scene", shortcut: "Ctrl+O", field: "files", do: e.openFiles}},
	} {
		r := image.Rect(x1-side, mid-16, x1, mid+16)
		tint := uint32(theme.Soft)
		if p.over(r) {
			p.box(r, 6, theme.Raised, theme.Bevel)
			tint = theme.Bright
		}
		p.icon(it.icon, x1-side/2, mid, 18, tint)
		p.register(r, it.b)
		x1 = r.Min.X
	}
	return x1 - 8
}

// helpHints lead the hints of every view: from there one finds the rest.
func (e *studio) helpHints() [][2]string {
	if !e.keysFree(false) {
		return nil
	}
	return [][2]string{{"?", "Shortcuts"}}
}

// paintShortcutsLink leads from the function keys in Studio settings to the
// list with every key.
func (e *studio) paintShortcutsLink(p painter, title string, r image.Rectangle) {
	if e.draft != nil || title != "Shortcuts" {
		return
	}
	p.button(r, action{icon: "button", label: "All shortcuts"}, button{field: "settings/all-shortcuts", do: func() {
		e.togglePanel()
		if !e.panelOpen {
			e.openShortcuts()
		}
	}})
}
