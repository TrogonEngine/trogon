package document

import (
	"errors"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Insert adds entities captured from src, which may be this document, as one
// undo step. Their IDs must be new here. A reference to something left behind
// in another scene is kept, and the links table says which scene has it.
func (d *Document) Insert(label string, src *Document, entities []world.SceneEntity) error {
	if len(entities) == 0 {
		return errors.New("nothing to add")
	}
	st, _ := world.StoreOf(d.w)
	sc := &world.Scene{Entities: entities}
	if src != nil && src != d {
		from, _ := world.StoreOf(src.w)
		world.QualifyLinks(sc, st.Types(), func(id uuid.UUID) (uuid.UUID, bool) {
			scene := src.links[id]
			if _, ok := from.Lookup(id); ok {
				scene = src.scene
			}
			return scene, scene != (uuid.UUID{}) && scene != d.scene
		})
	}
	data, err := world.MarshalScene(sc, st.Types())
	if err != nil {
		return err
	}
	_, err = d.insertRecord(record{Label: label, Entities: data})
	return err
}
