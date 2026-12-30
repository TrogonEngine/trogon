package studio

import "image"

const viewMenuW = 78

// viewCorner is where the menus of the View button open.
func (e *studio) viewCorner() image.Point {
	r := e.viewRect(e.size)
	return image.Pt(r.Min.X+16, r.Min.Y+16+ctlH+4)
}

// paintViewMenu draws the View button in the corner of the 3D view. What it
// opens is about the picture, so it lives there and not in the status bar.
func (e *studio) paintViewMenu(p painter) {
	r := e.viewRect(p.size)
	if !e.options().Axes3D || !e.canLook() || !e.canMenu() || r.Dx() < 240 {
		return
	}
	at := image.Rect(r.Min.X+16, r.Min.Y+16, r.Min.X+16+viewMenuW, r.Min.Y+16+ctlH)
	p.button(at, action{icon: "eye", label: "View"}, button{name: "View menu", field: "view/menu", do: e.openViewMenu})
}

// openViewMenu says what is on with a tick, and keeps what belongs together
// in groups: what shows, where from, how much of it, and the tools for it.
func (e *studio) openViewMenu() {
	list := e.commandList()
	var items []popupItem
	add := func(id, icon, label string, on, rule bool) {
		c := findCommand(list, id)
		if c == nil || !e.applies(c) {
			return
		}
		// The menu paints a shipped key as the one the user chose for it.
		items = append(items, popupItem{action{icon: icon, label: label, key: c.key.String(), off: e.whyOff(c) != nil, mark: on, rule: rule}, func() { e.runCommand(c) }})
	}
	grid := e.options().Grid3D
	items = append(items, popupItem{action{icon: "grid", label: "Grid", mark: grid, off: e.apply == nil}, func() {
		s := e.personal()
		s.Grid3D = !grid
		e.change(s)
	}})
	add("view.colliders", "selection", "Colliders", e.colliders.on, false)
	add("view.navigation", "ruler", "Navigation mesh", e.ruler.probe != nil, false)
	add("view.profiler", "meter", "Performance profiler", false, false)
	add("view.stats", "meter", "Frame time", e.stats.on, false)
	for i, id := range []string{"view.shade.lit", "view.shade.plain", "view.shade.lines"} {
		add(id, []string{"shaded-lit", "light", "grid"}[i], shadeNames[i], e.view.shade == shading(i), i == 0)
	}
	add("view.ortho", "cube", "Perspective", !e.view.ortho, true)
	add("view.frame", "selection", "Frame the selection", false, false)
	add("view.all", "selection", "Frame everything", false, false)
	add("view.saved", "panel", "Saved views", false, false)
	add("tool.ruler", "ruler", "Ruler", e.ruler.on, true)
	add("view.alone", "eye", "Only the selection", len(e.alone) > 0, false)
	add("view.four", "tile", "Four views", e.quarters.on, false)
	add("view.bare", "panel", "Hide the panels", e.show3D.bare, false)
	add("view.playicons", "eye", "Icons and tools in Play", !e.view.hidePlayIcons, false)
	add("view.camera", "camera", "Camera", false, true)
	add("view.effects", "light", "Effects", false, false)
	add("view.picture", "import-asset", "Save a picture", false, false)
	add("view.passes", "meter", "GPU passes", false, false)
	e.showMenu("View", e.viewCorner(), items)
}
