package studio

import (
	"image"
	"math"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// While the right button is held over the 3D view, these keys move it. The
// first one turns the look into a flight: from there the mouse turns the
// head instead of going around the focus. Only a held key asks for frames.
var flyKeys = map[platform.Key]uint8{
	platform.KeyW: flyAhead, platform.KeyS: flyBack, platform.KeyA: flyLeft,
	platform.KeyD: flyRight, platform.KeyE: flyUp, platform.KeyQ: flyDown,
}

const (
	flyAhead uint8 = 1 << iota
	flyBack
	flyLeft
	flyRight
	flyUp
	flyDown
)

// A flight is the part of a lookDrag that the keys drive.
type flight struct {
	on   bool
	keys uint8
	last time.Time // of the last step, zero before the first one
}

// flyKey takes the press of a key while the right button is held, and Esc.
func (e *studio) flyKey(key platform.Key, ctrl bool) bool {
	bit := flyKeys[key]
	if bit&e.landed != 0 && !ctrl {
		return true // still down from a flight that is over
	}
	d := e.look
	if d == nil || d.button != platform.MouseRight || e.flat || !e.canLook() {
		return false
	}
	if key == platform.KeyEscape {
		e.endFlight()
		return true
	}
	if bit == 0 || ctrl {
		return false
	}
	d.fly.on, d.fly.keys = true, d.fly.keys|bit
	// The release is not a click now, and Shift means faster, not pan.
	d.moved, d.pan = true, false
	return true
}

// flyRelease takes the release of a key.
func (e *studio) flyRelease(key platform.Key) {
	bit := flyKeys[key]
	e.landed &^= bit
	if d := e.look; d != nil {
		if d.fly.keys &^= bit; d.fly.keys == 0 {
			d.fly.last = time.Time{}
		}
	}
}

// endFlight ends the look. Keys that are still down do nothing until they
// come up: S would pick the scale tool.
func (e *studio) endFlight() {
	if d := e.look; d != nil {
		e.landed = d.fly.keys
		e.look = nil
	}
}

// stepFly moves the view for the time since the last frame.
func (e *studio) stepFly(now time.Time) {
	d := e.look
	if d == nil || d.fly.keys == 0 {
		return
	}
	if e.flat || !e.canLook() {
		e.endFlight()
		return
	}
	dt := float32(1. / 60)
	if !d.fly.last.IsZero() {
		dt = min(.1, float32(now.Sub(d.fly.last).Seconds()))
	}
	d.fly.last = now
	if dt <= 0 {
		return
	}
	pull := func(plus, minus uint8) (v float32) {
		if d.fly.keys&plus != 0 {
			v++
		}
		if d.fly.keys&minus != 0 {
			v--
		}
		return v
	}
	way := vec{pull(flyRight, flyLeft), pull(flyUp, flyDown), pull(flyAhead, flyBack)}
	if way == (vec{}) {
		return
	}
	if e.access.shift {
		dt *= 4
	}
	e.view.fly(way.Mul(dt))
	e.redraw()
}

// fly moves the view right, up and ahead, by seconds of flight. It is faster
// the farther the view stands from its focus, like the scene it shows.
func (v *viewport) fly(by vec) {
	speed := max(2, v.distance)
	q := v.rotation()
	if v.ortho {
		// Going ahead changes nothing without perspective, so it zooms.
		v.focus = v.focus.Add(q.Rotate(vec{by[0], by[1], 0}).Mul(speed))
		v.distance = max(1, min(max(100, v.distance), v.distance*float32(math.Exp(-float64(by[2])))))
		return
	}
	v.focus = v.focus.Add(q.Rotate(vec{by[0], 0, -by[2]}).Add(vec{0, by[1], 0}).Mul(speed))
	// The eye stays over the ground; take the focus along.
	eye := v.farEye()
	v.focus = v.focus.Add(v.above(eye, 1).Sub(eye))
}

// turnHead turns the view around its eye.
func (v *viewport) turnHead(yaw, pitch float32) {
	if v.ortho {
		v.turn(yaw, pitch)
		return
	}
	eye := v.farEye()
	v.turn(yaw, pitch)
	v.focus = v.focus.Add(eye.Sub(v.farEye()))
}

// zoomAt zooms and keeps what is under pt there.
func (e *studio) zoomAt(pt image.Point, in bool) {
	r := e.viewRect(e.size)
	at := e.plane(r, pt)
	if !e.flat {
		at = e.under3D(r, pt)
	}
	before := e.view.distance
	e.zoom(in)
	e.view.focus = at.Add(e.view.focus.Sub(at).Mul(e.view.distance / before))
}

// under3D is the object, the ground or else the empty space under pt. Any
// place on the ray stays under the pointer in a zoom; this one says where
// the zoom leads.
func (e *studio) under3D(r image.Rectangle, pt image.Point) vec {
	v := &e.view
	eye, dir := v.ray(r, pt)
	_, back := v.optics()
	along := dir.Dot(v.forward())
	middle := back / along // where the ray passes the focus
	t := middle
	if i := v.pick(e.nodes, r, pt); i >= 0 {
		lo, hi := v.bounds(&e.nodes[i])
		t = 0
		for k := range 3 {
			if math.Abs(float64(dir[k])) > 1e-6 {
				t = max(t, min((lo[k]-eye[k])/dir[k], (hi[k]-eye[k])/dir[k]))
			}
		}
	} else if p, ok := e.floorAt(r, pt); ok {
		t = p.Sub(eye).Dot(dir) / dir.Dot(dir)
	}
	// Do not leap towards the horizon, nor stop at what is at the nose.
	t = max(middle-.9*v.distance/along, min(middle+2*v.distance/along, t))
	return eye.Add(dir.Mul(t))
}
