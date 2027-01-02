package studio

import (
	"image"
	"math"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// A lookDrag turns or slides the view while a mouse button other than the
// left one is held. It never edits the scene. A right press that ends where
// it started opens the menu instead.
type lookDrag struct {
	button      platform.Key
	pan, moved  bool
	start, last image.Point
	fly         flight
}

// canLook reports whether a scene view is in front, with nothing over it.
func (e *studio) canLook() bool {
	return !e.panelOpen && e.sheet == nil && !e.design.on && !e.char.on && e.game.host == nil && e.closing == nil && !e.quitApproved &&
		e.previewDoc == nil && e.surfaceEditor == nil && !e.frameReport.open &&
		e.char.draft == nil && e.compare.run == nil && !e.logicCanvas()
}

// beginLook takes a press of the right or the middle button.
func (e *studio) beginLook(pt, size image.Point, code platform.Key) {
	if e.look != nil || e.drag != nil || !e.canLook() {
		return
	}
	e.closeMenu()
	e.pendingPick = nil
	if !pt.In(e.viewRect(size)) {
		if code == platform.MouseRight {
			e.rowMenu(pt)
		}
		return
	}
	e.leaveControls()
	e.look = &lookDrag{button: code, pan: e.flat || code == platform.MouseMiddle || e.access.shift, start: pt, last: pt}
}

// lookTo follows the pointer.
func (e *studio) lookTo(pt, size image.Point) {
	d := e.look
	if !e.canLook() {
		e.look = nil
		return
	}
	if far := pt.Sub(d.start); !d.moved && far.X*far.X+far.Y*far.Y < 4*4 {
		return
	}
	d.moved = true
	by := pt.Sub(d.last)
	d.last = pt
	if by == (image.Point{}) {
		return
	}
	if d.pan {
		e.view.slide(by, e.viewRect(size), e.flat)
	} else {
		opts := e.tools()
		k := .008 * float32(opts.OrbitPercent) / 100
		if opts.ReverseOrbit {
			k = -k
		}
		turn := e.view.turn
		if d.fly.on || e.walking() {
			turn = e.view.turnHead
		}
		dx, dy := -float32(by.X)*k, float32(by.Y)*k
		if at, ok := e.orbitPivot(size); ok && !d.fly.on && !e.walking() {
			e.view.around(at, func() { turn(dx, dy) })
		} else {
			turn(dx, dy)
		}
	}
	e.redraw()
}

// endLook takes the release of button code. pixel is where that was in the
// framebuffer, for the ID pass.
func (e *studio) endLook(pt, size, pixel image.Point, code platform.Key) {
	d := e.look
	if d == nil || d.button != code {
		return
	}
	e.endFlight()
	if d.moved || code != platform.MouseRight || !e.canLook() || !e.canMenu() {
		return
	}
	switch {
	case e.flat:
		e.openMenu(e.pickFlat(e.viewRect(size), pt), pt)
	case e.win != nil:
		if i := e.badgeAt(pt, size); i >= 0 {
			e.openMenu(i, pt)
			return
		}
		if e.queuePick(pixel, pt, size, false); e.pendingPick != nil {
			e.pendingPick.menu = true
		}
	default:
		e.openMenu(e.view.pick(e.nodes, e.viewRect(size), pt), pt)
	}
}

// rowMenu opens the menu of the hierarchy row at pt.
func (e *studio) rowMenu(pt image.Point) {
	if e.assetMenuAt(pt) || e.menuOnTab(pt) {
		return
	}
	if !e.canMenu() || e.componentFields {
		return
	}
	for _, b := range e.buttons {
		if pt.In(b.bounds) && b.role == "listitem" && b.field == "" && b.index < len(e.nodes) {
			e.openMenu(b.index, pt)
			return
		}
	}
}

// The camera turns no farther than straight down and straight up.
const steepest = math.Pi / 2

// turn orbits the view by angles in radians.
func (v *viewport) turn(yaw, pitch float32) {
	if v.pitch == 0 {
		v.pitch = defaultPitch
	}
	v.yaw += yaw
	v.pitch = max(-steepest, min(steepest, v.pitch+pitch))
	if v.pitch == 0 {
		v.pitch = 1e-4 // 0 stands for the default
	}
}

// slide moves the view so that what lies at the focus stays under a pointer
// that moved by points.
func (v *viewport) slide(by image.Point, r image.Rectangle, flat bool) {
	k := v.distance / float32(max(1, r.Dy()))
	if flat {
		v.focus = v.focus.Add(vec{-float32(by.X) * k, float32(by.Y) * k, 0})
		return
	}
	k *= 2 * float32(math.Tan(float64(v.angle())/2))
	q := v.rotation()
	v.focus = v.focus.Sub(q.Rotate(vec{float32(by.X) * k, -float32(by.Y) * k, 0}))
}

// frame looks at the selection from a distance that shows all of it.
func (e *studio) frame() {
	n := e.current()
	if e.selected < 0 {
		return // nothing is selected
	}
	if n.land != nil && !e.flat {
		e.view.frameLand()
		return
	}
	e.view.focus = n.pose.Position
	if e.flat || len(e.nodes) == 0 {
		return
	}
	lo, hi := vec{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}, vec{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
	for i := range e.nodes {
		if !e.marked(e.nodes[i].id) && i != e.selected && !e.under(i) {
			continue
		}
		a, b := e.view.bounds(&e.nodes[i])
		for k := range 3 {
			lo[k], hi[k] = min(lo[k], a[k]), max(hi[k], b[k])
		}
	}
	e.fitView(lo, hi, .75)
}

// fitView shows the whole box from lo to hi, from a distance for share of
// its diagonal. Unlike the zoom, this has no limit: it is for finding what is
// far.
func (e *studio) fitView(lo, hi vec, share float32) {
	v := &e.view
	v.focus = lo.Add(hi).Mul(.5)
	v.distance = max(1, max(1.5, hi.Sub(lo).Len()*share)/float32(math.Sin(float64(v.angle())/2)))
	if r := e.viewRect(e.layerSize()); r.Dx() > 0 && r.Dx() < r.Dy() {
		v.distance *= float32(r.Dy()) / float32(r.Dx())
	}
}

// under reports whether node i belongs to the selected object.
func (e *studio) under(i int) bool {
	if !e.current().holds {
		return false
	}
	for range e.nodes { // not more, should the parents form a loop
		parent := e.nodes[i].parent
		if parent == (uuid.UUID{}) {
			return false
		}
		if parent == e.current().id {
			return true
		}
		if i = e.at(parent); i < 0 {
			return false
		}
	}
	return false
}

// bounds is the world box of what the viewport draws for n.
func (v *viewport) bounds(n *node) (lo, hi vec) {
	b := v.solid(n)
	var reach vec
	for _, arm := range b.arms {
		for j := range 3 {
			reach[j] += float32(math.Abs(float64(arm[j])))
		}
	}
	return b.mid.Sub(reach), b.mid.Add(reach)
}

// small reports whether a small box stands for n in the viewport: a light, a
// camera, an empty or a group whose parts are drawn themselves.
func (n *node) small() bool {
	return n.holds || n.badge() != ""
}

// what says in words what kind of thing n is.
func (e *studio) what(n node) string { return e.nodeKind(&n) }

func (e *studio) nodeKind(n *node) string {
	switch {
	case n.key != "":
		return n.key
	case n.land != nil:
		return "Terrain"
	case n.piece != nil:
		return "Room piece"
	case n.sun != nil:
		return "Sun"
	case n.camera:
		return "Camera"
	case n.light != nil:
		return [...]string{"Point light", "Spot light", "Rectangle light", "Disc light"}[min(3, n.light.Type)]
	case n.holds:
		return "Group"
	case n.mesh.Mesh != (uuid.UUID{}):
		for _, s := range basicShapes {
			if n.mesh.Mesh == s.mesh {
				return s.name
			}
		}
		if e.library != nil {
			if file, ok := e.library.sourceNames[n.mesh.Mesh]; ok {
				return "Mesh from " + file[strings.LastIndexByte(file, '/')+1:]
			}
		}
		return "Mesh"
	}
	if role := roleNames[n.role]; e.flat && role != "" {
		return role
	}
	if n.walker {
		return "Player"
	}
	if n.tiles {
		return "Tile map"
	}
	return "Empty"
}
