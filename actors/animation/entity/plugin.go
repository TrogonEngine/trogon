package entity

import (
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

// Plugin plays prepared clips in a game with gameplay.Plugin. Register
// before project rules to let those rules react to the sampled pose.
type Plugin struct{ core.BasePlugin }

func (Plugin) ID() string                  { return "animation.entity" }
func (Plugin) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (Plugin) Build(app *core.App) error {
	if err := app.AddWorldHooks(core.WorldHooks{Owner: "animation.entity", Create: func(w *core.World) error {
		if w.Mode() == core.WorldPlay {
			w.SetDerivedResource((*Player)(nil))
		}
		return nil
	}}); err != nil {
		return err
	}
	return gameplay.AddRule(app, world.System{
		// The local command buffer can update arbitrary registered components,
		// including those supplied by game plugins. Flush it at a sync point.
		Decl: core.System{Name: "animation.entity.play", Alone: true, WritesRes: core.Types(core.T[*Player]()), Writes: core.Types(core.T[gameplay.Animation]())},
		Run: func(ctx *core.SystemCtx, w *core.World, st world.Store) {
			if err := w.MustResource[*Player]().Step(st, int(ctx.Time().TickRate)); err != nil {
				panic(err)
			}
		},
	})
}
