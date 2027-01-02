package tilemap

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// These functions are the edits a tool or an agent makes to the maps of a
// scene. Each change is one journal record, so one undo step.

// IDs lists, in ID order, the entities of d that hold a map.
func IDs(d *document.Document) []uuid.UUID { return d.OpaqueEntities(Component) }

// Read returns the map of entity id.
func Read(d *document.Document, id uuid.UUID) (*Map, error) {
	data, err := d.Opaque(id, Component)
	if err != nil {
		return nil, err
	}
	return Unmarshal(data)
}

// Write replaces the map of entity id with m as one undo step labelled
// label. Writing the map it already holds records nothing.
func Write(d *document.Document, label string, id uuid.UUID, m *Map) error {
	data, err := m.Marshal()
	if err != nil {
		return err
	}
	return d.SetOpaque(label, id, Component, data)
}

// Spawn adds an entity named name whose map m has its bottom left corner
// at origin, as one undo step.
func Spawn(d *document.Document, name string, origin mgl32.Vec3, m *Map) (uuid.UUID, error) {
	data, err := m.Marshal()
	if err != nil {
		return uuid.UUID{}, err
	}
	text, err := core.NewText(name)
	if err != nil {
		return uuid.UUID{}, err
	}
	return d.Spawn("Add tile map", []world.SceneComponent{
		{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(text)}}},
		{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value(origin)}}},
		{Name: Component, Raw: data},
	})
}
