//go:build !agentapi

// Package attach lets agents play a game that is being developed. A program
// adds the plugin of [New] to its App and drives the App as before, or with
// [Drive] if it has no window. Without the build tag agentapi, New refuses,
// so a release has nothing of this in it.
package attach

import (
	"context"
	"errors"
	"log/slog"

	"github.com/trogonengine/trogon/foundation/core"
)

// Enabled reports whether this build can host a development connection.
const Enabled = false

// Config is where agents connect; see the package with the tag agentapi.
type Config struct {
	Access map[string]string
	Dir    string
	Window bool
	Plays  string
	Logger *slog.Logger
}

var errBuild = errors.New("this build lets no agents in: build it with -tags agentapi")

// New refuses.
func New(Config) (Plugin, error) { return nil, errBuild }

// Drive refuses.
func Drive(context.Context, *core.App, core.Plugin) error { return errBuild }
