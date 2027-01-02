//go:build agentapi

package agentapi

import (
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// keepWorld returns the field writes that keep entity id where it is in
// the world once it is under parent (the nil UUID for a root), and a
// shear_residual warning when the new local transform cannot hold the
// placement exactly (world.KeepWorld). It reads the transforms as they are
// now, before the parent changes, except for the entities in kept: those
// that earlier commands of the batch reparented this way, whose writes are
// still to come. It adds its own.
func keepWorld(e Entities, id, parent uuid.UUID, kept map[uuid.UUID]world.Transform) ([]core.Command, []agent.Warning, error) {
	w, ok, err := placement(e, id, kept)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, core.Codef(core.CodeInvalid, "keep_world: entity %s has no world.transform", id)
	}
	pg := world.IdentityGlobal()
	if parent != (uuid.UUID{}) {
		g, ok, err := placement(e, parent, kept)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			pg = g
		}
	}
	local, res, err := world.KeepWorld(pg, w)
	if err != nil {
		return nil, nil, err
	}
	kept[id] = local
	var sets []core.Command
	for f := core.FieldID(1); f <= 3; f++ { // position, rotation, scale
		v, _ := local.GetField(f)
		sets = append(sets, core.SetField(id, world.TransformComponentID, f, v))
	}
	var warns []agent.Warning
	for _, x := range (world.Reparent{Entity: id, Parent: parent, Local: local, ShearResidual: res}).Warnings() {
		warns = append(warns, agent.Warning{Code: x.Code, Entity: x.Entity, Size: x.Size, Detail: x.Detail})
	}
	return sets, warns, nil
}

// placement returns an entity's world placement from the world.transform
// chain, as propagation computes it (world.Compose): an ancestor without
// a world.transform ends the chain. The transforms in kept stand in for
// those of the store. It reports false for an entity without one.
func placement(e Entities, id uuid.UUID, kept map[uuid.UUID]world.Transform) (world.GlobalTransform, bool, error) {
	var chain []world.Transform
	for a := id; a != (uuid.UUID{}) && len(chain) <= e.Len(); a = e.Parent(a) {
		if !slices.Contains(e.Components(a), world.TransformComponentID) {
			break
		}
		if tr, ok := kept[a]; ok {
			chain = append(chain, tr)
			continue
		}
		var tr world.Transform
		for f := core.FieldID(1); f <= 3; f++ {
			v, err := e.ReadField(core.FieldRef{Entity: a, Component: world.TransformComponentID, Field: f})
			if err != nil {
				return world.GlobalTransform{}, false, err
			}
			if err := tr.SetField(f, v); err != nil {
				return world.GlobalTransform{}, false, err
			}
		}
		chain = append(chain, tr)
	}
	if len(chain) == 0 {
		return world.GlobalTransform{}, false, nil
	}
	top := chain[len(chain)-1]
	g := world.GlobalTransform{Position: top.Position, Rotation: top.Rotation, Scale: top.Scale}
	for i := len(chain) - 2; i >= 0; i-- {
		g = world.Compose(g, chain[i])
	}
	return g, true, nil
}
