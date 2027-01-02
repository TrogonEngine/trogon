package studio

import (
	"image"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// The view without perspective uses a very long lens from very far away.
// Sizes then differ by less than half a percent over ten metres of depth
// at the usual distance. A camera component has a field of view and no
// parallel projection, and the renderer works out lights, reflections and
// occlusion for a view with one, so they stay right with this lens. Only the
// sun's shadow maps spread too thin over such a distance: they are off.
//
// Picking, handles and placement use the same eye and angle as the picture.
const longLens = .004 // radians

const (
	keyOrtho    = platform.KeyO
	keyFrameAll = platform.KeyHome
	wallBehind  = 500 // from the origin to the upright grid, behind everything
)

// A lens is the state of the picture that sync and the frame hook keep.
type lens struct {
	ortho   bool
	covered bool   // another preview fills the panel
	bent    uint64 // the published packet that has the long lens
	floor   []gridBar
	wall    int // how the grid stands: 0 for a floor, or 1 + the quarter turn it faces
}

// A gridBar is one box of the grid as the project's settings lay it out.
type gridBar struct {
	pos, scale vec
	color      mgl32.Vec4
}

// optics returns the angle of the picture and how far its eye is from the focus.
func (v *viewport) optics() (angle, back float32) {
	angle = v.angle()
	if !v.ortho {
		return angle, v.distance
	}
	return longLens, v.distance * float32(math.Tan(float64(angle)/2)/math.Tan(longLens/2))
}

func (v *viewport) forward() vec { return v.rotation().Rotate(vec{0, 0, -1}) }

func (v *viewport) farEye() vec {
	_, back := v.optics()
	return v.focus.Sub(v.forward().Mul(back))
}

// clip is the distance from the eye to the near plane.
func (v *viewport) clip() float32 {
	if v.ortho {
		// Nothing near the focus is cut open, however close the zoom.
		_, back := v.optics()
		return back * .05
	}
	if v.near == 0 {
		return .05
	}
	return v.near
}

// sight is how far p is from where the user is working.
func (v *viewport) sight(p vec) float32 {
	if v.ortho {
		return p.Sub(v.focus).Len()
	}
	return p.Sub(v.eye()).Len()
}

// bendFrame puts the long lens into the packet the renderer draws next. The
// camera entity stays near the focus, because terrain and impostors load
// around it. This runs between the update and the draw, once per packet, so
// a still view does not draw again.
func (e *studio) bendFrame() {
	v := &e.view
	if !v.ortho || v.covered || v.w == nil || e.flat {
		return
	}
	pk, ok := v.w.App().Resource[*gfx.Packets]()
	if !ok || pk.Published() == v.bent {
		return
	}
	if p, ok := pk.Front(); ok && len(p.Views) == 1 && p.Views[0].Target == gfx.TargetPanel {
		v.bent = pk.Published()
		v.bend(p)
	}
}

func (v *viewport) bend(p *gfx.FramePacket) {
	view := &p.Views[0]
	angle, _ := v.optics()
	turn := v.rotation().Conjugate()
	view.View = turn.Mat4()
	at := turn.Rotate(v.eye().Mul(-1))
	view.View[12], view.View[13], view.View[14] = at[0], at[1], at[2]
	view.Proj = gfx.PerspectiveReverseZ(angle, float32(view.Width)/float32(max(1, view.Height)), v.clip())
	p.Sun.Shadows = false
}

// quarter returns the quarter turn that the view faces when it looks level
// along an axis: 0 from the front, 1 from the right, 2 from the back, 3 from
// the left.
func (v *viewport) quarter() (int, bool) {
	turns := float64(v.yaw) / (math.Pi / 2)
	k := math.Round(turns)
	if math.Abs(float64(v.forward()[1])) > .02 || math.Abs(turns-k) > .02 {
		return 0, false
	}
	return ((int(k) % 4) + 4) % 4, true
}

// dragPlane is the axis across the plane that an object slides in when it is
// dragged by its middle: the floor, or for a level view the upright plane
// that faces it, since the floor is seen from its edge there.
func (v *viewport) dragPlane() int {
	f := v.forward()
	switch {
	case math.Abs(float64(f[1])) > .1:
		return 1
	case math.Abs(float64(f[0])) > math.Abs(float64(f[2])):
		return 0
	}
	return 2
}

// levelFloor finds the floor below pt in a level view without perspective,
// where no ray through the picture meets it.
func (e *studio) levelFloor(r image.Rectangle, pt image.Point) (vec, bool) {
	v := &e.view
	if !v.ortho || math.Abs(float64(v.forward()[1])) > .05 {
		return vec{}, false
	}
	eye, dir := v.ray(r, pt)
	normal := v.forward()
	p := eye.Add(dir.Mul(v.focus.Sub(eye).Dot(normal) / dir.Dot(normal)))
	h, ok := e.floorHeight(p[0], p[2])
	p[1] = h
	return p, ok
}

// keepFloor remembers the grid that the project's settings laid out.
func (v *viewport) keepFloor(st world.Store) {
	v.floor, v.wall = v.floor[:0], 0
	for _, g := range v.grid {
		t := st.Get(g, world.TransformComponentID).(*world.Transform)
		v.floor = append(v.floor, gridBar{t.Position, t.Scale, st.Get(g, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Color})
	}
}

// standGrid turns the grid upright behind the scene for a level view without
// perspective, where the floor is only a line, and hides the slab under the
// grid from a view that comes from below it.
func (v *viewport) standGrid(st world.Store) {
	if len(v.grid) == 0 || len(v.floor) != len(v.grid) {
		return
	}
	wall := 0
	if k, level := v.quarter(); level && v.ortho {
		wall = 1 + k
	}
	if wall == 0 && v.eye()[1] < v.floor[0].pos[1] {
		st.Get(v.grid[0], gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh = uuid.UUID{}
	}
	if wall == v.wall {
		return
	}
	v.wall = wall
	q := mgl32.QuatRotate(float32(wall-1)*math.Pi/2, vec{0, 1, 0})
	right, out := q.Rotate(vec{1, 0, 0}), q.Rotate(vec{0, 0, 1})
	middle := len(v.floor) / 2 // the line along Z, with the one along X after it
	axes := len(v.floor) > 2 && v.floor[middle].color != v.floor[1].color
	for i, g := range v.grid {
		b := v.floor[i]
		if wall > 0 {
			pos, scale := b.pos, b.scale
			b.pos = right.Mul(pos[0]).Add(vec{0, pos[2], 0}).Add(out.Mul(pos[1] - wallBehind))
			b.scale = vec{scale[0], scale[2], scale[1]}
			if wall%2 == 0 {
				b.scale = vec{scale[1], scale[2], scale[0]}
			}
			switch {
			case !axes:
			case i == middle:
				b.color = mgl32.Vec4{.17, .42, .15, 1} // up
			case i == middle+1 && wall%2 == 0:
				b.color = v.floor[middle].color // along Z
			}
		}
		t := st.Get(g, world.TransformComponentID).(*world.Transform)
		t.Position, t.Scale = b.pos, b.scale
		st.Get(g, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Color = b.color
	}
}

// toggleOrtho switches between perspective and the view without it. What is
// at the focus keeps its place and size.
func (e *studio) toggleOrtho() {
	e.view.ortho = !e.view.ortho
	e.status = "Perspective    /    Far things look smaller"
	if e.view.ortho {
		e.status = "Perspective off    /    Things keep their size at any distance"
	}
}
