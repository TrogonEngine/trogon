// Package trogon composes the Trogon runtime. Import individual modules to
// build a custom host, or start with NewSimulation for windowless gameplay.
package trogon

import (
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/simulation/physics"
)

// NewSimulation creates an unstarted app with a world store and physics.
// Extra plugins can declare requirements on those capabilities. The caller
// owns Start and Shutdown. No graphics, audio or agent host is registered.
// Independent systems run at the same time (see [ParallelSystems]).
func NewSimulation(extra ...core.Plugin) *core.App {
	app := core.NewApp(append([]core.Plugin{store.NewSimulation(), physics.NewPlugin()}, extra...)...)
	if err := ParallelSystems(app, 0); err != nil {
		panic(err) // a new App always accepts it
	}
	return app
}
