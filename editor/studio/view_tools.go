package studio

import (
	"image"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/editor/map2d"
	theme "github.com/trogonengine/ui/style/studio"
)

// The handles and what they do belong to the picture, so their buttons stand
// in the 3D view, next to View, whatever is selected.
func (e *studio) paintViewTools(p painter) {
	r := e.viewRect(p.size)
	if !e.options().Axes3D || !e.canLook() || e.play != nil || e.conflict != nil || r.Dx() < 240 || r.Dy() < 200 {
		return
	}
	const cell, high, more, wide = 32, 26, 18, 6*32 + 18 + 8
	x, y := r.Min.X+16, r.Min.Y+16
	switch {
	case !e.canMenu():
	case x+viewMenuW+8+wide < r.Max.X-axesWidth-14:
		x += viewMenuW + 8
	default:
		y += 32 // below View in a narrow view
	}
	p.box(image.Rect(x-1, y-1, x+wide+1, y+high+1), 5, theme.Rail, theme.Bevel)
	off := !e.tools().DragToMove
	tool := func(icon string, on bool, b button) {
		at := image.Rect(x, y, x+cell, y+high)
		ink := uint32(theme.Soft)
		switch {
		case b.disabled:
			ink = theme.Bevel
		case on:
			p.box(at.Inset(2), 4, theme.Selected, theme.Selected)
			ink = theme.Jade
		case p.over(at):
			p.box(at.Inset(2), 4, theme.Raised, theme.Raised)
			ink = theme.Bright
		}
		b.selected = on
		p.icon(icon, (at.Min.X+at.Max.X)/2, (at.Min.Y+at.Max.Y)/2, 16, ink)
		p.register(at, b)
		x += cell
	}
	about := []string{"Drag the arrows to move along an axis.", "Drag the rings to turn.", "Drag the boxes to change the size."}
	list := e.commandList()
	key := func(id string) string { return findCommand(list, id).key.String() }
	for mode := moveHandles; mode <= scaleHandle; mode++ {
		name, id := handleTools[mode].name, []string{"tool.move", "tool.turn", "tool.scale"}[mode]
		if mode == turnHandles && e.graph != nil {
			id = "tool.turn.graph"
		}
		tool([]string{"move-tool", "rotate-tool", "scale-tool"}[mode], e.handles == mode, button{name: name, shortcut: key(id), disabled: off,
			field: "transform/" + name, tip: name + "\n" + about[mode], do: func() { e.handles = mode }})
	}
	p.vline(x+3, y+5, y+high-5, theme.Bevel)
	x += 8
	name, tip := "World axes", "The handles follow the axes of the world. Click to use the object's own."
	if e.localPivot {
		name, tip = "Local axes", "The handles follow the object's own axes. Click to use those of the world."
	}
	tool("global-local", e.localPivot, button{name: name, shortcut: key("tool.pivot"), disabled: off, field: "transform/pivot", tip: name + "\n" + tip,
		do: func() { e.localPivot = !e.localPivot }})
	name = "Snapping is off"
	if e.options().GridSnap {
		name = "Snapping is on"
	}
	tool("grid-snap", e.options().GridSnap, button{name: name, disabled: e.apply == nil, field: "transform/snap", tip: name + "\nObjects move in steps. Hold Ctrl during a drag for the opposite.",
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
	tool("ruler", e.ruler.on, button{name: "Ruler", shortcut: key("tool.ruler"), field: "transform/ruler", tip: "Ruler\nClick two points to measure between them.", do: e.toggleRuler})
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
