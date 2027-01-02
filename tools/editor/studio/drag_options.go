package studio

import (
	"errors"
	"math"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Snapping has these steps for turns and scales. Moves use the grid.
const (
	scaleStep = .1
)

// turnStep is how far a turn goes at once while snapping is on, in radians.
func (e *studio) turnStep() float64 { return float64(max(1, e.options().TurnDegrees)) * math.Pi / 180 }

// snapping reports whether the current drag lands on steps. Ctrl turns the
// setting around for as long as it is held.
func (e *studio) snapping() bool { return e.tools().GridSnap != (e.drag != nil && e.ctrl) }

// snapHint says what Ctrl does during a drag.
func (e *studio) snapHint() string {
	if e.tools().GridSnap {
		return "    /    Ctrl turns snapping off"
	}
	return "    /    Ctrl turns snapping on"
}

// redrag shows a drag again after Ctrl went down or up.
func (e *studio) redrag() {
	if d := e.drag; d != nil && d.field == nil && d.dock == nil && d.box == nil && e.pendingPick == nil {
		e.dragTo(e.mouse, e.size)
	}
}

func snapFactor(factor float32) float32 {
	return max(1, float32(math.Round(float64(factor)/scaleStep))) * scaleStep
}

// stretch scales the selection along one axis of each object, and moves the
// objects apart along the handle.
func (t *transformEdit) stretch(nodes []node, g gizmoFrame, lane int, factor float32) error {
	axis := g.axes[lane]
	for i := range t.roots {
		r := &t.roots[i]
		along := r.pose.Position.Sub(g.pivot).Dot(axis)
		if err := r.shift(axis.Mul(along * (factor - 1))); err != nil {
			return err
		}
		r.to.Scale[lane] = r.from.Scale[lane] * factor
		if x := float64(r.to.Scale[lane]); math.IsNaN(x) || math.IsInf(x, 0) {
			return errors.New("non-finite transform")
		}
	}
	t.show(nodes)
	return nil
}

// shift moves a root by a way in the world.
func (r *transformRoot) shift(by vec) error {
	r.to = r.from
	if by == (vec{}) {
		return nil
	}
	pose := r.pose
	pose.Position = pose.Position.Add(by)
	if r.parented {
		local, _, err := world.KeepWorld(r.parent, pose)
		if err != nil {
			return err
		}
		pose.Position = local.Position
	}
	r.to.Position = pose.Position
	return nil
}

// leaveOriginals starts a drag that makes a copy. The nodes that the drag
// moves stand for the copy, so put others where the originals stay.
func (e *studio) leaveOriginals(d *transformDrag) error {
	if err := e.canEditObjects(); err != nil {
		return err
	}
	_, _, sun, land := e.withParts(e.selection())
	switch {
	case sun:
		return errors.New("a scene has one sun")
	case land:
		return errors.New("a scene has one terrain")
	}
	ids := make(map[uuid.UUID]uuid.UUID, len(d.edit.order))
	for _, p := range d.edit.order {
		ids[p.id] = uuid.NewV7()
	}
	stay := len(e.nodes)
	for _, n := range e.nodes {
		if id, ok := ids[n.id]; ok {
			n.id = id
			if parent, ok := ids[n.parent]; ok {
				n.parent = parent
			}
			e.nodes = append(e.nodes, n)
		}
	}
	e.index(stay)
	d.left = true
	return nil
}

// releaseCopy adds the copies where the drag left them, as one undo step,
// and returns the one to select.
func (e *studio) releaseCopy(t *transformEdit, id uuid.UUID) (uuid.UUID, error) {
	e.refresh(id) // the store still has the originals where they were
	doc := e.scene.Document
	if doc.Revision() != t.revision || e.play != nil || e.conflict != nil {
		return id, errors.New("scene changed during transform")
	}
	moved := false
	for _, r := range t.roots {
		moved = moved || r.to != r.from
	}
	if !moved {
		e.status = "No copy    /    The object did not move"
		return id, nil
	}
	picked := e.selection()
	ids, _, _, _ := e.withParts(picked)
	entities, err := doc.Capture(ids)
	if err != nil {
		return id, err
	}
	sc := world.Scene{Entities: entities}
	fresh, err := sc.RemintChecked(uuid.NewV7, nil)
	if err != nil {
		return id, err
	}
	name := e.freeNames()
	for _, r := range t.roots {
		n, _ := e.find(r.id)
		parts := entityParts(sc.Entities, fresh[r.id])
		parts.transform(&r.from, r.to)
		parts.set("world.name", 1, core.TextValue(core.MustText(name(n.name))))
	}
	if err := doc.Insert("Duplicate", doc, sc.Entities); err != nil {
		return id, err
	}
	e.group = slices.Clone(e.group)
	for i, old := range e.group {
		e.group[i] = fresh[old]
	}
	e.status = "Made a copy    /    Ctrl+Z removes it"
	return fresh[id], nil
}
