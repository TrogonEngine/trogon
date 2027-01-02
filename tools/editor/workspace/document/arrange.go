package document

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// OrderKey is the sort key of an object among those with the same parent.
// At the top level, objects without an explicit key stand in the order they
// were made, as far as their IDs tell it: random IDs come before timed ones.
func OrderKey(id uuid.UUID, order *world.SiblingOrder, root bool) string {
	key := world.SiblingKey(id, order)
	if !root || order != nil && order.Key != 0 {
		return key
	}
	if id[6]>>4 == 7 {
		return "8" + key
	}
	return "4" + key
}

// row lists what stands directly under parent, or at the top level without
// one, in order.
func (d *Document) row(parent uuid.UUID) []sibling {
	st, _ := world.StoreOf(d.w)
	if parent != (uuid.UUID{}) {
		return siblings(st, parent)
	}
	var rows []sibling
	for i := range st.Len() {
		entity := st.At(i)
		if st.Has(entity, world.ParentComponentID) {
			continue
		}
		id := st.ID(entity)
		order, _ := st.Get(entity, world.SiblingOrderComponentID).(*world.SiblingOrder)
		rows = append(rows, sibling{id, OrderKey(id, order, true)})
	}
	slices.SortFunc(rows, func(a, b sibling) int {
		if v := strings.Compare(a.key, b.key); v != 0 {
			return v
		}
		return a.id.Compare(b.id)
	})
	return rows
}

// Arrange puts the objects under parent, or at the top level without one, in
// the given order before the object before, or last without one. They keep
// their place in the world. It is one undo step.
//
// A copy has the order key of its original, and nothing fits between two equal
// keys. Then the copies behind that place get new keys too, in the same order.
func (d *Document) Arrange(ids []uuid.UUID, parent, before uuid.UUID) ([]world.Warning, error) {
	if len(ids) == 0 {
		return nil, errors.New("nothing to move")
	}
	st, _ := world.StoreOf(d.w)
	free := func(id uuid.UUID) (world.Entity, error) {
		obj, ok := st.Lookup(id)
		if !ok || d.IsInstance(id) {
			return obj, fmt.Errorf("cannot move missing or prefab entity %s", id)
		}
		if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
			return obj, fmt.Errorf("locked entity %s", id)
		}
		return obj, nil
	}
	if parent != (uuid.UUID{}) {
		if _, err := free(parent); err != nil {
			return nil, err
		}
	}
	if slices.Contains(ids, before) {
		return nil, errors.New("an object cannot stand before itself")
	}
	rows := slices.DeleteFunc(d.row(parent), func(r sibling) bool { return slices.Contains(ids, r.id) })
	at := len(rows)
	if before != (uuid.UUID{}) {
		if at = slices.IndexFunc(rows, func(r sibling) bool { return r.id == before }); at < 0 {
			return nil, fmt.Errorf("%s is not there", before)
		}
	}
	var left, right string
	if at > 0 {
		left = rows[at-1].key
	}
	changed := slices.Clone(ids)
	for ; at < len(rows) && rows[at].key == left; at++ {
		changed = append(changed, rows[at].id)
	}
	if at < len(rows) {
		right = rows[at].key
	}
	entities, err := d.Capture(changed)
	if err != nil {
		return nil, err
	}
	var warnings []world.Warning
	for i, id := range changed {
		if slices.Contains(changed[:i], id) {
			return nil, fmt.Errorf("%s is given twice", id)
		}
		obj, _ := st.Lookup(id)
		if i < len(ids) {
			if _, err := free(id); err != nil {
				return nil, err
			}
		}
		if left, err = world.BetweenSiblingKeys(left, right); err != nil {
			return nil, err
		}
		key, err := core.NewText(left)
		if err != nil {
			return nil, err
		}
		e := &entities[slices.IndexFunc(entities, func(e world.SceneEntity) bool { return e.ID == id })]
		put := func(name string, fields ...world.SceneField) {
			c := world.SceneComponent{Name: name, Fields: fields}
			if j := slices.IndexFunc(e.Components, func(c world.SceneComponent) bool { return c.Name == name }); j >= 0 {
				e.Components[j] = c
				return
			}
			e.Components = append(e.Components, c)
		}
		put("world.sibling_order", world.SceneField{ID: 1, Value: core.TextValue(key)})
		prev, had := st.Get(obj, world.ParentComponentID).(*world.Parent)
		if had && prev.Entity == parent || !had && parent == (uuid.UUID{}) {
			continue
		}
		plan, err := world.PlanReparent(st, obj, parent)
		if err != nil {
			return nil, err
		}
		warnings = append(warnings, plan.Warnings()...)
		if parent == (uuid.UUID{}) {
			e.Components = slices.DeleteFunc(e.Components, func(c world.SceneComponent) bool { return c.Name == "world.parent" })
		} else {
			put("world.parent", world.SceneField{ID: 1, Value: core.UUIDValue(parent)})
		}
		if st.Has(obj, world.TransformComponentID) {
			var fields []world.SceneField
			for _, f := range plan.Local.Schema().Fields {
				v, _ := plan.Local.GetField(f.ID)
				fields = append(fields, world.SceneField{ID: f.ID, Value: v})
			}
			put("world.transform", fields...)
		}
	}
	return warnings, d.Replace("Change the order", changed, entities)
}
