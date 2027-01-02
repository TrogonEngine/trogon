// Package world is a stub of god3's contracts/world for simlint's tests.
package world

import "github.com/trogonengine/trogon/foundation/core"

type System struct {
	Decl core.System
	Run  func(*core.SystemCtx, Store)
}

type Systems interface {
	AddSystem(stage core.Stage, s System) error
}

type Entity struct{ i, g uint32 }

type GlobalTransform struct{ X float32 }

type Store interface {
	Previous(e Entity) (GlobalTransform, bool)
	Teleport(e Entity) error
}
