package document

import (
	"uuid"

	"github.com/trogonengine/trogon/contracts/world"
)

// Spawn stores the complete entity as one journal step. As with Paste, a
// nonzero ID means the edit took effect even if flushing the journal failed.
func (d *Document) Spawn(label string, components []world.SceneComponent) (uuid.UUID, error) {
	st, _ := world.StoreOf(d.w)
	id := uuid.NewV4()
	data, err := world.MarshalScene(&world.Scene{Entities: []world.SceneEntity{{ID: id, Components: components}}}, st.Types())
	if err != nil {
		return uuid.UUID{}, err
	}
	applied, err := d.insert(label, data)
	if !applied {
		return uuid.UUID{}, err
	}
	return id, err
}
