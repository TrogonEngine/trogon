package document

import (
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type sibling struct {
	id  uuid.UUID
	key string
}

// Snapshot the direct children once per structural command. Reading the
// canonical file order would lose the order of independently added children.
func siblings(st world.Store, parent uuid.UUID) []sibling {
	var rows []sibling
	for i := range st.Len() {
		entity := st.At(i)
		link, ok := st.Get(entity, world.ParentComponentID).(*world.Parent)
		if !ok || link.Entity != parent {
			continue
		}
		id := st.ID(entity)
		order, _ := st.Get(entity, world.SiblingOrderComponentID).(*world.SiblingOrder)
		rows = append(rows, sibling{id, world.SiblingKey(id, order)})
	}
	slices.SortFunc(rows, func(a, b sibling) int {
		if v := strings.Compare(a.key, b.key); v != 0 {
			return v
		}
		return a.id.Compare(b.id)
	})
	return rows
}

// ChildIDs returns direct children in authored order. Legacy children without
// an order component keep UUID order and need no writes to their components.
func (d *Document) ChildIDs(parent uuid.UUID) []uuid.UUID {
	st, _ := world.StoreOf(d.w)
	if _, ok := st.Lookup(parent); !ok {
		return nil
	}
	rows := siblings(st, parent)
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.id
	}
	return ids
}

// InsertChild inserts before an existing direct child, or appends for a zero
// before ID. It journals the parent and order with the new entity in a single
// undo step. As for Spawn, a nonzero ID means the edit took effect.
func (d *Document) InsertChild(label string, parent, before uuid.UUID, components []world.SceneComponent) (uuid.UUID, error) {
	st, _ := world.StoreOf(d.w)
	obj, ok := st.Lookup(parent)
	if !ok || d.IsInstance(parent) {
		return uuid.UUID{}, fmt.Errorf("missing or prefab parent %s", parent)
	}
	if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
		return uuid.UUID{}, fmt.Errorf("locked parent %s", parent)
	}
	cs := make([]world.SceneComponent, 0, len(components)+2)
	for _, c := range components {
		if c.Name == "world.parent" || c.Name == "world.sibling_order" {
			return uuid.UUID{}, fmt.Errorf("child already specifies %s", c.Name)
		}
		c.Fields = slices.Clone(c.Fields)
		cs = append(cs, c)
	}
	var left, right string
	for _, row := range siblings(st, parent) {
		if row.id == before {
			right = row.key
			break
		}
		left = row.key
	}
	if before != (uuid.UUID{}) && right == "" {
		return uuid.UUID{}, fmt.Errorf("%s is not a child of %s", before, parent)
	}
	key, err := world.BetweenSiblingKeys(left, right)
	if err != nil {
		return uuid.UUID{}, err
	}
	value, err := core.NewText(key)
	if err != nil {
		return uuid.UUID{}, err
	}
	cs = append(cs,
		world.SceneComponent{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(parent)}}},
		world.SceneComponent{Name: "world.sibling_order", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(value)}}},
	)
	return d.Spawn(label, cs)
}
