package core

// Capability names something a plugin supplies, such as "gfx.renderer",
// "audio.device" or "world.store". Plugins depend on capabilities rather than
// on each other's IDs, so a composition root can swap one provider for another
// (for example graphics/render/backend/wgpu for graphics/render/backend/null) without touching any Requires list.
type Capability string

// Plugin is the unit of composition. Every engine subsystem, editor panel and
// gameplay module is a Plugin listed explicitly by a composition root and
// passed to [NewApp].
//
// The App calls the declaration methods (ID, Provides, Requires,
// OptionalAfter) once, during resolution, and then drives the lifecycle in
// the resolved order:
//
//  1. Build on every plugin, in order: provide resources, register hooks,
//     schemas and commands. Build must not acquire anything that needs
//     releasing, because a plugin that fails or is never initialized is not
//     shut down.
//  2. Init on every plugin, in order: resolve dependencies, which are
//     guaranteed to have been built. A plugin whose Init fails must release
//     whatever it acquired before returning; its Shutdown is not called.
//  3. Shutdown on every initialized plugin, in reverse order, once the App
//     has stopped the simulation, drained the hand-offs ([Drainer]) and
//     cancelled the plugins' task groups (see [App.Shutdown]).
//
// Plugins return errors. They never call os.Exit or log.Fatal.
type Plugin interface {
	// ID returns the plugin's unique, non-empty identifier. It also breaks
	// ties in the resolved order.
	ID() string
	// Provides lists the capabilities this plugin supplies. Each capability
	// has exactly one provider in an App.
	Provides() []Capability
	// Requires lists hard needs. Each must have a provider; that provider is
	// built and initialized before this plugin, and shut down after it.
	Requires() []Capability
	// OptionalAfter lists soft ordering constraints: if a provider of the
	// capability is present, this plugin is ordered after it. An absent
	// provider is not an error.
	OptionalAfter() []Capability
	// Build is lifecycle phase 1.
	Build(app *App) error
	// Init is lifecycle phase 2.
	Init(app *App) error
	// Shutdown releases what Init acquired. It runs in reverse resolved order.
	Shutdown(app *App) error
}

// BasePlugin supplies no-op implementations of every Plugin method except ID.
// Embed it and override only what a plugin needs:
//
//	type Clock struct{ core.BasePlugin }
//
//	func (Clock) ID() string { return "clock" }
//	func (Clock) Provides() []core.Capability { return []core.Capability{"time.clock"} }
type BasePlugin struct{}

// Provides returns nil.
func (BasePlugin) Provides() []Capability { return nil }

// Requires returns nil.
func (BasePlugin) Requires() []Capability { return nil }

// OptionalAfter returns nil.
func (BasePlugin) OptionalAfter() []Capability { return nil }

// Build does nothing and returns nil.
func (BasePlugin) Build(*App) error { return nil }

// Init does nothing and returns nil.
func (BasePlugin) Init(*App) error { return nil }

// Shutdown does nothing and returns nil.
func (BasePlugin) Shutdown(*App) error { return nil }
