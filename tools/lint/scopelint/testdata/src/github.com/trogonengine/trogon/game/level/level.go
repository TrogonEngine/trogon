package level

import (
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type Level struct {
	stores []world.Store // want `scopelint: Level.stores holds world-scoped world.Store`
}

func (*Level) ID() string                { return "level" }
func (*Level) Build(app *core.App) error { return nil }
