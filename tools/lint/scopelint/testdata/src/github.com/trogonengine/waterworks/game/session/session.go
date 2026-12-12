package session

import (
	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
)

type Session struct {
	store world.Store // want `scopelint: Session.store holds world-scoped world.Store`
}

func (*Session) ID() string            { return "session" }
func (*Session) Build(*core.App) error { return nil }
