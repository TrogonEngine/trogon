package document

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// PlayChanges is what a user chose to keep of a running copy of the scene.
type PlayChanges struct {
	Fields  []core.Command // new values for entities of the scene
	Spawned []uuid.UUID    // entities of the copy, which get new IDs
	Removed []uuid.UUID    // entities the copy no longer has
}

// CanKeep reports why a field cannot take a value from a running copy.
func (d *Document) CanKeep(ref core.FieldRef, v core.Value) error {
	st, _ := world.StoreOf(d.w)
	obj, ok := st.Lookup(ref.Entity)
	if !ok {
		return fmt.Errorf("the object is gone")
	}
	if isLocked(st, obj) {
		return fmt.Errorf("the object is locked")
	}
	if d.IsInstance(ref.Entity) {
		if was, ok := d.baseField(ref); !ok || prefabReference(was) || prefabReference(v) {
			return fmt.Errorf("the prefab decides this")
		}
	}
	return nil
}

// KeepPlay takes the chosen changes of a running copy into the scene, all of
// them as one undo step or none. A spawned entity needs its parent in the
// scene or among the chosen ones. It returns the new ID of each.
func (d *Document) KeepPlay(play world.Store, c PlayChanges) (map[uuid.UUID]uuid.UUID, error) {
	edit, _ := world.StoreOf(d.w)
	wanted := make(map[uuid.UUID]bool, len(c.Spawned))
	for _, id := range c.Spawned {
		if _, ok := edit.Lookup(id); ok {
			return nil, fmt.Errorf("already in edit scene: %s", id)
		}
		if _, ok := play.Lookup(id); !ok {
			return nil, fmt.Errorf("missing in play: %s", id)
		}
		wanted[id] = true
	}
	for id := range wanted {
		obj, _ := play.Lookup(id)
		if p, ok := play.Get(obj, world.ParentComponentID).(*world.Parent); ok && p.Entity != (uuid.UUID{}) && !wanted[p.Entity] {
			if _, ok := edit.Lookup(p.Entity); !ok || slices.Contains(c.Removed, p.Entity) {
				return nil, fmt.Errorf("keep parent %s as well", p.Entity)
			}
		}
	}
	batch := &core.Batch{Label: "Keep changes from Play", Author: core.Author{Kind: core.AuthorEditor}}
	var come []world.SceneEntity
	var ids map[uuid.UUID]uuid.UUID
	if len(wanted) > 0 {
		sc := world.Capture(play, core.BakedPersist)
		sc.Entities = slices.DeleteFunc(sc.Entities, func(e world.SceneEntity) bool { return !wanted[e.ID] })
		var err error
		if ids, err = sc.RemintChecked(uuid.NewV7, nil); err != nil {
			return nil, err
		}
		come = sc.Entities
	}
	for _, cmd := range c.Fields {
		if err := d.CanKeep(cmd.Field, cmd.Value); err != nil {
			return nil, fmt.Errorf("%s: %w", cmd.Field, err)
		}
		if cmd.Value.Kind() == core.KindUUID {
			if id, ok := ids[cmd.Value.UUID()]; ok {
				cmd.Value = core.UUIDValue(id)
			}
		}
		batch.Commands = append(batch.Commands, cmd)
	}
	out := c.Removed
	if len(out) > 0 {
		var err error
		if out, err = d.planDelete(out); err != nil {
			return nil, err
		}
		batch.Commands = slices.DeleteFunc(batch.Commands, func(cmd core.Command) bool { return slices.Contains(out, cmd.Field.Entity) })
	}
	if len(come)+len(out) == 0 {
		if len(batch.Commands) == 0 {
			return nil, fmt.Errorf("nothing to keep")
		}
		return nil, d.edit(batch, nil)
	}
	return ids, d.restructure(come, out, batch, record{Label: batch.Label})
}
