package studio

import (
	"image"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The handles and what they do belong to the picture, so their buttons stand
// in the 3D view, next to View, whatever is selected.
func (e *studio) paintViewTools(p painter) {
	r := e.viewRect(p.size)
	if !e.options().Axes3D || !e.canLook() || e.play != nil || e.conflict != nil || r.Dx() < 240 || r.Dy() < 200 {
		return
	}
	// Give the three transform tools names before making room for their
	// icons and shortcuts. Neither the view cube nor the frame stats move.
	const cell, high, more = 32, ctlH, 24
	const fixed = 3*cell + more + 8 // pivot, snap, step menu, ruler and divider
	x, y := r.Min.X+16, r.Min.Y+16
	right := r.Max.X - axesWidth - 14
	if e.canMenu() {
		x += viewMenuW + 8
	}
	if right-x < fixed+3*cell {
		x, y = r.Min.X+8, r.Min.Y+16+ctlH+8
		if right-x < fixed+3*cell || e.stats.on {
			y = r.Min.Y + 132
		}
	}
	list := e.commandList()
	key := func(id string) string { return findCommand(list, id).key.String() }
	keys := [...]string{key("tool.move"), key("tool.turn"), key("tool.scale")}
	if e.graph != nil {
		keys[turnHandles] = key("tool.turn.graph")
	}
	space := right - x - fixed
	// Use one width for all three tools so selection never shifts them.
	const textOnly, withIcon, withKey = 58, 82, 106
	width, pivot := cell, cell
	switch {
	case space >= 3*withIcon:
		width = withIcon
		if space >= 3*withKey && e.options().ButtonKeys && !slices.ContainsFunc(keys[:], func(k string) bool {
			return len(e.keyText(k)) != 1
		}) {
			width = withKey
		}
	case space >= 3*textOnly:
		width = textOnly
	}
	if space >= 3*width+48 {
		pivot += 48
	}
	wide := fixed + 3*width + pivot - cell
	p.box(image.Rect(x-1, y-1, x+wide+1, y+high+1), 6, theme.Rail, theme.Bevel)
	off := !e.tools().DragToMove
	tool := func(w int, icon, label, shortcut string, on bool, b button) {
		x = p.viewTool(x, y, w, icon, label, shortcut, on, b)
	}
	about := []string{"Drag the arrows to move along an axis.", "Drag the rings to turn.", "Drag the boxes to change the size."}
	for mode := moveHandles; mode <= scaleHandle; mode++ {
		name := handleTools[mode].name
		icon, label, shortcut := "", "", ""
		if width != textOnly {
			icon = [...]string{"move-tool", "rotate-tool", "scale-tool"}[mode]
		}
		if width != cell {
			label = name
		}
		if width == withKey {
			shortcut = e.keyText(keys[mode])
		}
		tool(width, icon, label, shortcut, e.handles == mode, button{name: name, shortcut: keys[mode], disabled: off,
			field: "transform/" + name, tip: name + "\n" + about[mode], do: func() { e.handles = mode }})
	}
	p.vline(x+3, y+5, y+high-5, theme.Bevel)
	x += 8
	name, tip := "World axes", "The handles follow the axes of the world. Click to use the object's own."
	if e.localPivot {
		name, tip = "Local axes", "The handles follow the object's own axes. Click to use those of the world."
	}
	axes := ""
	if pivot > cell {
		axes = "World"
		if e.localPivot {
			axes = "Local"
		}
	}
	tool(pivot, "global-local", axes, "", e.localPivot, button{name: name, shortcut: key("tool.pivot"), disabled: off, field: "transform/pivot", tip: name + "\n" + tip,
		do: func() { e.localPivot = !e.localPivot }})
	name = "Snapping is off"
	if e.options().GridSnap {
		name = "Snapping is on"
	}
	tool(cell, "grid-snap", "", "", e.options().GridSnap, button{name: name, disabled: e.apply == nil, field: "transform/snap", tip: name + "\nObjects move in steps. Hold Ctrl during a drag for the opposite.",
		do: func() {
			s := e.personal()
			s.GridSnap = !e.options().GridSnap
			e.change(s)
		}})
	at := image.Rect(x, y, x+more, y+high)
	ink := uint32(theme.Quiet)
	if p.over(at) {
		ink = theme.Bright
	}
	p.icon("chevron-down", (at.Min.X+at.Max.X)/2, y+high/2, 11, ink)
	p.register(at, button{name: "Snapping steps", disabled: e.apply == nil, field: "transform/snap/menu", tip: "Snapping steps\nChoose how far a move or a turn goes at once.", do: func() { e.snapMenu(image.Pt(at.Min.X, at.Max.Y+4)) }})
	x += more
	tool(cell, "ruler", "", "", e.ruler.on, button{name: "Ruler", shortcut: key("tool.ruler"), field: "transform/ruler", tip: "Ruler\nClick two points to measure between them.", do: e.toggleRuler})
}

func (p painter) viewTool(x, y, w int, icon, label, shortcut string, on bool, b button) int {
	const high = ctlH
	at := image.Rect(x, y, x+w, y+high)
	ink := uint32(theme.Soft)
	switch {
	case b.disabled:
		ink = theme.Quiet
	case on:
		p.box(at.Inset(2), 4, theme.Selected, theme.Selected)
		ink = theme.Jade
	case p.over(at):
		p.box(at.Inset(2), 4, theme.Raised, theme.Raised)
		ink = theme.Bright
	}
	b.selected = on
	mid := y + high/2
	text := at
	if shortcut != "" {
		text.Max.X = p.keycap(at.Max.X-6, mid, shortcut, ink, theme.Bevel)
	}
	if icon != "" {
		cx := (at.Min.X + at.Max.X) / 2
		if label != "" {
			text.Min.X += 20
			cx = (text.Min.X+text.Max.X-p.width(label, theme.Small, on))/2 - 12
		}
		p.icon(icon, cx, mid, 16, ink)
	}
	p.put(text, label, theme.Small, ink, on, alignMid)
	p.register(at, b)
	return x + w
}

// The map uses the same framing, camera and preference changes as the
// keyboard and the wheel. Keep the controls out of Play and recordings.
func (e *studio) paintMapTools(p painter) {
	r := e.viewRect(p.size)
	if !e.canLook() || e.bareView() || e.play != nil || e.conflict != nil || e.recording != nil || e.componentFields || r.Dy() < 160 || r.Dx() < 200 {
		return
	}
	// A reduced rendering can have a large logical layout but only a
	// thumbnail's worth of real pixels. Leave that map unobstructed.
	if out := p.px(r); out.Dy() < 160 || out.Dx() < 200 {
		return
	}
	x, y := r.Min.X+16, r.Min.Y+16
	wide := r.Dx() >= 300
	fit, grid := 32, 32
	fitLabel, gridLabel := "", ""
	if wide {
		fit, grid = 82, 78
		fitLabel, gridLabel = "Fit", "Grid"
	}
	const cell = 32
	w := fit + 2*cell
	if e.apply != nil {
		w += grid + 8
	}
	p.box(image.Rect(x-1, y-1, x+w+1, y+ctlH+1), 6, theme.Rail, theme.Bevel)
	x = p.viewTool(x, y, cell, "minus", "", "", false, button{name: "Zoom out", field: "map/zoom-out", do: func() { e.zoom(false) }})
	x = p.viewTool(x, y, fit, "selection", fitLabel, "", false, button{name: "Frame everything", tip: "Frame everything", shortcut: e.commandKey("view.all"), field: "map/frame", do: e.frameAll})
	x = p.viewTool(x, y, cell, "add", "", "", false, button{name: "Zoom in", field: "map/zoom-in", do: func() { e.zoom(true) }})
	if e.apply != nil {
		p.vline(x+3, y+5, y+ctlH-5, theme.Bevel)
		p.viewTool(x+8, y, grid, "grid", gridLabel, "", e.options().Grid2D, button{name: "2D grid", role: "switch", field: "map/grid", tip: "Show metre lines behind the map.", do: func() {
			s := e.personal()
			s.Grid2D = !e.options().Grid2D
			e.change(s)
		}})
	}
}

// badge is the picture that stands in the 3D view for an object that a game
// does not draw: a light, a camera or an empty. It is never part of the game.
func (n *node) badge() string {
	if n.walker && n.kind == authored && n.key == "" && n.mesh.Mesh == (uuid.UUID{}) {
		return "person"
	}
	if n.kind != authored || n.key != "" || n.mesh.Mesh != (uuid.UUID{}) || n.mesh.Color != (mgl32.Vec4{}) || n.land != nil || n.piece != nil || n.tint != 0 || n.role != map2d.Marker {
		return ""
	}
	switch {
	case n.camera:
		return "camera"
	case n.sun != nil || n.light != nil:
		return "light"
	case n.holds:
		return "" // its parts are drawn
	}
	return "transform-gizmo"
}

const badgeSize = 26

type badgeSpot struct {
	index int
	at    image.Point
	depth float32
}

// badges lists the badges in sight, the nearest first.
func (e *studio) badges(size image.Point) []badgeSpot {
	vp := e.viewRect(size)
	if e.flat || !e.options().Axes3D || vp.Empty() {
		return nil
	}
	angle, _ := e.view.optics()
	g := gizmoFrame{eye: e.view.eye(), inverse: e.view.rotation().Conjugate(), viewport: vp, focal: float32(vp.Dy()) / (2 * float32(math.Tan(float64(angle)/2)))}
	forward, near := e.view.forward(), e.view.clip()
	var spots []badgeSpot
	for i := range e.nodes {
		n := &e.nodes[i]
		if n.hidden || n.badge() == "" {
			continue
		}
		depth := n.pose.Position.Sub(g.eye).Dot(forward)
		if depth <= near {
			continue
		}
		if at := g.project(n.pose.Position); at.In(vp.Inset(badgeSize / 2)) {
			spots = append(spots, badgeSpot{i, at, depth})
		}
	}
	slices.SortStableFunc(spots, func(a, b badgeSpot) int {
		switch {
		case a.depth < b.depth:
			return -1
		case a.depth > b.depth:
			return 1
		}
		return 0
	})
	return spots
}

// badgeAt is the object whose badge is at pt, or -1.
func (e *studio) badgeAt(pt, size image.Point) int {
	for _, b := range e.badges(size) {
		if d := pt.Sub(b.at); !e.nodes[b.index].locked && d.X*d.X+d.Y*d.Y <= badgeSize*badgeSize/4 {
			return b.index
		}
	}
	return -1
}

func (e *studio) paintBadges(p painter) {
	for _, b := range slices.Backward(e.badges(p.size)) {
		n := &e.nodes[b.index]
		r := image.Rectangle{Min: b.at, Max: b.at}.Inset(-badgeSize / 2)
		fill, edge, ink := uint32(theme.Rail), uint32(theme.Bevel), uint32(theme.Soft)
		switch {
		case !e.options().Highlight || e.play != nil:
		case !e.none() && b.index == e.selected:
			fill, edge, ink = theme.Jade, theme.Bright, theme.Coal
		case e.marked(n.id):
			fill, edge, ink = theme.Selected, theme.Jade, theme.Jade
		}
		if n.locked {
			ink = theme.Quiet
		}
		p.box(r, badgeSize/2, fill, edge)
		p.icon(n.badge(), b.at.X, b.at.Y, 15, ink)
	}
}

// paintFlatBadges marks the lights, cameras and empties of the 2D view.
func (e *studio) paintFlatBadges(p painter) {
	vp := e.viewRect(p.size)
	s := e.flatScene(vp)
	for i := range e.nodes {
		n := &e.nodes[i]
		if n.hidden || n.role != map2d.Marker || n.dynamic || n.badge() == "" {
			continue
		}
		r := s.Camera.Pixels(s.Sprites[i].Rect)
		if size := min(22, r.Dx()-6, r.Dy()-6); size >= 10 && r.In(vp) {
			at := r.Min.Add(r.Size().Div(2))
			p.icon(n.badge(), at.X, at.Y, size, theme.Bright)
		}
	}
}

// moreMenu holds what the inspector offers beside the components.
func (e *studio) moreMenu(at image.Point) {
	var items []popupItem
	if e.logicAvailable() {
		items = append(items, popupItem{action{icon: "git-branch", label: "Gameplay graph"}, e.openLogic})
	}
	if e.canOpenFields() {
		c := findCommand(e.commandList(), "edit.fields")
		items = append(items, popupItem{action{icon: "panel", label: "Asset sources and prop brush", key: c.key.String()}, func() { e.runCommand(c) }})
	}
	e.showMenu("More", at, items)
}

func (e *studio) openLogic() {
	e.logic = logicPanel{id: e.current().id, doc: e.scene.Document}
}
