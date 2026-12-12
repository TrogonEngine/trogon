// Package ecs is a stand-in for Ark's ecs package.
package ecs

type Entity struct{ id, gen uint32 }

func (e Entity) ID() uint32 { return e.id }
