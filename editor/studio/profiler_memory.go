package studio

import (
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/diagnostics/sceneprofile"
)

// Preserve Studio's current projection and generated mesh previews.
func measureObjects(st world.Store, nodes []node, reg assets.Registry) []sceneprofile.Object {
	subjects := make([]sceneprofile.Subject, len(nodes))
	for i, n := range nodes {
		subjects[i] = sceneprofile.Subject{ID: n.id, Name: n.name, Mesh: n.mesh}
	}
	return sceneprofile.Measure(st, subjects, reg)
}
