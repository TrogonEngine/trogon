//go:build agentapi

package agentapi

import (
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// PrefabRootForTest exposes the prefab-root lookup capture boxes use.
func (p *Plugin) PrefabRootForTest(w *core.World, id uuid.UUID) (uuid.UUID, bool) {
	return p.prefabRoot(w, id)
}
