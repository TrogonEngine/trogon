package document

import (
	"errors"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Spawn stores the complete entity as one journal step. As with Paste, a
// nonzero ID means the edit took effect even if flushing the journal failed.
func (d *Document) Spawn(label string, components []world.SceneComponent) (uuid.UUID, error) {
	ids, err := d.SpawnAll(label, [][]world.SceneComponent{components})
	if len(ids) == 0 {
		return uuid.UUID{}, err
	}
	return ids[0], err
}

// SpawnAll adds every entity, each given by its components, as one journal
// step: one undo removes them all and redo restores the same IDs. Opaque
// components (with Raw set) are kept like those read from the scene file.
// As with Spawn, returned IDs mean the edit took effect even on an error.
func (d *Document) SpawnAll(label string, entities [][]world.SceneComponent) ([]uuid.UUID, error) {
	if len(entities) == 0 {
		return nil, errors.New("nothing to spawn")
	}
	st, _ := world.StoreOf(d.w)
	sc := &world.Scene{}
	ids := make([]uuid.UUID, len(entities))
	for i, components := range entities {
		// MarshalScene sorts both slices. Keep the caller's payload intact.
		cs := slices.Clone(components)
		for j := range cs {
			cs[j].Fields = slices.Clone(cs[j].Fields)
		}
		ids[i] = uuid.NewV7()
		sc.Entities = append(sc.Entities, world.SceneEntity{ID: ids[i], Components: cs})
	}
	data, err := world.MarshalScene(sc, st.Types())
	if err != nil {
		return nil, err
	}
	applied, err := d.insert(label, data)
	if !applied {
		return nil, err
	}
	return ids, err
}
