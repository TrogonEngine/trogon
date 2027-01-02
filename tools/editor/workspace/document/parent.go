package document

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// A nil parent field and an absent parent component serialize differently.
// Track the structural part alongside the ordinary versioned field edits.
type parentChange struct {
	ID  uuid.UUID
	Add bool
}

func (d *Document) Reparent(ids []uuid.UUID, parent uuid.UUID) ([]world.Warning, error) {
	st, _ := world.StoreOf(d.w)
	resolve := func(id uuid.UUID) (world.Entity, error) {
		obj, ok := st.Lookup(id)
		if !ok || d.IsInstance(id) {
			return obj, fmt.Errorf("cannot reparent missing or prefab entity %s", id)
		}
		if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
			return obj, fmt.Errorf("locked entity %s", id)
		}
		return obj, nil
	}
	if parent != (uuid.UUID{}) {
		if _, err := resolve(parent); err != nil {
			return nil, err
		}
	}
	var warnings []world.Warning
	var changes []parentChange
	var commands []core.Command
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		obj, err := resolve(id)
		if err != nil {
			return nil, err
		}
		prev, had := st.Get(obj, world.ParentComponentID).(*world.Parent)
		if had && prev.Entity == parent || !had && parent == (uuid.UUID{}) {
			continue
		}
		plan, err := world.PlanReparent(st, obj, parent)
		if err != nil {
			return nil, err
		}
		warnings = append(warnings, plan.Warnings()...)
		if had != (parent != (uuid.UUID{})) {
			changes = append(changes, parentChange{id, !had})
		}
		commands = append(commands, core.SetField(id, world.ParentComponentID, 1, core.UUIDValue(parent)))
		for _, field := range plan.Local.Schema().Fields {
			value, _ := plan.Local.GetField(field.ID)
			commands = append(commands, core.SetField(id, world.TransformComponentID, field.ID, value))
		}
	}
	if len(commands) == 0 {
		return nil, nil
	}
	const label = "Reparent selection"
	if err := d.applyFields(label, commands, changes); err != nil {
		return nil, err
	}
	d.current = uint64(d.journal.end) + 1
	return warnings, d.recordFields(label, 0, changes)
}

func (d *Document) applyFields(label string, cmd []core.Command, parents []parentChange) error {
	if d.preview {
		return ErrPreview
	}
	if len(parents) == 0 {
		return d.apply(label, cmd)
	}
	st, _ := world.StoreOf(d.w)
	seen := map[uuid.UUID]bool{}
	for _, p := range parents {
		obj, ok := st.Lookup(p.ID)
		if !ok || d.IsInstance(p.ID) || seen[p.ID] || st.Has(obj, world.ParentComponentID) == p.Add {
			return fmt.Errorf("parent conflict at %s", p.ID)
		}
		seen[p.ID] = true
	}
	var added []world.Entity
	rollback := func() {
		for _, obj := range added {
			_ = st.Remove(obj, world.ParentComponentID)
		}
		st.HierarchyChanged()
		st.Propagate()
	}
	for _, p := range parents {
		if p.Add {
			obj, _ := st.Lookup(p.ID)
			if _, err := st.Add(obj, world.ParentComponentID); err != nil {
				rollback()
				return err
			}
			added = append(added, obj)
		}
	}
	if err := d.apply(label, cmd); err != nil {
		rollback()
		return err
	}
	for _, p := range parents {
		if !p.Add {
			obj, _ := st.Lookup(p.ID)
			if err := st.Remove(obj, world.ParentComponentID); err != nil {
				return err
			}
		}
	}
	st.HierarchyChanged()
	st.Propagate()
	return nil
}
