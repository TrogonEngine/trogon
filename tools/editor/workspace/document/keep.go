package document

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// KeepSpawned imports one selection from an ejected play world. Serialize
// authored fields only. Never copy editor metadata or save-game state.
// An existing authored entity needs a field edit, never a second copy.
func (d *Document) KeepSpawned(play world.Store, selected []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	edit, _ := world.StoreOf(d.w)
	wanted := make(map[uuid.UUID]bool, len(selected))
	for _, id := range selected {
		if _, ok := edit.Lookup(id); ok {
			return nil, fmt.Errorf("already in edit scene: %s", id)
		}
		obj, ok := play.Lookup(id)
		if !ok || !play.Has(obj, world.TransformComponentID) {
			return nil, fmt.Errorf("missing play transform: %s", id)
		}
		wanted[id] = true
	}
	if len(wanted) == 0 {
		return nil, fmt.Errorf("select a spawned entity to keep")
	}
	for id := range wanted {
		obj, _ := play.Lookup(id)
		if parent, ok := play.Get(obj, world.ParentComponentID).(*world.Parent); ok && parent.Entity != (uuid.UUID{}) && !wanted[parent.Entity] {
			if _, exists := edit.Lookup(parent.Entity); !exists {
				return nil, fmt.Errorf("select parent %s as well", parent.Entity)
			}
		}
	}
	sc := world.Capture(play, core.BakedPersist)
	sc.Entities = slices.DeleteFunc(sc.Entities, func(e world.SceneEntity) bool { return !wanted[e.ID] })
	if err := checkPlayTargets(edit, play, sc.Entities, nil, wanted); err != nil {
		return nil, err
	}
	ids, err := sc.RemintChecked(uuid.NewV7, nil)
	if err != nil {
		return nil, err
	}
	data, err := world.MarshalScene(sc, edit.Types())
	if err != nil {
		return nil, err
	}
	applied, err := d.insert("Keep spawned entities", data)
	if !applied {
		return nil, err
	}
	return ids, err
}
