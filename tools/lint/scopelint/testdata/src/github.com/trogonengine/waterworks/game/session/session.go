package session

import (
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type Session struct {
	store world.Store // want `scopelint: Session.store holds world-scoped world.Store`
}

func (*Session) ID() string            { return "session" }
func (*Session) Build(*core.App) error { return nil }
