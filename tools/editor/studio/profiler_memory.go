package studio

import (
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
)

// Include generated previews, entities in other projections and non-spatial
// objects. A visible object and its backing entity are the same owner.
func measureObjects(st world.Store, nodes []node, reg assets.Registry) sceneprofile.Snapshot {
	subjects := sceneprofile.Subjects(st)
	byID := make(map[uuid.UUID]int, len(subjects))
	for i := range subjects {
		byID[subjects[i].ID] = i
	}
	for _, n := range nodes {
		item := sceneprofile.Subject{ID: n.id, Name: n.name, Mesh: n.mesh}
		if i, exists := byID[n.id]; exists {
			subjects[i] = item
		} else {
			byID[n.id] = len(subjects)
			subjects = append(subjects, item)
		}
	}
	return sceneprofile.Measure(st, subjects, reg)
}
