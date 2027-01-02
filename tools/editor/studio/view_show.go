package studio

import (
	"image"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// viewShow is what the 3D view leaves out or adds for a while. None of it
// belongs to the scene, and it ends with the window.
type viewShow struct {
	bare bool // no panels
}

type shading uint8

const (
	shadeLit   shading = iota
	shadePlain         // the colours of the objects under an even light
	shadeLines         // the edges of the meshes on dark surfaces
)

var shadeNames = [...]string{"Lit, as in the game", "Plain colours", "Lines"}

// bareView reports whether the panels are put away. A panel that is the
// work itself, such as a graph, keeps its place.
func (e *studio) bareView() bool {
	return e.show3D.bare && !e.design.on && !e.char.on && !e.componentFields && !e.logicOpen() && e.compare.run == nil && e.game.host == nil && e.recording == nil
}

func (e *studio) toggleBare() {
	e.show3D.bare = !e.show3D.bare
	e.status = "Panels are back"
	if e.show3D.bare {
		e.status = "Panels are put away    /    " + e.commandKey("view.bare") + " brings them back"
	}
	e.redraw()
}

// commandKey is the key of a command as the user has it.
func (e *studio) commandKey(id string) string {
	c := findCommand(e.commandList(), id)
	if c == nil {
		return ""
	}
	return e.keyOf(c).String()
}

func (e *studio) setShading(s shading) {
	e.view.shade = s
	e.status = "View    /    " + shadeNames[s]
	e.redraw()
}

// plain takes the materials and the shadows away. A light from everywhere
// would make each object one flat patch, so a weak sun stays.
func (v *viewport) plain(m *gfx.MeshInstance) {
	switch v.shade {
	case shadeLines:
		m.Color = mgl32.Vec4{.03, .033, .037, 1}
		fallthrough
	case shadePlain:
		m.Material = uuid.UUID{}
	}
}

func (v *viewport) plainSun(sun *gfx.Sun) {
	if v.shade != shadeLit {
		sun.Color, sun.Ambient, sun.Shadows = vec{1.1, 1.1, 1.1}, .75, false
	}
}

// isolate shows only the selection, or everything again. The lights stay, or
// there would be nothing to see it by.
func (e *studio) isolate() {
	if len(e.alone) > 0 {
		e.alone = nil
		e.status = "Everything is shown again"
	} else if !e.none() {
		e.alone = map[uuid.UUID]bool{}
		for _, id := range e.selection() {
			e.alone[id] = true
		}
		e.status = "Only the selection is shown    /    " + e.commandKey("view.alone") + " brings the rest back"
	}
	id := e.current().id
	if e.none() {
		id = uuid.UUID{}
	}
	e.refresh(id)
	e.redraw()
}

// setApart hides what is not in alone, nor under an object that is.
func (s *session) setApart() {
	if len(s.alone) == 0 || s.play != nil {
		return
	}
	index := make(map[uuid.UUID]int, len(s.nodes))
	found := false
	for i := range s.nodes {
		index[s.nodes[i].id] = i
		found = found || s.alone[s.nodes[i].id]
	}
	if !found { // another scene, or all of them are deleted
		s.alone = nil
		return
	}
	for i := range s.nodes {
		n, at, in := &s.nodes[i], i, false
		for range s.nodes {
			if in = s.alone[s.nodes[at].id]; in {
				break
			}
			up, ok := index[s.holder(s.nodes[at])]
			if !ok {
				break
			}
			at = up
		}
		if !in && n.light == nil && n.sun == nil {
			n.hidden = true
		}
	}
}

// viewLines are the lines that show how far a selected light reaches and
// what a selected camera takes in.
func (e *studio) viewLines(n *node) [][2]vec {
	at, turn := n.pose.Position, n.pose.Rotation
	right, up, ahead := turn.Rotate(vec{1, 0, 0}), turn.Rotate(vec{0, 1, 0}), turn.Rotate(vec{0, 0, -1})
	var out [][2]vec
	line := func(a, b vec) { out = append(out, [2]vec{a, b}) }
	circle := func(mid, u, v vec, r float32) {
		const steps = 48
		last := mid.Add(u.Mul(r))
		for i := 1; i <= steps; i++ {
			s, c := math.Sincos(2 * math.Pi * float64(i) / steps)
			next := mid.Add(u.Mul(r * float32(c))).Add(v.Mul(r * float32(s)))
			line(last, next)
			last = next
		}
	}
	box := func(mid, u, v vec) [4]vec {
		c := [4]vec{mid.Add(u).Add(v), mid.Sub(u).Add(v), mid.Sub(u).Sub(v), mid.Add(u).Sub(v)}
		for i := range c {
			line(c[i], c[(i+1)%4])
		}
		return c
	}
	if l := n.light; l != nil {
		reach := l.Range
		if reach <= 0 {
			reach = 10
		}
		switch gfx.LightType(l.Type) {
		case gfx.LightSpot:
			for i, angle := range []float32{l.Outer, l.Inner} {
				if angle <= 0 || angle > 1.5 { // almost a half sphere: no useful cone
					continue
				}
				r := reach * float32(math.Sin(float64(angle)))
				mid := at.Add(ahead.Mul(reach * float32(math.Cos(float64(angle)))))
				circle(mid, right, up, r)
				if i == 0 {
					for _, d := range []vec{right, right.Mul(-1), up, up.Mul(-1)} {
						line(at, mid.Add(d.Mul(r)))
					}
				}
			}
		case gfx.LightPoint:
			circle(at, vec{1, 0, 0}, vec{0, 1, 0}, reach)
			circle(at, vec{0, 1, 0}, vec{0, 0, 1}, reach)
			circle(at, vec{0, 0, 1}, vec{1, 0, 0}, reach)
		case gfx.LightDisc:
			circle(at, right, up, l.Width/2)
			line(at, at.Add(ahead.Mul(min(reach, 1.5))))
		default:
			box(at, right.Mul(l.Width/2), up.Mul(l.Height/2))
			line(at, at.Add(ahead.Mul(min(reach, 1.5))))
		}
	}
	if n.sun != nil {
		tip := at.Add(ahead.Mul(2))
		circle(at, right, up, .35)
		for _, d := range []vec{right, right.Mul(-1), up, up.Mul(-1)} {
			line(at.Add(d.Mul(.35)), at.Add(d.Mul(.35)).Add(ahead.Mul(1.6)))
			line(tip, tip.Sub(ahead.Mul(.4)).Add(d.Mul(.2)))
		}
	}
	if n.camera {
		st := e.store()
		if obj, ok := st.Lookup(n.id); ok {
			if c, _ := st.Get(obj, gfx.CameraComponentID).(*gfx.Camera); c != nil {
				// The frame of a 16:9 picture, near and three metres away.
				k := float32(math.Tan(float64(max(.01, min(3.1, c.FovY))) / 2))
				frame := func(d float32) [4]vec {
					return box(at.Add(ahead.Mul(d)), right.Mul(d*k*16/9), up.Mul(d*k))
				}
				near, far := frame(max(.05, min(1, c.Near))), frame(3)
				for i := range near {
					line(near[i], far[i])
				}
			}
		}
	}
	return out
}

// shownShapes are the selected objects that have such lines.
func (e *studio) shownShapes() []*node {
	if e.play != nil || e.none() || !e.options().Highlight || !e.options().Axes3D {
		return nil
	}
	var out []*node
	for i := range e.nodes {
		n := &e.nodes[i]
		if (i == e.selected || e.marked(n.id)) && !n.hidden && (n.light != nil || n.sun != nil || n.camera) {
			out = append(out, n)
		}
	}
	return out
}

// meshLines draws the edges of every mesh, for the view of lines only.
func (e *studio) meshLines(line func(a, b vec)) {
	for i := range e.nodes {
		n := &e.nodes[i]
		state := e.view.meshes.loaded[n.mesh.Mesh]
		if n.hidden || n.land != nil || state == nil || !state.ok {
			continue
		}
		at := func(p vec) vec {
			return n.pose.Position.Add(n.pose.Rotation.Rotate(vec{p[0] * n.pose.Scale[0], p[1] * n.pose.Scale[1], p[2] * n.pose.Scale[2]}))
		}
		if edges := e.meshEdges(n.mesh.Mesh, state); edges != nil {
			for _, s := range edges {
				line(at(s[0]), at(s[1]))
			}
			continue
		}
		// Too many edges to read: the box says where it is.
		var c [8]vec
		for k := range c {
			p := state.center
			for axis := range 3 {
				p[axis] += state.half[axis] * float32(2*(k>>axis&1)-1)
			}
			c[k] = at(p)
		}
		for k := range c {
			for axis := range 3 {
				if k>>axis&1 == 0 {
					line(c[k], c[k|1<<axis])
				}
			}
		}
	}
}

// paintDragNote says beside the pointer how far a drag went.
func (e *studio) paintDragNote(p painter) {
	d := e.drag
	if d == nil || d.note == "" || !e.canLook() {
		return
	}
	at := e.mouse.Add(image.Pt(18, 16))
	if d.transform != nil && d.transform.keys {
		at = d.transform.frame.project(d.transform.frame.pivot).Add(image.Pt(26, 26))
	}
	w := p.width(d.note, theme.Small, true) + 18
	view := e.viewRect(p.size)
	at.X, at.Y = max(view.Min.X+4, min(at.X, view.Max.X-w-4)), max(view.Min.Y+4, min(at.Y, view.Max.Y-30))
	r := image.Rect(at.X, at.Y, at.X+w, at.Y+24)
	if e.gpu != nil {
		e.gpu.top = len(e.gpu.ops) // over the letters of the handles
	}
	p.box(r, 5, theme.Rail, theme.Bevel)
	p.text(image.Rect(r.Min.X+9, r.Min.Y, r.Max.X, r.Max.Y), d.note, theme.Small, theme.Bright, true)
}

// A statusMark is what the status line spoke about.
type statusMark struct {
	text  string
	scene string
	node  uuid.UUID
	many  int
	view  int
	play  bool
}

// settleStatus drops a message about an object once another one is selected.
// An error stays until something else is said.
func (e *studio) settleStatus() {
	now := statusMark{text: e.status, view: e.viewIndex(), play: e.play != nil, many: len(e.group)}
	if e.scene != nil {
		now.scene = e.scene.Path
	}
	if !e.none() {
		now.node = e.current().id
	}
	was := e.spoke
	if was.text == now.text && was != now && was.scene != "" && was.view == now.view && was.play == now.play &&
		e.status != e.failed && e.conflict == nil && e.drag == nil && e.numbers.edit == nil && e.view.w != nil && now.view < 2 && !now.play {
		e.status = e.restStatus()
		now.text = e.status
	}
	e.spoke = now
}

func (e *studio) readyStatus() string {
	if len(e.nodes) == 0 {
		return "Ready"
	}
	return "Ready    /    Click an object to select it"
}

// restStatus is what the status line says when nothing happened.
func (e *studio) restStatus() string {
	if e.none() {
		return e.readyStatus()
	}
	if n := len(e.group); n > 1 {
		return "Selected " + count(n)
	}
	s := "Selected " + e.current().name
	if e.editable3D() && e.tools().DragToMove && !e.current().hidden && !e.current().locked {
		s += "    /    " + e.keyText("G") + " moves, " + e.keyText(e.toolName(turnHandles)) + " turns, " + e.keyText("S") + " scales"
	}
	return s
}

func (e *studio) toolName(mode gizmoMode) string { return chord{key: e.toolKey(mode)}.String() }

// orbitPivot is the point that the view turns around: the selection while it
// is in sight, or else the middle of the view.
func (e *studio) orbitPivot(size image.Point) (vec, bool) {
	if e.none() || e.flat || !e.options().OrbitSelection || e.current().hidden || e.current().land != nil {
		return vec{}, false
	}
	vp, at := e.viewRect(size), e.current().pose.Position
	if e.view.forward().Dot(at.Sub(e.view.eye())) <= e.view.clip() {
		return vec{}, false
	}
	return at, e.viewFrame(vp).project(at).In(vp)
}

// viewFrame projects points of the world into the view r.
func (e *studio) viewFrame(r image.Rectangle) gizmoFrame {
	angle, _ := e.view.optics()
	return gizmoFrame{eye: e.view.eye(), inverse: e.view.rotation().Conjugate(), viewport: r, focal: float32(r.Dy()) / (2 * float32(math.Tan(float64(angle)/2)))}
}

// around turns the view with fn and keeps pivot at its place in the picture.
func (v *viewport) around(pivot vec, fn func()) {
	from := v.rotation().Conjugate().Rotate(v.focus.Sub(pivot))
	fn()
	v.focus = pivot.Add(v.rotation().Rotate(from))
}
