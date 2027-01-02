package studio

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// commonProblems are the mistakes that Studio can put right by itself.
func (e *studio) commonProblems() []problem {
	st, ok := world.StoreOf(e.scene.Document.World())
	if !ok {
		return nil
	}
	var list []problem
	var cameras, suns []uuid.UUID
	for i := range st.Len() {
		obj := st.At(i)
		id := st.ID(obj)
		if st.Has(obj, gfx.CameraComponentID) {
			cameras = append(cameras, id)
		}
		if st.Has(obj, gfx.SunComponentID) {
			suns = append(suns, id)
		}
		if st.Has(obj, physics.RigidBodyComponentID) && !st.Has(obj, physics.ColliderComponentID) && len(list) < maxProblems {
			list = append(list, problem{key: id.String() + "/collider", where: storeName(st, obj), text: "It has a body but no collider, so it touches nothing.", open: e.toObject(id),
				how: "Add a collider", fix: func() {
					e.fixObjects("Add collider", []uuid.UUID{id}, func(w entityEdit) {
						if n, ok := e.find(id); ok && n.mesh.Mesh != (uuid.UUID{}) {
							w.collide(e.fit(n, true))
						} else if !w.has("physics.collider") {
							w.put(e.newPart("physics.collider"))
						}
					})
				}})
		}
	}
	extra := func(ids []uuid.UUID, what, component string) {
		if len(ids) < 2 {
			return
		}
		first, _ := st.Lookup(ids[0])
		name := storeName(st, first)
		// The objects stay: only what makes them a camera or a sun goes.
		list = append(list, problem{key: "extra/" + component, where: "Scene", label: true, warn: true, open: e.toObject(ids[1]),
			text: fmt.Sprintf("There are %d %ss. The game uses only the first one, %s.", len(ids), what, name),
			how:  "Keep only the " + what + " of " + name, fix: func() {
				e.fixObjects("Keep one "+what, ids[1:], func(w entityEdit) { w.drop(component) })
			}})
	}
	extra(cameras, "camera", "gfx.camera")
	extra(suns, "sun", "gfx.sun")
	return list
}

func (e *studio) canFix() error {
	switch {
	case e.running() || e.design.live != nil:
		return errors.New("stop Play first")
	case e.program != nil:
		return errors.New("this scene comes from code")
	case e.conflict != nil || e.recording != nil || e.panelOpen || e.compare.run != nil || e.char.on || e.design.on:
		return errors.New("finish what is open first")
	}
	return nil
}

// fixObjects changes the components of some objects in one undo step.
func (e *studio) fixObjects(label string, ids []uuid.UUID, fn func(entityEdit)) {
	err := e.canFix()
	for _, id := range ids {
		if err == nil {
			_, err = e.editableObject(id)
		}
	}
	d := e.scene.Document
	if err == nil {
		var entities []world.SceneEntity
		if entities, err = d.Capture(ids); err == nil {
			for _, id := range ids {
				fn(entityParts(entities, id))
			}
			err = d.Replace(label, ids, entities)
		}
	}
	e.fixed(label, ids[0], err)
}

// clearLink empties a field that points to an object that is gone.
func (e *studio) clearLink(id uuid.UUID, r reference) func() {
	return func() {
		label := "Clear " + strings.ToLower(fieldTitle(r.ct, r.field))
		err := e.canFix()
		if err == nil {
			_, err = e.editableObject(id)
		}
		if err == nil {
			err = e.scene.Document.Edit(label, core.SetField(id, r.ct.ID(), r.field.ID, core.UUIDValue(uuid.UUID{})))
		}
		e.fixed(label, id, err)
	}
}

func (e *studio) fixed(label string, id uuid.UUID, err error) {
	e.drag, e.group = nil, nil
	e.status = "Fixed    /    " + label + "    /    Ctrl+Z to undo"
	if err != nil {
		e.fail(err)
	}
	e.refresh(id)
	e.remember()
	e.redraw()
}

// paintFix draws the Fix button of a problem's row, and returns where the
// room for the text ends.
func (e *studio) paintFix(p painter, r image.Rectangle, x1 int, it problem) int {
	if it.fix == nil || e.canFix() != nil {
		return x1
	}
	at := image.Rect(x1-max(44, p.width("Fix", theme.Small, true)+20), r.Min.Y+1, x1, r.Max.Y-1)
	c := uint32(theme.Raised)
	if p.over(at) {
		c = theme.Steel
	}
	p.box(at, 4, c, theme.Bevel)
	p.put(at, "Fix", theme.Small, theme.Bright, true, alignMid)
	p.register(at, button{name: "Fix: " + it.how, field: "output/problem/" + it.key + "/fix", tip: it.how + "\nOne step in the undo history.", do: it.fix})
	return at.Min.X - 4
}
