package scene3d

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

type TransformMode string

const (
	Translate TransformMode = "move"
	Rotate    TransformMode = "rotate"
	Scale     TransformMode = "scale"
)

type gizmo struct {
	mode            TransformMode
	target, handles *Object
	axes            map[*Object]int
	drag            *Drag
	axis            int
	start           Vec2
	scale           Vec3
	rotation        mgl32.Quat
}

// TransformControls attaches the three handles to a mesh. Drag a handle to
// edit one axis or the selected mesh for a free edit. Pass nil to detach.
func (a *App) TransformControls(o *Object, mode TransformMode) {
	if a.gizmo != nil {
		a.gizmo.handles.Remove()
		a.gizmo = nil
	}
	a.Invalidate()
	if o == nil || mode != Translate && mode != Rotate && mode != Scale {
		return
	}
	g := &gizmo{mode: mode, target: o, handles: Group("Transform"), axes: map[*Object]int{}}
	a.gizmo = g
	g.handles.CastShadow = false
	for j, color := range []uint32{0xe23d45, 0x1caa60, 0x237aff} {
		axis := Vec3{}
		axis[j] = 1
		m := Paint(color)
		m.Emissive = m.Base.Vec3().Mul(.4)
		add := func(geometry *Geometry, t float32) {
			h := Mesh(geometry, m)
			h.Position = axis.Mul(t)
			h.Rotation = mgl32.QuatBetweenVectors(Vec3{0, 1, 0}, axis)
			h.Name = "Axis " + string("XYZ"[j])
			g.axes[h] = j
			g.handles.Add(h)
		}
		if mode == Rotate {
			add(Torus(1, .028, 48, 8), 0)
		} else {
			add(Cylinder(.018, 1, 10), .5)
			if mode == Translate {
				add(Cone(.088, .23, 14), 1)
			} else {
				add(Box(.14, .14, .14), 1)
			}
		}
	}
	a.scene.Add(g.handles)
	a.updateHandles()
}

func (a *App) updateHandles() {
	g := a.gizmo
	if g == nil {
		return
	}
	c := &a.scene.Camera
	lo, hi, ok := g.target.Bounds()
	g.handles.Hidden = !ok
	if !ok {
		return
	}
	g.handles.Position = lo.Add(hi).Mul(.5)
	height := c.OrthoHeight
	if height <= 0 {
		height = 2 * c.Position.Sub(g.handles.Position).Len() * float32(math.Tan(float64(c.fov())*.5))
	}
	length := max(height*.18, hi.Sub(lo).Len()*.6)
	g.handles.Scale = Vec3{length, length, length}
	if g.mode != Translate {
		g.handles.Rotation = mgl32.Mat4ToQuat(g.target.world()).Normalize()
	}
}

func (a *App) beginTransform(x, y, aspect float32) bool {
	g := a.gizmo
	if g == nil {
		return false
	}
	h, ok := a.scene.Raycast(x, y, aspect)
	if !ok {
		return false
	}
	axis, handle := g.axes[h.Object]
	if !handle {
		if h.Object != g.target {
			return false
		}
		axis = -1
	}
	h.Object = g.target
	g.drag = a.scene.Camera.BeginDrag(h)
	g.axis, g.start, g.scale, g.rotation = axis, Vec2{x, y}, g.target.Scale, g.target.Rotation
	return g.drag != nil
}

func (a *App) moveTransform(x, y, aspect float32) bool {
	g := a.gizmo
	if g == nil || g.drag == nil {
		return false
	}
	var axis Vec3
	if g.axis >= 0 {
		axis[g.axis] = 1
	}
	d := Vec2{x, y}.Sub(g.start)
	switch g.mode {
	case Translate:
		g.drag.Move(&a.scene.Camera, x, y, aspect, axis)
	case Rotate:
		if g.axis < 0 {
			axis = Vec3{0, 1, 0}
		}
		g.target.Rotation = g.rotation.Mul(mgl32.QuatRotate((d[0]+d[1])*math.Pi, axis)).Normalize()
	case Scale:
		factor := float32(math.Exp(float64(max(-5, min(5, (d[0]+d[1])*1.7)))))
		for j, x := range g.scale {
			if g.axis < 0 || g.axis == j {
				g.target.Scale[j] = x * factor
			}
		}
	}
	a.updateHandles()
	a.Invalidate()
	return true
}

func (a *App) endTransform(cancel bool) bool {
	g := a.gizmo
	if g == nil || g.drag == nil {
		return false
	}
	if cancel {
		g.drag.Cancel()
		g.target.Scale, g.target.Rotation = g.scale, g.rotation
		a.updateHandles()
		a.Invalidate()
	}
	g.drag = nil
	return true
}
