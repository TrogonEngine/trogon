package studio

import (
	"fmt"
	"image"
	"math"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// impostorAt is the distance at which an object covers fewer pixels than
// one picture of its impostor has, on a screen 1080 pixels high.
func impostorAt(n node, half vec) float32 {
	s := n.pose.Scale
	size := 2 * vec{half[0] * s[0], half[1] * s[1], half[2] * s[2]}.Len()
	return max(5, 5*float32(math.Ceil(float64(size*7.5/5))))
}

// impostorStep moves a distance to the next round number: 5 m apart up to
// 100 m, 25 m up to a kilometre, then 100 m.
func impostorStep(d float32, up bool) float32 {
	step := float32(5)
	switch {
	case d > 1000 || up && d == 1000:
		step = 100
	case d > 100 || up && d == 100:
		step = 25
	}
	if up {
		return (float32(math.Floor(float64(d/step))) + 1) * step
	}
	return max(5, (float32(math.Ceil(float64(d/step)))-1)*step)
}

func (e *studio) editsImpostor(id uuid.UUID) bool {
	return e.play == nil && e.conflict == nil && e.subject().id == id
}

// setImpostor adds the picture that stands in for the selected mesh from
// afar, or removes it.
func (e *studio) setImpostor(id uuid.UUID, on bool) {
	if !e.editsImpostor(id) {
		return
	}
	d := e.scene.Document
	ct, _ := e.store().Types().ByID(gfx.SceneImpostorComponentID)
	entities, err := d.Capture([]uuid.UUID{id})
	if err != nil {
		e.fail(err)
		return
	}
	n := e.subject()
	comps := slices.DeleteFunc(entities[0].Components, func(c world.SceneComponent) bool { return c.Name == ct.Name() })
	label := "Remove impostor"
	if on {
		label = "Make impostor"
		at := impostorAt(n, e.view.meshes.get(n.mesh.Mesh).half)
		comps = append(comps, world.SceneComponent{Name: ct.Name(), Fields: []world.SceneField{{ID: 1, Value: core.Float32Value(at)}}})
	}
	entities[0].Components = comps
	if err := d.Replace(label, []uuid.UUID{id}, entities); err != nil {
		e.fail(err)
		return
	}
	e.impostorEdited(id, label)
}

func (e *studio) moveImpostor(id uuid.UUID, d float32) {
	if err := e.setImpostorDistance(id, d); err != nil {
		e.fail(err)
	}
}

func (e *studio) setImpostorDistance(id uuid.UUID, d float32) error {
	if !e.editsImpostor(id) {
		return nil
	}
	if err := e.scene.Document.Edit("Set impostor distance", core.SetField(id, gfx.SceneImpostorComponentID, 1, core.Float32Value(d))); err != nil {
		return err
	}
	e.impostorEdited(id, "Impostor distance")
	return nil
}

func (e *studio) impostorEdited(id uuid.UUID, label string) {
	e.refresh(id)
	e.remember()
	e.redraw()
	e.status = label
	if at := e.current().impostor; at > 0 {
		e.status = fmt.Sprintf("%s    /    Move the camera beyond %g m to see the picture", label, at)
	}
}

func (e *studio) paintImpostor(p painter, dock image.Rectangle, y int, n node) {
	if e.flat || !e.editsImpostor(n.id) || len(e.group) > 1 || n.key != "" || n.mesh.Mesh == (uuid.UUID{}) {
		return
	}
	if _, ok := e.store().Types().ByID(gfx.SceneImpostorComponentID); !ok {
		return // the host does not draw scenes
	}
	row := image.Rect(dock.Min.X+pad, y, dock.Max.X-pad, y+ctlH)
	if n.impostor == 0 {
		if row.Max.Y <= dock.Max.Y {
			p.button(row, action{label: "Make impostor"}, button{field: "impostor/make", do: func() { e.setImpostor(n.id, true) }})
		}
		return
	}
	if row.Max.Y+4+ctlH > dock.Max.Y {
		return
	}
	p.stepNumber(row, "", fmt.Sprintf("Impostor > %g m", n.impostor), theme.Soft, &[2]button{
		{name: "impostor distance", field: "impostor/nearer", do: func() { e.moveImpostor(n.id, impostorStep(n.impostor, false)) }},
		{name: "impostor distance", field: "impostor/farther", do: func() { e.moveImpostor(n.id, impostorStep(n.impostor, true)) }},
	}, number{field: "impostor/distance", label: "Impostor >", unit: "m", now: float64(n.impostor), lo: 5, hi: endless,
		set: func(v float64) error { return e.setImpostorDistance(n.id, float32(v)) }})
	p.button(row.Add(image.Pt(0, ctlH+4)), action{label: "Remove impostor"}, button{field: "impostor/remove", do: func() { e.setImpostor(n.id, false) }})
}
