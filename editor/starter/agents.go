package starter

import (
	"errors"
	"strings"
	"time"

	"github.com/trogonengine/trogon/agents/attach"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/diagnostics/sceneprofile"
	"github.com/trogonengine/trogon/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/mods/scripting"
	"github.com/trogonengine/trogon/physics"
)

// Install a default before game plugins build, so custom rules can supply
// their own Playable. Always observe the current world after a scene change.
func (g *game) offerRuntime(a *core.App, host attach.Plugin) error {
	controls, err := runtimeplay.Controls(true, false, true)
	if err != nil {
		return err
	}
	g.monitor = runtimeplay.NewMonitor(g.root)
	g.liveHost = host
	a.SetResource(&agent.Playable{
		About:    "Live game. Y is up, positions are in metres. Walk with forward, back, left and right. Tap jump to jump. While a screen is open, use the directions, next, accept and cancel. Use mark, back and try across menus and scene changes. Use history for diagnostics. Each restore includes one neutral tick. Release control when finished.",
		Controls: controls,
		Mark:     g.mark,
		Profile: func(q agent.PlayProfileParams) (any, error) {
			if err := runtimeplay.CheckProfile(q); err != nil {
				return nil, err
			}
			if q.SampleTicks != 0 || q.Sort == "logic" {
				return nil, errors.New("per-object logic timing needs Studio Play. The game reports frame stages in diagnosis")
			}
			if g.world == nil || !g.world.Alive() {
				return nil, errors.New("no active game scene")
			}
			st, ok := world.StoreOf(g.world)
			if !ok {
				return nil, errors.New("the active scene has no store")
			}
			reg, _ := a.Resource[assets.Registry]()
			snapshot := sceneprofile.Capture(st, reg)
			out, err := runtimeplay.RankProfile(g.scene, "standalone_game", a.Clock().Tick(), snapshot, q, matchProfile)
			if err != nil {
				return nil, err
			}
			if g.performance != nil {
				stats := g.performance.Stats()
				out.Diagnosis = &stats.Diagnosis
				if stats.Render.Frames > 0 {
					out.VRAM, out.VRAMBudget = &stats.Render.Memory.Total, stats.Render.Memory.Budget
				}
			}
			return out, nil
		},
		History: func() any {
			g.refreshDiagnosis()
			return g.monitor.Review(host.Sessions())
		},
		Edit: func(edit agent.PlayEditParams) error {
			if g.world == nil {
				return errors.New("no active game scene")
			}
			st, _ := world.StoreOf(g.world)
			return runtimeplay.Edit(st, edit)
		},
		Activity: func(act agent.PlayActivity) {
			if s, ok := a.MustResource[*agent.Playable]().See().(runtimeplay.State); ok {
				g.monitor.Clients = g.monitor.Review(host.Sessions()).Clients
				g.monitor.Observe(act, s)
			}
		},
		See: func() any {
			if g.world == nil {
				return map[string]string{"error": "no active game scene"}
			}
			st, _ := world.StoreOf(g.world)
			scripts, _ := g.world.Resource[*scripting.Bindings]()
			s := runtimeplay.Observe(st, runtimeplay.Player(st), scripts)
			s.Scene, s.Tick, s.Paused, s.Controlled = g.scene, a.Clock().Tick(), a.Clock().Paused(), host.Playing()
			if g.ui != nil {
				s.Screen = g.ui.Top()
			}
			return s
		},
	})
	return nil
}

func matchProfile(query, text string) bool {
	text = strings.ToLower(text)
	for word := range strings.FieldsSeq(strings.ToLower(query)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

// Retain an exact in-world checkpoint plus the starter's portable state.
// Once a scene closes, world-local handles and restoration callbacks expire.
func (g *game) mark() (func() error, error) {
	w := g.world
	if w == nil || !w.Alive() {
		return nil, errors.New("no active game scene")
	}
	app := w.App()
	valid := func() error {
		for _, other := range app.Worlds() {
			if other != g.world && other.Mode() == core.WorldPlay && !other.StepOnly() {
				return errors.New("multiple scenes share the game clock")
			}
		}
		return nil
	}
	if err := valid(); err != nil {
		return nil, err
	}
	cp, err := w.CheckpointResources()
	if err != nil {
		return nil, err
	}
	tick, events := w.Tick(), w.Events().Checkpoint()
	pitch, set := g.walk.pitch, g.walk.set
	scene, name, seed := g.scene, w.Name(), w.Seed()
	ui := g.ui.Checkpoint()
	st, _ := world.StoreOf(w)
	var state world.StateCopy
	state.Take(st, core.SnapshotPersist)
	restorePhysics := physics.SceneCheckpoint(w)
	var restoreScripts func(*scripting.Bindings) error
	if scripts, ok := w.Resource[*scripting.Bindings](); ok {
		restoreScripts = scripts.SceneCheckpoint()
	}
	return func() error {
		if err := valid(); err != nil {
			return err
		}
		if g.world == w && w.Alive() {
			if err := w.RestoreResources(cp); err != nil {
				return err
			}
		} else {
			old := g.world
			if old != nil && old.Name() == name {
				if err := app.DestroyWorld(old); err != nil {
					return err
				}
				old, g.world = nil, nil
			}
			fresh, err := app.CreateWorld(core.WorldConfig{Name: name, Mode: core.WorldPlay, Seed: seed})
			if err != nil {
				return err
			}
			dst, _ := world.StoreOf(fresh)
			if err = state.Restore(dst); err == nil && restoreScripts != nil {
				err = restoreScripts(fresh.MustResource[*scripting.Bindings]())
			}
			if err != nil {
				return errors.Join(err, app.DestroyWorld(fresh))
			}
			restorePhysics(fresh)
			if old != nil {
				if err = app.DestroyWorld(old); err != nil {
					return errors.Join(err, app.DestroyWorld(fresh))
				}
			}
			g.world, g.scene = fresh, scene
			if g.view != nil {
				g.view.SetWorld(name)
			}
		}
		g.generation++
		g.beginDiagnosis()
		g.events, g.last = nil, time.Time{}
		app.Clock().Restore(tick)
		events()
		g.walk.pitch, g.walk.set, g.walk.held = pitch, set, false
		return ui()
	}, nil
}
