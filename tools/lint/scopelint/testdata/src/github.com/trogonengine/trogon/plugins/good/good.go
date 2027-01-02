package good

import (
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Plugin borrows a world's store while its system runs.
type Plugin struct {
	//god3:borrowed set at the start of step, cleared before it returns
	store world.Store
	pos   world.View[float64] //god3:borrowed
	types *world.Types
	world *core.World
	app   *core.App
	ctx   *core.SystemCtx
}

func (*Plugin) ID() string                { return "good" }
func (*Plugin) Build(app *core.App) error { return nil }
