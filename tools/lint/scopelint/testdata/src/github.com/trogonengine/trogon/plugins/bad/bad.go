package bad

import (
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type cache struct {
	views map[string]world.View[int]
}

// Plugin keeps a world on itself.
type Plugin struct {
	store  world.Store            // want `scopelint: Plugin.store holds world-scoped world.Store`
	pos    world.View[float64]    // want `scopelint: Plugin.pos holds world-scoped world.View`
	deep   *cache                 // want `scopelint: Plugin.deep holds world-scoped cache.views: world.View`
	clocks map[string]*core.Clock // want `scopelint: Plugin.clocks holds world-scoped core.Clock`
	types  *world.Types
}

func (*Plugin) ID() string                { return "bad" }
func (*Plugin) Build(app *core.App) error { return nil }

// notAPlugin has no Build, so it may hold anything.
type notAPlugin struct{ s world.Store }

func (notAPlugin) ID() string { return "x" }
