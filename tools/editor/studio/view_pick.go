package studio

import (
	"cmp"
	"image"
	"math"
	"slices"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/render"
)

// A pointer that moves must not wait: a mesh with more triangles than this is
// taken as its box.
const maxTraced = 30000

// hoverLine is fainter than the lines of a selection.
var hoverLine = render.Outline{Color: mgl32.Vec4{1, 1, 1, .45}, Width: 1.5}

type rayHit struct {
	index int
	at    float32 // along the ray
}

// rayFrom is the ray through pt and how far from its start the picture begins.
func (v *viewport) rayFrom(r image.Rectangle, pt image.Point) (eye, dir vec, clip float32) {
	eye, dir = v.ray(r, pt)
	// The camera clips along its forward axis, not the length of an
	// oblique ray through the edge of the viewport.
	return eye, dir, v.clip() / dir.Dot(v.rotation().Rotate(vec{0, 0, -1}))
}

// boxHit intersects a ray with the oriented box of n between clip and best.
func (v *viewport) boxHit(n node, eye, dir vec, clip, best float32) (float32, bool) {
	q := n.pose.Rotation.Conjugate()
	d, p := q.Rotate(dir), q.Rotate(eye.Sub(n.pose.Position))
	near, far := clip, best
	center, size := vec{}, vec{.5, .5, .5}
	if s := v.meshes.loaded[n.mesh.Mesh]; s != nil && s.ok {
		center, size = s.center, s.half
	} else if n.small() {
		size = vec{groupSize, groupSize, groupSize}.Mul(.5)
		n.pose.Scale = vec{1, 1, 1}
	}
	for axis := range 3 {
		half := float32(math.Abs(float64(n.pose.Scale[axis]))) * size[axis]
		p[axis] -= center[axis] * n.pose.Scale[axis]
		if d[axis] == 0 {
			if p[axis] < -half || p[axis] > half {
				return 0, false
			}
			continue
		}
		a, b := (-half-p[axis])/d[axis], (half-p[axis])/d[axis]
		near, far = max(near, min(a, b)), min(far, max(a, b))
	}
	return near, near <= far
}

// trace lists what is under pt, the nearest first. Unlike pick it looks at
// the triangles, so the empty corner of a box is not the object.
func (v *viewport) trace(nodes []node, r image.Rectangle, pt image.Point) []rayHit {
	if !pt.In(r) {
		return nil
	}
	eye, dir, clip := v.rayFrom(r, pt)
	var out []rayHit
	for i := range nodes {
		n := &nodes[i]
		if n.land != nil || n.guarded() || n.holds && n.mesh.Mesh == (uuid.UUID{}) || n.badge() != "" {
			continue
		}
		at, ok := v.boxHit(*n, eye, dir, clip, math.MaxFloat32)
		if !ok {
			continue
		}
		if t, known := v.meshHit(n, eye, dir, clip); known {
			if t < 0 {
				continue
			}
			at = t
		}
		out = append(out, rayHit{i, at})
	}
	slices.SortStableFunc(out, func(a, b rayHit) int { return cmp.Compare(a.at, b.at) })
	return out
}

// meshHit is where the ray meets the mesh of n, or -1. known is false for a
// mesh that is not loaded or too big to ask on every move.
func (v *viewport) meshHit(n *node, eye, dir vec, clip float32) (at float32, known bool) {
	s := v.meshes.loaded[n.mesh.Mesh]
	if s == nil || !s.ok || n.pose.Scale[0]*n.pose.Scale[1]*n.pose.Scale[2] == 0 {
		return 0, false
	}
	m, ok := v.meshes.reg.Mesh(s.h)
	if !ok || m.IndexCount() > 3*maxTraced {
		return 0, false
	}
	// In the space of the mesh. The ray keeps its scale, so distances along
	// it are the same there.
	q := n.pose.Rotation.Conjugate()
	o, d := q.Rotate(eye.Sub(n.pose.Position)), q.Rotate(dir)
	for i := range 3 {
		o[i], d[i] = o[i]/n.pose.Scale[i], d[i]/n.pose.Scale[i]
	}
	best := float32(math.MaxFloat32)
	for i := 0; i+2 < m.IndexCount(); i += 3 {
		a := vec(m.Position(int(m.Index(i))))
		ab, ac := vec(m.Position(int(m.Index(i+1)))).Sub(a), vec(m.Position(int(m.Index(i+2)))).Sub(a)
		h := d.Cross(ac)
		det := ab.Dot(h)
		if det == 0 {
			continue
		}
		f, from := 1/det, o.Sub(a)
		u := f * from.Dot(h)
		k := from.Cross(ab)
		w := f * d.Dot(k)
		if t := f * ac.Dot(k); u >= 0 && w >= 0 && u+w <= 1 && t > clip && t < best {
			best = t
		}
	}
	if best == math.MaxFloat32 {
		return -1, true
	}
	return best, true
}

// pointAt is the place in the world under pt: on an object, or on the floor.
func (e *studio) pointAt(pt image.Point) (vec, bool) {
	r := e.viewRect(e.size)
	eye, dir := e.view.ray(r, pt)
	hits := e.view.trace(e.nodes, r, pt)
	floor, ok := e.floorAt(r, pt)
	if len(hits) > 0 && (!ok || hits[0].at < floor.Sub(eye).Dot(dir)/dir.Dot(dir)) {
		return eye.Add(dir.Mul(hits[0].at)), true
	}
	return floor, ok
}

// hoverView marks the object that a click at pt would select.
func (e *studio) hoverView(pt image.Point) {
	id := uuid.UUID{}
	if e.view.w == nil {
		return
	}
	r := e.viewRect(e.size)
	if !e.flat && e.canLook() && e.play == nil && e.drag == nil && e.look == nil && e.menu == nil && !e.view.hideHighlight && pt.In(r) &&
		!slices.ContainsFunc(e.buttons, func(b button) bool { return pt.In(b.bounds) }) {
		if i := e.badgeAt(pt, e.size); i >= 0 {
			id = e.nodes[i].id
		} else if hits := e.view.trace(e.nodes, r, pt); len(hits) > 0 {
			id = e.nodes[hits[0].index].id
		}
	}
	if id != e.view.hover {
		e.view.hover = id
		e.redraw()
	}
}

// Holding the button still for this long lists what is under the pointer.
const longPress = 550 * time.Millisecond

func (e *studio) stepPress(now time.Time) {
	c := &e.press
	if !c.down || c.moved || e.flat || e.play != nil || e.look != nil || !e.canLook() || !e.canMenu() || e.menu != nil {
		c.since = time.Time{}
		return
	}
	if c.since.IsZero() {
		c.since = now
		return
	}
	if now.Sub(c.since) < longPress {
		return
	}
	hits := e.view.trace(e.nodes, e.viewRect(e.size), c.at)
	if len(hits) == 0 {
		return
	}
	at := c.at
	e.cancelDrag()
	c.trail.seen = nil
	e.pilesMenu(hits, at)
}

// pilesMenu offers the objects that lie behind each other.
func (e *studio) pilesMenu(hits []rayHit, at image.Point) {
	var items []popupItem
	for _, h := range hits[:min(len(hits), 14)] {
		id := e.nodes[h.index].id
		icon, label, _, _ := e.nodes[h.index].look(false)
		items = append(items, popupItem{action{icon: icon, label: label}, func() {
			if i := e.at(id); i >= 0 {
				e.pick(i, false)
			}
		}})
	}
	e.showMenu("Under the pointer", at, items)
}
