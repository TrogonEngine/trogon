package gameplay

import (
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type lastRule string

// AddRule registers a fixed-step Go rule before the visual graphs.
// Starter components commonly write the same transforms. Chain their
// systems in plugin build order while keeping normal access checks.
// Independent parallel systems can use world.Systems.AddSystem directly.
func AddRule(app *core.App, rule world.System) error {
	if prior, ok := app.Resource[lastRule](); ok {
		rule.Decl.After = append(slices.Clone(rule.Decl.After), string(prior))
	}
	rule.Decl.Before = append(slices.Clone(rule.Decl.Before), "gameplay.run")
	if err := app.MustResource[world.Systems]().AddSystem(core.FixedUpdate, rule); err != nil {
		return err
	}
	app.SetResource(lastRule(rule.Decl.Name))
	return nil
}

// Components registers data-only types in generated starter programs.
// A package with custom initialization can instead supply its own New plugin.
type Components struct {
	core.BasePlugin
	FirstID core.ComponentID
	Types   []world.ComponentType
}

func (Components) ID() string                  { return "gameplay.project_components" }
func (Components) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (p Components) Build(app *core.App) error { return world.RegisterGame(app, p.FirstID, p.Types...) }
