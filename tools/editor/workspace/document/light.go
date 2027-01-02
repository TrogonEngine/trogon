package document

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Keep values rather than component pointers. Structural changes can move
// other selected entities between archetypes, invalidating pointers.
type lightRecord struct {
	ID    uuid.UUID
	Value gfx.SceneLight
}

// SetLights attaches a default light or detaches the current light on
// every selected entity. Undo and recovery share one structural record.
func (d *Document) SetLights(ids []uuid.UUID, present bool) error {
	if d.preview {
		return ErrPreview
	}
	st, _ := world.StoreOf(d.w)
	r := record{Label: "Add light", Remove: !present}
	if !present {
		r.Label = "Remove light"
	}
	if len(ids) == 0 {
		return fmt.Errorf("empty light selection")
	}
	for _, id := range ids {
		obj, ok := st.Lookup(id)
		if !ok || d.IsInstance(id) {
			return fmt.Errorf("cannot change components on %s", id)
		}
		if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
			return fmt.Errorf("locked entity %s", id)
		}
		value := gfx.DefaultSceneLight()
		if !present {
			l, ok := st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight)
			if !ok {
				return fmt.Errorf("missing light on %s", id)
			}
			value = *l
		}
		r.Lights = append(r.Lights, lightRecord{id, value})
	}
	if err := d.applyLights(r); err != nil {
		return err
	}
	d.current = uint64(d.journal.end) + 1
	return d.appendRecord(r)
}

func (d *Document) applyLights(r record) error {
	st, _ := world.StoreOf(d.w)
	if len(r.Entities) > 0 || len(r.Changes) > 0 {
		return fmt.Errorf("invalid light journal record")
	}
	seen := make(map[uuid.UUID]bool, len(r.Lights))
	for _, l := range r.Lights {
		obj, ok := st.Lookup(l.ID)
		if !ok || seen[l.ID] || d.IsInstance(l.ID) || !st.Has(obj, world.TransformComponentID) || st.Has(obj, gfx.SceneLightComponentID) != r.Remove {
			return fmt.Errorf("light conflict on %s", l.ID)
		}
		if r.Remove && *st.Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight) != l.Value {
			return fmt.Errorf("light changed on %s", l.ID)
		}
		seen[l.ID] = true
	}
	change := func(l lightRecord, remove bool) error {
		obj, _ := st.Lookup(l.ID)
		if remove {
			return st.Remove(obj, gfx.SceneLightComponentID)
		}
		raw, err := st.Add(obj, gfx.SceneLightComponentID)
		if err == nil {
			*raw.(*gfx.SceneLight) = l.Value
		}
		return err
	}
	for i, l := range r.Lights {
		if err := change(l, r.Remove); err != nil {
			for j := i - 1; j >= 0; j-- {
				_ = change(r.Lights[j], !r.Remove)
			}
			return err
		}
	}
	d.structural++
	return nil
}

// ResetLights uses field commands so a reset is a single ordinary undo
// step and carries the same schema versions as individual edits.
func (d *Document) ResetLights(ids []uuid.UUID) error {
	return d.PasteComponent(ids, componentValues(new(gfx.DefaultSceneLight())), "Reset light")
}
