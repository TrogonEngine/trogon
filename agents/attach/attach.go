//go:build agentapi

// Package attach lets agents play a game that is being developed. A program
// adds the plugin of [New] to its App and drives the App as before, or with
// [Drive] if it has no window. Without the build tag agentapi, New refuses,
// so a release has nothing of this in it.
package attach

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/agents/agentapi"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
)

// AgentID is the name under which an agent connects.
const AgentID = "player"

// Config is where agents connect.
type Config struct {
	// Dir holds the socket and the token, both for this user only. It is
	// made if it is missing. Keep the path short: a socket's name has a limit
	// of about 100 bytes.
	Dir string
	// Window is set for a game that a person sees. It then runs until an
	// agent plays, which it does at the speed of the game. Without it, time
	// stands still until an agent plays, and then runs as fast as it can.
	Window bool
	// Plays is the folder of the project where an agent saves its runs as
	// tests, for agents/plays to play again. Empty allows none.
	Plays  string
	Logger *slog.Logger
}

// New returns the plugin. The game sets an [agent.Playable] resource.
func New(c Config) (core.Plugin, error) {
	if c.Dir == "" {
		return nil, errors.New("attach: no folder for the agent's socket")
	}
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return nil, err
	}
	if err := token(TokenFile(c.Dir)); err != nil {
		return nil, err
	}
	return agentapi.NewPlugin(agentapi.Config{SocketPath: Socket(c.Dir), TokenFile: TokenFile(c.Dir),
		StepOnly: !c.Window, PlayPace: c.Window, PlaysDir: c.Plays, Logger: c.Logger}), nil
}

// token makes the token file. One that is there stays, so that a bridge that
// is running finds the game again after a restart.
func token(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	type tokens struct {
		Tokens []agentapi.Token `json:"tokens"`
	}
	err = json.NewEncoder(f).Encode(tokens{[]agentapi.Token{{AgentID: AgentID, Token: rand.Text(),
		Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeSim, agent.ScopeCapture}}}})
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(path)
	}
	return err
}

// Drive runs app without a window until ctx ends or it is asked to quit, and
// shuts it down. plugin is that of [New].
func Drive(ctx context.Context, app *core.App, plugin core.Plugin) error {
	p, ok := plugin.(*agentapi.Plugin)
	if !ok {
		return fmt.Errorf("attach: %T is not the plugin of New", plugin)
	}
	if err := app.Start(); err != nil {
		return err
	}
	err := p.Driver(20*time.Millisecond).Drive(ctx, app)
	if errors.Is(err, context.Canceled) {
		err = nil
	}
	return errors.Join(err, app.Shutdown())
}

// Socket is the socket in dir.
func Socket(dir string) string { return filepath.Join(dir, "agent.sock") }

// TokenFile is the token file in dir.
func TokenFile(dir string) string { return filepath.Join(dir, "tokens.json") }
