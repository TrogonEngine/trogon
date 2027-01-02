package attach

import (
	"path/filepath"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// Plugin exposes control ownership to a host that also has local inputs.
type Plugin interface {
	core.Plugin
	// Playing is read between frames, on the goroutine driving the App.
	Playing() bool
	Sessions() []agent.SessionInfo
}

// AgentID is the name under which an agent connects.
const AgentID = "player"

// Socket is the socket in dir.
func Socket(dir string) string { return filepath.Join(dir, "agent.sock") }

// TokenFile is the token file in dir.
func TokenFile(dir string) string { return filepath.Join(dir, "tokens.json") }
