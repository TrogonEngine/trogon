package studio

import (
	"image"

	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// paintFileButtons draws the icons beside the name of the open file, from x1
// to the left, and returns what is left for the name.
func (e *studio) paintFileButtons(p painter, x1 int) int {
	if e.play != nil || e.design.live != nil || e.program != nil {
		return x1
	}
	const side, mid = 32, topH / 2
	// Search yields to the file name on compact layouts.
	if x1 >= 306 {
		w := side
		key := e.keyLabel(findCommand(commandTable, "help.commands"))
		label := "Commands"
		wide := x1 >= 450
		if wide {
			w = p.width(label, theme.Small, false) + 44
			if key != "" && e.options().ButtonKeys {
				w += p.width(key, theme.Caption, false) + 20
			}
			w = min(w, x1-286)
		}
		r := image.Rect(x1-w, mid-16, x1, mid+16)
		if wide {
			p.well(r, p.over(r))
			end := r.Max.X - 8
			if key != "" && e.options().ButtonKeys && end-r.Min.X > p.width(label, theme.Small, false)+p.width(key, theme.Caption, false)+48 {
				end = p.keycap(end, mid, key, theme.Soft, theme.Bevel) - 6
			}
			p.text(image.Rect(r.Min.X+30, r.Min.Y, end, r.Max.Y), label, theme.Small, theme.Soft, false)
		} else if p.over(r) {
			p.box(r, 6, theme.Raised, theme.Bevel)
		}
		p.icon("search", r.Min.X+16, mid, 16, theme.Soft)
		p.register(r, button{name: "Find a command", shortcut: key, field: "commands/open", do: e.openCommands})
		x1 = r.Min.X - 6
	}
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

// paintViewTabs leaves room for the commands on the right. Give the longer
// view names more of the strip and keep every name visible on small screens.
func (e *studio) paintViewTabs(p painter, right int, compact bool) image.Rectangle {
	widths := [...]int{74, 74, 114, 124}
	size := theme.Body
	if compact {
		size = theme.Small
		widths = [...]int{40, 40, 80, 96}
	}
	const gap = 4
	w := gap * (len(views) - 1)
	for _, width := range widths {
		w += width
	}
	x := min((p.size.X-w)/2, right-w)
	group := image.Rect(x, (topH-ctlH)/2, x+w, (topH+ctlH)/2)
	p.box(group.Inset(-3), 8, theme.Coal, theme.Bevel)
	for i, v := range views {
		r := image.Rect(x, group.Min.Y, x+widths[i], group.Max.Y)
		x = r.Max.X + gap
		on := e.viewIndex() == i
		fg := uint32(theme.Soft)
		switch {
		case on:
			p.box(r, 5, theme.Selected, theme.Selected)
			fg = theme.Jade
		case p.over(r):
			p.box(r, 5, theme.Steel, theme.Steel)
			fg = theme.Bright
		}
		label := v.name
		if v.toggle == keyCanvas {
			label = "UI Design"
		}
		text := r
		if !compact {
			text.Min.X += 24
			p.icon(v.icon, (text.Min.X+text.Max.X-p.width(label, theme.Body, on))/2-16, topH/2, 16, fg)
		}
		p.put(text, label, size, fg, on, alignMid)
		p.register(r, button{name: v.name + " view", role: "tab", shortcut: v.key, selected: on, field: "view/" + v.name, do: func() { e.show(i) }})
	}
	return group
}
