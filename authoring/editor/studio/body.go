package studio

import (
	"fmt"
	"image"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const bodyColor = 0x8b9bf5

// A body takes its shape from the tile. Keep the collider and its mask
// intact when switching between dynamic and static motion.
func (e *studio) paintBody(p painter, dock image.Rectangle, y int, n node) int {
	st := e.store()
	obj, ok := st.Lookup(n.id)
	if !ok {
		return y
	}
	col, ok := st.Get(obj, physics.ColliderComponentID).(*physics.Collider)
	if !ok {
		return y
	}
	off := !n.dynamic && (n.oneWay || col.Motion == physics.MotionKinematic || st.Has(obj, world.ParentComponentID))
	r := image.Rect(dock.Min.X+pad, y, dock.Max.X-pad, y+34)
	const label = "Dynamic body"
	ink := uint32(theme.Bright)
	if off {
		ink = theme.Quiet
	}
	p.text(image.Rect(r.Min.X, y, r.Max.X-48, r.Max.Y), label, theme.Small, ink, true)
	p.switchControl(r, button{name: label, selected: n.dynamic, field: "body/dynamic", disabled: off, do: func() {
		if e.play != nil || e.conflict != nil || !e.flat || e.layout != nil || e.current().id != n.id {
			return
		}
		st := e.store()
		obj, ok := st.Lookup(n.id)
		if !ok {
			return
		}
		body := map2d.GetBody(st, obj)
		body.Dynamic = !body.Dynamic
		if err := map2d.SetBody(e.scene.Document, n.id, body); err != nil {
			e.fail(err)
			return
		}
		e.status = "Solid tile"
		if body.Dynamic {
			e.status = "Dynamic body    /    Play to test gravity and collisions"
		}
		e.fieldTop = 0
		e.refresh(n.id)
		e.remember()
	}})
	return r.Max.Y + 4
}

// Short labels leave room for values and both steppers at 960 logical points.
func (r fieldRow) label() string {
	if r.f.Component == map2d.BodyComponentID {
		switch r.name() {
		case "mass":
			return "Mass"
		case "velocity_x":
			return "Speed X"
		case "velocity_y":
			return "Speed Y"
		case "restitution":
			return "Bounce"
		case "fixed_rotation":
			return "Lock spin"
		case "angular_velocity":
			return "Spin"
		}
	}
	name := fieldLabel(r.component, &r.f.Schema)
	switch r.f.Schema.Kind {
	case core.KindVec2, core.KindVec3, core.KindVec4:
		name += " " + "XYZW"[r.f.Lane:r.f.Lane+1]
	}
	return name
}

// A running body belongs to the simulation. The authored initial velocity
// and the current velocity can differ from the first tick onward.
func (e *studio) paintLiveBody(p painter, dock image.Rectangle, y int, n node) {
	b, ok := e.route.Body(n.id)
	if !ok {
		return
	}
	state := "Awake"
	if b.Sleeping {
		state = "Sleeping"
	}
	y = p.section(dock, y, "Dynamic body", state)
	x, z := dock.Min.X+pad, dock.Max.X-pad
	row := func(label string, value float32, unit string) {
		y = p.pair(x, z, y, label, fmt.Sprintf("%.2f %s", value, unit), theme.Bright)
	}
	row("Mass", b.Mass, "kg")
	row("X velocity", b.Velocity[0], "m/s")
	row("Y velocity", b.Velocity[1], "m/s")
	row("Spin", b.AngularVelocity, "rad/s")
}
