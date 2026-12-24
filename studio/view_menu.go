package studio

import "image"

const viewMenuW = 78

// viewCorner is where the menus of the View button open.
func (e *studio) viewCorner() image.Point {
	r := e.viewRect(e.size)
	return image.Pt(r.Min.X+16, r.Min.Y+46)
}

// paintViewMenu draws the View button in the corner of the 3D view. What it
// opens is about the picture, so it lives there and not in the status bar.
func (e *studio) paintViewMenu(p painter) {
	r := e.viewRect(p.size)
	if !e.options().Axes3D || !e.canLook() || !e.canMenu() || r.Dx() < 240 {
		return
	}
	at := image.Rect(r.Min.X+16, r.Min.Y+16, r.Min.X+16+viewMenuW, r.Min.Y+42)
	p.button(at, action{icon: "eye", label: "View"}, button{name: "View menu", field: "view/menu", do: e.openViewMenu})
}

func (e *studio) openViewMenu() {
	list := e.commandList()
	at := e.viewCorner()
	var items []popupItem
	for _, it := range [][2]string{
		{"view.camera", "camera"}, {"view.effects", "light"}, {"view.passes", "meter"}, {"view.colliders", "selection"}, {"view.stats", "meter"},
		{"view.all", "selection"}, {"view.frame", "selection"}, {"view.ortho", "cube"}, {"view.saved", "panel"}, {"view.flat", "tile"}, {"view.playicons", "eye"},
	} {
		c := findCommand(list, it[0])
		if !e.applies(c) {
			continue
		}
		// The menu paints a shipped key as the one the user chose for it.
		items = append(items, popupItem{action{icon: it[1], label: c.label, key: c.key.String(), off: e.whyOff(c) != nil}, func() { e.runCommand(c) }})
	}
	e.showMenu("View", at, items)
}
