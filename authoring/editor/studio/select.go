package studio

import (
	"fmt"
	"image"
	"math"
	"slices"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// none reports that no object is selected. The scene may be empty, or the
// user clicked empty space.
func (s *session) none() bool { return len(s.nodes) == 0 || s.selected < 0 }

func (s *session) selectNone() { s.selected, s.group = -1, nil }

// A viewPress is the last press of the left button in the view. A press that
// is released where it was is a click: on the place of the click before it,
// it reaches the object behind.
type viewPress struct {
	down, moved, ctrl, handle bool
	at, pixel                 image.Point
	trail                     pickTrail
	since                     time.Time // of a press that holds still
}

// A pickTrail lists the objects that clicks at one place have reached, the
// nearest first.
type pickTrail struct {
	at       image.Point
	camera   cameraStamp
	doc      *document.Document
	revision uint64
	seen     []uuid.UUID
}

type cameraStamp struct {
	focus                     vec
	distance, yaw, pitch, fov float32
}

// A hand moves a little during a click.
const clickSlack = 3

func near(a, b image.Point) bool {
	d := a.Sub(b)
	return d.X*d.X+d.Y*d.Y <= clickSlack*clickSlack
}

// pressView notes a press in the view, before it selects or grabs anything.
func (e *studio) pressView(pt, pixel image.Point, ctrl bool) {
	c := &e.press
	c.down, c.moved, c.ctrl, c.handle, c.at, c.pixel = true, false, ctrl, false, pt, pixel
}

// still reports whether the pointer has not left the place of the press.
func (c *viewPress) still(pt image.Point) bool {
	if c.down && !c.moved && !near(pt, c.at) {
		c.moved = true
	}
	return c.down && !c.moved
}

func (e *studio) stamp() cameraStamp {
	v := &e.view
	return cameraStamp{v.focus, v.distance, v.yaw, v.pitch, v.fov}
}

// follows reports whether a click at pt goes on from the last one: nothing
// has changed since, and what that one reached is still selected.
func (e *studio) follows(pt image.Point) bool {
	t := &e.press.trail
	return len(t.seen) > 0 && !e.flat && near(pt, t.at) && t.camera == e.stamp() && t.doc == e.scene.Document &&
		t.revision == t.doc.Revision() && e.current().id == t.seen[len(t.seen)-1]
}

// endClick takes the release of a press that did not move, and reports
// whether that was all of the gesture.
func (e *studio) endClick() bool {
	c := &e.press
	down := c.down
	c.down = false
	if !down || c.moved || e.drag != nil && e.drag.box != nil {
		c.trail.seen = nil
		return false
	}
	e.drag = nil
	switch {
	case c.ctrl && c.handle:
		// The handle was in the way of a click that adds an object.
		e.pickUnder(c.at, c.pixel, true, nil)
	case c.ctrl || e.flat:
		c.trail.seen = nil
	case e.follows(c.at):
		e.pickUnder(c.at, c.pixel, false, c.trail.seen)
	case c.handle || e.none():
		c.trail.seen = nil
	default:
		c.trail = pickTrail{c.at, e.stamp(), e.scene.Document, e.scene.Document.Revision(), []uuid.UUID{e.current().id}}
	}
	e.painted = image.Point{}
	return true
}

// pickUnder finds what is at pt behind the objects in skip, if any, once the
// button is up.
func (e *studio) pickUnder(pt, pixel image.Point, ctrl bool, skip []uuid.UUID) {
	if len(skip) == 0 {
		if i := e.badgeAt(pt, e.size); i >= 0 {
			e.selectAt(i, pt, e.size, ctrl)
			return
		}
	}
	if e.win == nil {
		if i := e.view.pick(e.nodes, e.viewRect(e.size), pt, skip...); len(skip) > 0 {
			e.pickNext(i)
		} else if i >= 0 {
			e.selectAt(i, pt, e.size, ctrl)
		}
		return
	}
	e.queuePick(pixel, pt, e.size, ctrl)
	q := e.pendingPick
	if q == nil {
		return
	}
	q.released, q.skip = true, slices.Clone(skip)
	if len(skip) == 0 {
		return
	}
	// The ID pass leaves the grid out. Leave out what was reached before too.
	hide := make(map[uuid.UUID]bool, len(q.grid)+len(skip))
	for id := range q.grid {
		hide[id] = true
	}
	for i, id := range e.view.proxies() {
		if i < len(e.nodes) && slices.Contains(skip, e.nodes[i].id) {
			hide[id] = true
		}
	}
	q.grid = hide
}

// pickNext selects node i, which lies behind the others of the trail. With
// nothing there it starts over from the front.
func (e *studio) pickNext(i int) {
	t := &e.press.trail
	if len(t.seen) == 0 {
		return
	}
	found := i >= 0 && !slices.Contains(t.seen, e.nodes[i].id)
	alone := !found && len(t.seen) == 1
	if found {
		t.seen = append(t.seen, e.nodes[i].id)
	} else {
		i, t.seen = e.at(t.seen[0]), t.seen[:1]
	}
	if i < 0 {
		return
	}
	e.pick(i, false)
	e.status = "Selected " + e.nodes[i].name + "    /    Click again for what is behind it"
	if alone {
		e.status = "Selected " + e.nodes[i].name + "    /    Nothing is behind it"
	}
	e.remember()
	e.redraw()
}

// proxies lists the viewport's entities in the order of the nodes.
func (v *viewport) proxies() []uuid.UUID {
	st := v.store()
	ids := make([]uuid.UUID, len(v.cubes))
	for i, proxy := range v.cubes {
		ids[i] = st.ID(proxy)
	}
	return ids
}

// A boxDrag selects what a rectangle touches. It starts on empty space.
type boxDrag struct {
	start, last image.Point
	add         bool
	hit         []int
}

func (b *boxDrag) rect() image.Rectangle {
	r := image.Rectangle{Min: b.start, Max: b.last}.Canon()
	r.Max = r.Max.Add(image.Pt(1, 1))
	return r
}

// beginBox takes a press on empty space. Released at once it selects nothing.
func (e *studio) beginBox(pt, size image.Point, ctrl bool) {
	if !pt.In(e.viewRect(size)) || !e.canLook() {
		return
	}
	e.drag = &drag{id: e.current().id, box: &boxDrag{start: pt, last: pt, add: ctrl}}
}

func (e *studio) dragBox(b *boxDrag, pt, size image.Point) {
	r := e.viewRect(size)
	b.last = image.Pt(max(r.Min.X, min(pt.X, r.Max.X-1)), max(r.Min.Y, min(pt.Y, r.Max.Y-1)))
	b.hit = b.hit[:0]
	area := b.rect()
	touches := e.touches(r, area)
	for i := range e.nodes {
		if touches(i) {
			b.hit = append(b.hit, i)
		}
	}
	e.status = count(len(b.hit)) + " in the box    /    Esc cancels"
	e.painted = image.Point{}
}

func count(n int) string {
	if n == 1 {
		return "1 object"
	}
	return fmt.Sprintf("%d objects", n)
}

func (e *studio) releaseBox(b *boxDrag) {
	switch {
	case len(b.hit) > 0:
		var ids []uuid.UUID
		if b.add {
			ids = e.selection()
		}
		have := idSet(ids)
		for _, i := range b.hit {
			if id := e.nodes[i].id; !have[id] {
				ids = append(ids, id)
			}
		}
		e.group = ids
		e.refresh(ids[len(ids)-1])
		e.status = "Selected " + count(len(ids))
	case !b.add:
		e.selectNone()
		e.status = "Nothing selected"
	default:
		e.status = "Nothing added"
	}
	e.remember()
	e.redraw()
}

// selectAll takes what a box around the whole scene would: not the ground, nor
// what is hidden or locked. During a search it takes what the search found.
func (e *studio) selectAll() {
	found := e.finder()
	var ids []uuid.UUID
	for i := range e.nodes {
		if n := &e.nodes[i]; n.land == nil && !n.guarded() && (found == nil || found(i)) {
			ids = append(ids, n.id)
		}
	}
	if len(ids) == 0 {
		e.status = "There is nothing to select"
		return
	}
	last := ids[len(ids)-1]
	if id := e.current().id; !e.none() && slices.Contains(ids, id) {
		last = id // the inspector stays on it
	}
	e.group = ids
	e.refresh(last)
	e.status = "Selected " + count(len(ids))
	e.remember()
	e.redraw()
}

func (e *studio) paintBox(p painter) {
	if e.drag == nil || e.drag.box == nil || e.drag.box.start == e.drag.box.last {
		return
	}
	r := e.drag.box.rect()
	outline(p.fill, r.Inset(-1), theme.Edge, 3)
	outline(p.fill, r, theme.Bright, 1)
}

// touches returns a test of whether any part of a node is inside area, a
// part of the view r. The ground is never selected this way, nor is a box
// that the camera stands in, such as a sky.
func (e *studio) touches(r, area image.Rectangle) func(int) bool {
	if e.flat {
		c := e.camera2D(r)
		return func(i int) bool { return !e.nodes[i].guarded() && c.Pixels(sprite(e.nodes[i]).Rect).Overlaps(area) }
	}
	v := &e.view
	// The area sees a pyramid. Each side goes through the rays of two corners.
	corners := [4]image.Point{area.Min, {X: area.Max.X, Y: area.Min.Y}, area.Max, {X: area.Min.X, Y: area.Max.Y}}
	type plane struct{ at, in vec }
	middle, ahead := v.ray(r, area.Min.Add(area.Max).Div(2))
	forward := v.rotation().Rotate(vec{0, 0, -1})
	sides := []plane{{middle.Add(forward.Mul(v.clip())), forward}}
	for i, c := range corners {
		eye, dir := v.ray(r, c)
		eye2, dir2 := v.ray(r, corners[(i+1)%4])
		in := dir.Cross(eye2.Add(dir2).Sub(eye))
		if in.Dot(middle.Add(ahead).Sub(eye)) < 0 {
			in = in.Mul(-1)
		}
		sides = append(sides, plane{eye, in})
	}
	// Either an edge of the object's box enters the pyramid, or the box is
	// so large that a corner of the pyramid enters it.
	return func(i int) bool {
		n := &e.nodes[i]
		if n.land != nil || n.guarded() {
			return false
		}
		b := v.solid(n)
		if b.contains(middle) {
			return false
		}
		for axis := range 3 {
			for k := range 4 {
				a := b.mid
				for j, sign := range [2]int{k & 1, k >> 1} {
					a = a.Add(b.arms[(axis+1+j)%3].Mul(float32(2*sign - 1)))
				}
				from, way := a.Sub(b.arms[axis]), b.arms[axis].Mul(2)
				lo, hi := float32(0), float32(1)
				for _, s := range sides {
					d, step := from.Sub(s.at).Dot(s.in), way.Dot(s.in)
					switch {
					case step > 0:
						lo = max(lo, -d/step)
					case step < 0:
						hi = min(hi, -d/step)
					case d < 0:
						lo = 2
					}
				}
				if lo <= hi {
					return true
				}
			}
		}
		return v.pick(e.nodes[i:i+1], r, area.Min) == 0
	}
}

// solidBox is the box of a node in the world: its middle and the three ways
// from there to its sides.
type solidBox struct {
	mid  vec
	arms [3]vec
}

// solid is the box around what the viewport draws for n.
func (v *viewport) solid(n *node) solidBox {
	center, half, scale := vec{}, vec{.5, .5, .5}, n.pose.Scale
	if s := v.meshes.loaded[n.mesh.Mesh]; s != nil && s.ok {
		center, half = s.center, s.half
	} else if n.small() {
		half, scale = vec{groupSize, groupSize, groupSize}.Mul(.5), vec{1, 1, 1}
	}
	for k := range 3 {
		center[k] *= scale[k]
	}
	b := solidBox{mid: n.pose.Position.Add(n.pose.Rotation.Rotate(center))}
	for k := range 3 {
		var arm vec
		arm[k] = half[k] * scale[k]
		b.arms[k] = n.pose.Rotation.Rotate(arm)
	}
	return b
}

// points are the corners of the box and the middles of its edges.
func (b solidBox) points() []vec {
	out := make([]vec, 0, 20)
	for x := -1; x <= 1; x++ {
		for y := -1; y <= 1; y++ {
			for z := -1; z <= 1; z++ {
				if x*x+y*y+z*z >= 2 {
					out = append(out, b.mid.Add(b.arms[0].Mul(float32(x))).Add(b.arms[1].Mul(float32(y))).Add(b.arms[2].Mul(float32(z))))
				}
			}
		}
	}
	return out
}

func (b solidBox) contains(p vec) bool {
	p = p.Sub(b.mid)
	for _, arm := range b.arms {
		if math.Abs(float64(p.Dot(arm))) > float64(arm.Dot(arm)) {
			return false
		}
	}
	return true
}
