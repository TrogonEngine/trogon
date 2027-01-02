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
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// Enabled reports whether this build can host a development connection.
const Enabled = true

// Config is where agents connect.
type Config struct {
	// Access sets the read, control, edit or off level per client for a
	// play-only host. A nil map preserves the general attach API.
	Access map[string]string
	// Dir holds the socket and the token, both for this user only. It is
	// made if it is missing. Keep the path short: a socket's name has a limit
	// of about 100 bytes.
	Dir string
	// Window is set for a game that a person sees. It then runs until an
	// agent plays, which it does at the speed of the game. Without it, time
	// stands still until an agent plays, and then runs as fast as it can.
	Window bool
	// Plays is the folder of the project where an agent saves its runs as
	// tests, for authoring/agents/plays to play again. Empty allows none.
	Plays  string
	Logger *slog.Logger
}

// New returns the plugin. The game sets an [agent.Playable] resource.
func New(c Config) (Plugin, error) {
	if c.Dir == "" {
		return nil, errors.New("attach: no folder for the agent's socket")
	}
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return nil, err
	}
	if c.Access != nil {
		var granted []agentapi.Token
		for _, id := range []string{AgentID, "codex", "claude"} {
			level := c.Access[id]
			if level == "" {
				level = "control"
			}
			if level == "off" {
				continue
			}
			scopes := []agent.Scope{agent.ScopeRead, agent.ScopeCapture}
			switch level {
			case "edit":
				scopes = append(scopes, agent.EditScope("play"))
				fallthrough
			case "control":
				scopes = append(scopes, agent.ScopeSim)
			case "read":
			default:
				return nil, fmt.Errorf("invalid access for %s", id)
			}
			t := agentapi.Token{AgentID: id, Token: rand.Text(), Scopes: scopes}
			data, err := json.Marshal(map[string][]agentapi.Token{"tokens": {t}})
			if err != nil {
				return nil, err
			}
			if err = core.WriteFileAtomic(ClientFile(c.Dir, id), data); err != nil {
				return nil, err
			}
			granted = append(granted, t)
		}
		return agentapi.NewPlugin(agentapi.Config{SocketPath: Socket(c.Dir), Tokens: granted, PlayOnly: true, StepOnly: !c.Window, PlayPace: c.Window, Logger: c.Logger}), nil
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
