package main

import (
	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
)

// scene is a plugin of a composition root.
type scene struct {
	app   *core.App
	store world.Store // want `scopelint: scene.store holds world-scoped world.Store`
}

func (*scene) ID() string                { return "demo.scene" }
func (*scene) Build(app *core.App) error { return nil }

func main() {}
