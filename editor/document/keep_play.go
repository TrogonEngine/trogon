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
	out := c.Removed
	removed := make(map[uuid.UUID]bool, len(out))
	if len(out) > 0 {
		for _, id := range out {
			removed[id] = true
		}
		var err error
		if out, err = d.planDelete(out); err != nil {
			return nil, err
		}
		// Delete normally takes a whole subtree. Here each row is optional.
		for _, id := range out {
			if !removed[id] {
				return nil, fmt.Errorf("select descendant %s for removal as well, or keep its parent", id)
			}
		}
	}
	if err := checkPlayParents(edit, play, c, wanted, removed); err != nil {
		return nil, err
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
	if len(out) > 0 {
		batch.Commands = slices.DeleteFunc(batch.Commands, func(cmd core.Command) bool { return removed[cmd.Field.Entity] })
	}
	if len(come)+len(out) == 0 {
		if len(batch.Commands) == 0 {
			return nil, fmt.Errorf("nothing to keep")
		}
		return nil, d.edit(batch, nil)
	}
	return ids, d.restructure(come, out, batch, record{Label: batch.Label})
}

// checkPlayParents follows just the affected chains in the proposed tree,
// before reminting. Two valid trees can form a cycle when combined.
func checkPlayParents(edit, play world.Store, c PlayChanges, wanted, removed map[uuid.UUID]bool) error {
	parentOf := func(st world.Store, id uuid.UUID) uuid.UUID {
		if obj, ok := st.Lookup(id); ok {
			if p, ok := st.Get(obj, world.ParentComponentID).(*world.Parent); ok {
				return p.Entity
			}
		}
		return uuid.UUID{}
	}
	parents := make(map[uuid.UUID]uuid.UUID, len(wanted))
	for _, id := range c.Spawned {
		parents[id] = parentOf(play, id)
	}
	for _, cmd := range c.Fields {
		ref := cmd.Field
		if !removed[ref.Entity] && ref.Component == world.ParentComponentID && ref.Field == 1 && cmd.Value.Kind() == core.KindUUID {
			parents[ref.Entity] = cmd.Value.UUID()
		}
	}
	// An edge to a new object requires selecting it too.
	for _, id := range parents {
		if id == (uuid.UUID{}) || wanted[id] {
			continue
		}
		if _, ok := edit.Lookup(id); !ok || removed[id] {
			return fmt.Errorf("keep parent %s as well", id)
		}
	}
	// Memoize completed chains so that long shared paths are linear.
	done := make(map[uuid.UUID]bool)
	var path []uuid.UUID
	for start := range parents {
		path = path[:0]
		for id := start; id != (uuid.UUID{}); {
			if finished, seen := done[id]; seen {
				if !finished {
					return fmt.Errorf("choose parent changes together to avoid a cycle")
				}
				break
			}
			done[id] = false
			path = append(path, id)
			p, changed := parents[id]
			if !changed {
				p = parentOf(edit, id)
			}
			id = p
		}
		for _, id := range path {
			done[id] = true
		}
	}
	return nil
}
