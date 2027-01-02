package studio

import (
	"image"
	"math"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func (d *clipDesk) pose(frame float64) world.GlobalTransform {
	tr := d.transform(frame)
	if r := d.edit.roots[0]; r.parented {
		return world.Compose(r.parent, tr)
	}
	return world.GlobalTransform(tr)
}

func (d *clipDesk) projection(view image.Rectangle) gizmoFrame {
	v := &d.e.view
	angle, _ := v.optics()
	return gizmoFrame{viewport: view, eye: v.eye(), inverse: v.rotation().Conjugate(), focal: float32(view.Dy()) / (2 * float32(math.Tan(float64(angle)/2)))}
}

func projectKey(g gizmoFrame, pos vec) (axisPoint, bool) {
	if g.inverse.Rotate(pos.Sub(g.eye))[2] >= -.01 {
		return axisPoint{}, false
	}
	pt := g.projected(pos)
	return pt, math.Abs(float64(pt[0])) < 1e6 && math.Abs(float64(pt[1])) < 1e6
}

func (d *clipDesk) paint(p painter, rail image.Rectangle) {
	s := d.s
	s.scrub = rail
	left, w, y := rail.Min.X+5, max(1, rail.Dx()-10), rail.Min.Y+rail.Dy()/2
	at := func(frame int) int { return left + frame*w/max(1, d.clip.Frames-1) }
	p.box(image.Rect(left, y-2, left+w, y+2), 2, theme.Steel, theme.Steel)
	for _, k := range d.track().Keys {
		x := at(k.Frame)
		p.box(image.Rect(x-3, y-6, x+4, y+7), 2, theme.Bright, theme.Seam)
	}
	for _, cue := range d.cues() {
		x := at(cue.Frame)
		p.fill(image.Rect(x-2, y-16, x+3, y-9), theme.Jade)
	}
	x := at(d.frame)
	p.fill(image.Rect(x-1, y-12, x+2, y+12), theme.Orange)
	vp := d.e.viewRect(p.size)
	s.canvas = vp
	s.canvas.Max.X = min(s.canvas.Max.X, s.area.Min.X)
	if s.canvas.Empty() {
		return
	}
	g := d.projection(vp)
	l := p.axisLayer(s.canvas)
	if v := d.comparing; v != nil {
		r := d.edit.roots[0]
		tr := v.bound.TransformAt(r.from, d.comparisonFrame())
		pose := world.GlobalTransform(tr)
		if r.parented {
			pose = world.Compose(r.parent, tr)
		}
		d.ghost(l, g, pose, theme.Jade, 154)
	}
	if d.ghosts {
		step := max(1, d.clip.FPS/5)
		for _, off := range []int{-2, 2, -1, 1} {
			f := d.frame + off*step
			if f < 0 || f >= d.clip.Frames {
				continue
			}
			ink := uint32(theme.AxisZ)
			if off > 0 {
				ink = theme.Orange
			}
			d.ghost(l, g, d.pose(float64(f)), ink, uint8(104/max(off, -off)))
		}
	}
	for _, t := range d.tracks() {
		if t.Component != "world.transform" || t.Field != "position" {
			continue
		}
		var last axisPoint
		have := false
		for _, k := range t.Keys {
			pt, ok := projectKey(g, d.pose(float64(k.Frame)).Position)
			if ok && have {
				l.stroke(last, pt, 3, theme.Edge, 190)
				l.stroke(last, pt, 1.6, theme.Jade, 245)
			}
			last, have = pt, ok
		}
		for _, k := range t.Keys {
			pt, ok := projectKey(g, d.pose(float64(k.Frame)).Position)
			if !ok {
				continue
			}
			ink := uint32(theme.Bright)
			if k.Frame == d.frame {
				ink = theme.Orange
			}
			l.square(pt, 6, theme.Edge)
			l.square(pt, 4.5, ink)
		}
	}
	l.draw(&d.layer)
}

// Project the actual mesh for lightweight models. For a dense or unloaded
// mesh use the same oriented bounds as viewport selection.
func (d *clipDesk) ghost(l *axisLayer, g gizmoFrame, pose world.GlobalTransform, ink uint32, alpha uint8) {
	v := &d.e.view
	n := d.e.current()
	n.pose = pose
	if s := v.meshes.loaded[n.mesh.Mesh]; s != nil && s.ok {
		if mesh, ok := v.meshes.reg.Mesh(s.h); ok && mesh.IndexCount() > 0 && mesh.IndexCount() <= 3072 {
			for i := 0; i+2 < mesh.IndexCount(); i += 3 {
				var tri [3]axisPoint
				visible := true
				for j := range 3 {
					pos := vec(mesh.Position(int(mesh.Index(i + j))))
					for axis := range 3 {
						pos[axis] *= pose.Scale[axis]
					}
					tri[j], visible = projectKey(g, pose.Position.Add(pose.Rotation.Rotate(pos)))
					if !visible {
						break
					}
				}
				if visible {
					l.polygon(ink, alpha/2, tri[:]...)
				}
			}
			return
		}
	}
	b := v.solid(&n)
	for axis := range 3 {
		a, u, w := b.arms[axis], b.arms[(axis+1)%3], b.arms[(axis+2)%3]
		for _, side := range []float32{-1, 1} {
			c := b.mid.Add(a.Mul(side))
			var face [4]axisPoint
			ok := true
			for i, pt := range []vec{c.Sub(u).Sub(w), c.Add(u).Sub(w), c.Add(u).Add(w), c.Sub(u).Add(w)} {
				face[i], ok = projectKey(g, pt)
				if !ok {
					break
				}
			}
			if !ok {
				continue
			}
			l.polygon(ink, alpha/4, face[:]...)
			for i := range 4 {
				l.stroke(face[i], face[(i+1)%4], 1, ink, alpha)
			}
		}
	}
}

func (d *clipDesk) intersection(pt image.Point) (vec, bool) {
	v := &d.e.view
	eye, ray := v.ray(d.e.viewRect(d.e.size), pt)
	normal := []vec{v.forward(), {0, 1, 0}, {0, 0, 1}, {1, 0, 0}}[d.plane]
	denom := normal.Dot(ray)
	if math.Abs(float64(denom)) < 1e-5 {
		return vec{}, false
	}
	dist := normal.Dot(d.anchor.Sub(eye)) / denom
	return eye.Add(ray.Mul(dist)), dist > 0
}

func (d *clipDesk) stroke(pt image.Point, first bool) {
	d.pause()
	if first {
		d.scrubbing, d.dragging, d.moved = pt.In(d.s.scrub), false, false
		d.s.problem = ""
	}
	if d.scrubbing {
		r := d.s.scrub
		w := max(1, r.Dx()-10)
		d.seek(((pt.X-r.Min.X-5)*(d.clip.Frames-1) + w/2) / w)
		return
	}
	if first {
		g := d.projection(d.e.viewRect(d.e.size))
		best := float32(11 * 11)
		for i, t := range d.tracks() {
			if t.Component != "world.transform" || t.Field != "position" {
				continue
			}
			for _, k := range t.Keys {
				pos := d.pose(float64(k.Frame)).Position
				screen, ok := projectKey(g, pos)
				if dist := screen.Sub(axisAt(pt)).LenSqr(); ok && (dist < best || dist == best && k.Frame == d.frame) {
					best, d.active, d.anchor, d.dragging = dist, i, pos, true
					d.seek(k.Frame)
				}
			}
		}
		if d.dragging {
			pos, ok := d.intersection(pt)
			if !ok {
				d.dragging = false
				d.s.problem = "Choose a drag plane facing the camera."
				return
			}
			d.offset = d.anchor.Sub(pos)
		}
		return
	}
	if !d.dragging {
		return
	}
	pos, ok := d.intersection(pt)
	if !ok {
		return
	}
	pos = pos.Add(d.offset)
	if r := d.edit.roots[0]; r.parented {
		pose := d.pose(float64(d.frame))
		pose.Position = pos
		local, _, err := world.KeepWorld(r.parent, pose)
		if err != nil {
			d.s.problem = sentence(err)
			return
		}
		pos = local.Position
	}
	if err := d.setKey(world.AppendJSONValue(nil, core.Vec3Value(pos)), d.moved); err != nil {
		d.s.problem = sentence(err)
		return
	}
	d.moved = true
}
