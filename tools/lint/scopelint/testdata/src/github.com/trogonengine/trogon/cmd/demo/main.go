package main

import (
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// scene is a plugin of a composition root.
type scene struct {
	app   *core.App
	store world.Store // want `scopelint: scene.store holds world-scoped world.Store`
}

func (*scene) ID() string                { return "demo.scene" }
func (*scene) Build(app *core.App) error { return nil }

func main() {}
