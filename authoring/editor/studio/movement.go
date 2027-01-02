package studio

import (
	"fmt"
	"image"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func (e *studio) paintMovement(p painter, dock image.Rectangle, y int, id uuid.UUID) {
	st := e.store()
	obj, ok := st.Lookup(id)
	if !ok {
		return
	}
	current := map2d.GetMovement(st, obj)
	left, right := dock.Min.X+pad, dock.Max.X-pad
	p.button(image.Rect(left, y, right, y+ctlH), action{label: "Back to route"}, button{field: "movement/back", do: func() { e.movementFor = uuid.UUID{} }})
	y = p.heading(dock, y+ctlH+8, "Movement profile", "60 Hz")
	change := func(m map2d.Movement) error {
		if e.play != nil || e.conflict != nil || e.current().id != id {
			return nil
		}
		if err := map2d.SetMovement(e.scene.Document, id, m); err != nil {
			return err
		}
		e.status = "Edited movement    /    " + e.current().name
		e.refresh(id)
		e.remember()
		return nil
	}
	apply := func(m map2d.Movement) {
		if err := change(m); err != nil {
			e.fail(err)
		}
	}
	for _, f := range current.Schema().Fields {
		label, step := "", float32(1)
		switch f.Name {
		case "speed":
			label, step = "Run speed", .5
		case "jump_speed":
			label, step = "Take-off", .5
		case "gravity":
			label = "Gravity"
		case "max_fall":
			label = "Fall limit"
		}
		old, _ := current.GetField(f.ID)
		value := old.Float32()
		y = p.pair(left, right, y, label, fmt.Sprintf("%g–%g %s", f.Min, f.Max, f.Unit), theme.Soft)
		var pair [2]button
		for j, dir := range []int{-1, 1} {
			v := min(float32(f.Max), max(float32(f.Min), value+step*float32(dir)))
			pair[j] = button{field: "movement/" + f.Name, step: dir, disabled: v == value, do: func() {
				m := current
				if err := m.SetField(f.ID, core.Float32Value(v)); err != nil {
					e.fail(err)
					return
				}
				apply(m)
			}}
		}
		p.stepNumber(image.Rect(left, y, right, y+ctlH), "", fmt.Sprintf("%g %s", value, f.Unit), theme.Jade, &pair, number{name: label, unit: f.Unit,
			now: float64(value), lo: f.Min, hi: f.Max, set: func(v float64) error {
				m := current
				if err := m.SetField(f.ID, core.Float32Value(float32(v))); err != nil {
					return err
				}
				return change(m)
			}})
		y += ctlH + 8
	}
	p.button(image.Rect(left, y, right, y+ctlH), action{label: "Reset to defaults", off: current == map2d.DefaultMovement()}, button{field: "movement/reset", do: func() { apply(map2d.DefaultMovement()) }})
}
