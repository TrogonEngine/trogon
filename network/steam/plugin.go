package steam

import (
	"log/slog"

	"github.com/trogonengine/trogon/foundation/core"
)

// Capability is what [Plugin] provides.
const Capability core.Capability = "steam"

// Plugin takes Steam's callbacks once a frame and closes the client with the
// app. The *[Client] is a resource of the app, also without Steam.
type Plugin struct {
	core.BasePlugin
	client *Client
}

// NewPlugin returns the plugin for a client from [Open].
func NewPlugin(c *Client) *Plugin { return &Plugin{client: c} }

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "steam" }

// Provides implements [core.Plugin].
func (*Plugin) Provides() []core.Capability { return []core.Capability{Capability} }

// Build implements [core.Plugin].
func (p *Plugin) Build(app *core.App) error {
	app.SetResource(p.client)
	if !p.client.Available() {
		slog.Info("the game runs without Steam", "reason", p.client.Err())
		return nil
	}
	return app.AddSystem(core.PreUpdate, core.System{Name: "steam.callbacks", Run: func(*core.SystemCtx) {
		if err := p.client.Frame(); err != nil {
			slog.Error("steam callbacks", "error", err)
		}
	}})
}

// Shutdown implements [core.Plugin].
func (p *Plugin) Shutdown(*core.App) error { return p.client.Close() }
