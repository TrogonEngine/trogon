package game

import (
	"log/slog"

	"github.com/trogonengine/core"
	"github.com/trogonengine/mods/manager"
	modruntime "github.com/trogonengine/mods/runtime"
	"github.com/trogonengine/mods/scripting"
)

// ModAPI is shared by the game and its command-line mod manager.
func ModAPI() scripting.API {
	fields := map[string]scripting.Field{
		"speed": {Min: 0.5, Max: 15},
		"reach": {Min: 0.25, Max: 5},
		"tick":  {ReadOnly: true},
		"lit":   {ReadOnly: true},
		"shift": {ReadOnly: true},
	}
	return scripting.API{"start": fields, "tick": fields, "beacon": fields}
}

func (*Game) OptionalAfter() []core.Capability { return []core.Capability{modruntime.CapMods} }

type modRules struct {
	manager *manager.Manager
	values  scripting.Values
	warned  bool
}

func (r *modRules) init(app *core.App) {
	r.manager, _ = app.Resource[*manager.Manager]()
	r.values = scripting.Values{"speed": speed, "reach": reach, "tick": 0, "lit": 0, "shift": 0}
	r.emit("start")
}

func (r *modRules) tick(tick uint64, shift bool) {
	r.values["tick"] = float64(tick)
	r.values["shift"] = 0
	if shift {
		r.values["shift"] = 1
	}
	r.emit("tick")
}

func (r *modRules) emit(event string) {
	if r.manager == nil {
		return
	}
	if err := r.manager.Emit(event, r.values); err != nil && !r.warned {
		slog.Warn("skipped a gameplay handler", "err", err)
		r.warned = true
	}
}
