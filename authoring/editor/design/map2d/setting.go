package map2d

import (
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type setting interface {
	Schema() core.ComponentSchema
	GetField(core.FieldID) (core.Value, bool)
}

// editSetting records the whole component on first use. Further edits
// journal only changed fields, including multi-corner changes in one batch.
func editSetting(d *document.Document, st world.Store, e world.Entity, label string, next setting) error {
	id := st.ID(e)
	schema := next.Schema()
	prev, _ := st.Get(e, schema.ID).(setting)
	var fields []world.SceneField
	var edits []core.Command
	for _, field := range schema.Fields {
		v, _ := next.GetField(field.ID)
		if prev == nil {
			fields = append(fields, world.SceneField{ID: field.ID, Value: v})
		} else if old, _ := prev.GetField(field.ID); old != v {
			edits = append(edits, core.SetField(id, schema.ID, field.ID, v))
		}
	}
	if prev != nil {
		if len(edits) == 0 {
			return nil
		}
		return d.Edit(label, edits...)
	}
	ids := []uuid.UUID{id}
	entities, err := d.Capture(ids)
	if err != nil {
		return err
	}
	entities[0].Components = append(entities[0].Components, world.SceneComponent{Name: schema.Name, Fields: fields})
	return d.Replace(label, ids, entities)
}
