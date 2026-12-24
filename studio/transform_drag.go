package studio

import (
	"fmt"
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

type transformDrag struct {
	edit           *transformEdit
	frame          gizmoFrame
	handle         transformHandle
	start          image.Point
	normal, anchor vec
	edgeOn         bool
	copy, left     bool // Alt or Shift makes a copy; left once the originals have their place
	err            error
}

// intersect maps the pointer back onto the original constraint plane.
// An axis uses the plane containing that axis and facing the eye most closely.
func (d *transformDrag) intersect(v *viewport, pt image.Point) (vec, bool) {
	eye, dir := v.ray(d.frame.viewport, pt)
	denom := dir.Dot(d.normal)
	if math.Abs(float64(denom)) < 1e-5 {
		return vec{}, false
	}
	t := d.frame.pivot.Sub(eye).Dot(d.normal) / denom
	return eye.Add(dir.Mul(t)), t > 0
}

func (e *studio) beginTransform(frame gizmoFrame, h transformHandle, pt image.Point) {
	edit, err := e.transformSelection()
	if err != nil {
		e.fail(err)
		return
	}
	d := &transformDrag{frame: frame, handle: h, start: pt, edit: edit, copy: e.alt || e.access.shift, normal: frame.axes[h.axis]}
	towardEye := e.view.eye().Sub(frame.pivot).Normalize()
	if h.kind == axisHandle || h.kind == stretchHandle {
		d.normal = towardEye.Sub(d.normal.Mul(towardEye.Dot(d.normal))).Normalize()
	}
	d.edgeOn = h.kind == ringHandle && math.Abs(float64(towardEye.Dot(d.normal))) < .12
	if h.kind != uniformHandle && !d.edgeOn {
		var ok bool
		d.anchor, ok = d.intersect(&e.view, pt)
		if !ok {
			e.status = "Orbit to see this handle"
			return
		}
	}
	e.drag = &drag{id: e.current().id, transform: d}
}

func (e *studio) dragTransform(d *transformDrag, pt, size image.Point) {
	h, g := d.handle, d.frame
	d.err = nil
	if g.viewport != e.viewRect(size) || d.edit.revision != e.scene.Document.Revision() || !e.editable3D() {
		e.cancelDrag()
		e.status = "Transform cancelled    /    View or scene changed"
		return
	}
	var delta vec
	q, scale := mgl32.QuatIdent(), float32(1)
	label := h.String()
	if d.copy {
		if !d.left {
			if err := e.leaveOriginals(d); err != nil {
				e.cancelDrag()
				e.fail(err)
				return
			}
		}
		label = "Copy    /    " + label
	}
	if pt != d.start {
		var at vec
		if h.kind != uniformHandle && !d.edgeOn {
			var ok bool
			at, ok = d.intersect(&e.view, pt)
			if !ok {
				d.err = fmt.Errorf("pointer outside transform plane")
				e.status = d.err.Error()
				e.redraw()
				return
			}
		}
		switch h.kind {
		case axisHandle, planeHandle:
			for i, a := range g.axes {
				if (i == h.axis) != (h.kind == axisHandle) {
					continue
				}
				diff := at.Sub(d.anchor).Dot(a)
				if e.snapping() {
					base := g.pivot.Dot(a)
					diff = e.snap(base+diff) - base
				}
				delta = delta.Add(a.Mul(diff))
			}
			label += fmt.Sprintf("    /    Δ %.2f, %.2f, %.2f m", delta[0], delta[1], delta[2])
		case ringHandle:
			var angle float64
			if d.edgeOn {
				// An edge-on circle collapses to a line. Use pointer travel
				// along its projected tangent instead of dividing by zero.
				tangent := g.inverse.Rotate(d.normal.Cross(g.eye.Sub(g.pivot)).Normalize())
				p := pt.Sub(d.start)
				angle = float64(float32(p.X)*tangent[0]-float32(p.Y)*tangent[1]) / 82
			} else {
				a, b := d.anchor.Sub(g.pivot), at.Sub(g.pivot)
				angle = math.Atan2(float64(d.normal.Dot(a.Cross(b))), float64(a.Dot(b)))
			}
			if e.snapping() {
				angle = math.Round(angle/turnStep) * turnStep
			}
			q = mgl32.QuatRotate(float32(angle), d.normal)
			label += fmt.Sprintf("    /    %.1f°", angle*180/math.Pi)
		case stretchHandle:
			a := g.axes[h.axis]
			scale = max(.01, at.Sub(g.pivot).Dot(a)/d.anchor.Sub(g.pivot).Dot(a))
			if e.snapping() {
				scale = snapFactor(scale)
			}
			label += fmt.Sprintf("    /    %.2f×", scale)
		case uniformHandle:
			p := pt.Sub(d.start)
			scale = float32(math.Exp2(max(-10, min(10, float64(p.X-p.Y)/104))))
			if e.snapping() {
				scale = snapFactor(scale)
			}
			label += fmt.Sprintf("    /    %.3f×", scale)
		}
	}
	if h.kind == stretchHandle {
		d.err = d.edit.stretch(e.nodes, g, h.axis, scale)
	} else {
		d.err = d.edit.preview(e.nodes, g.pivot, delta, q, scale)
	}
	if d.err != nil {
		e.status = d.err.Error()
	} else {
		e.status = label + e.snapHint() + "    /    Esc cancels"
	}
	e.redraw()
}
