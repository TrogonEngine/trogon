// Package world is a stub of god3's contracts/world for simlint's tests.
package world

type Entity struct{ i, g uint32 }

type GlobalTransform struct{ X float32 }

type Store interface {
	Previous(e Entity) (GlobalTransform, bool)
	Teleport(e Entity) error
}
