package starter

import (
	"errors"
	"strings"
	"time"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/authoring/agents/attach"
	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/simulation/physics"
)

// Install a default before game plugins build, so custom rules can supply
// their own Playable. Always observe the current world after a scene change.
func (g *game) offerRuntime(a *core.App, host attach.Plugin) error {
	controls, err := runtimeplay.Controls(true, false, true)
	if err != nil {
		return err
	}
	if err := a.SetTickObserver(g.timingTick); err != nil {
		return err
	}
	g.monitor = runtimeplay.NewMonitor(g.root)
	g.liveHost = host
	playable := &agent.Playable{
		About:    "Live game. Y is up, positions are in metres. Walk with forward, back, left and right. Tap jump to jump. While a screen is open, use the directions, next, accept and cancel. Use mark, back and try across menus and scene changes. Use history for diagnostics. Each restore includes one neutral tick. Release control when finished.",
		Controls: controls,
		Mark:     g.mark,
		Profile: func(q agent.PlayProfileParams) (any, error) {
			if err := runtimeplay.CheckProfile(q); err != nil {
				return nil, err
			}
			if runtimeplay.EngineQuery(q) {
				return runtimeplay.EngineProfile(g.performance, g.scene, "standalone_game", q, matchProfile)
			}
			if q.SampleTicks > 0 && g.timing != nil && g.timing.Remaining > 0 {
				return nil, errors.New("a timing sample is already running")
			}
			if (q.Sort == "logic" || q.Sort == "allocated") && q.SampleTicks == 0 && g.timing == nil {
				return nil, errors.New("request sample_ticks before sorting by " + q.Sort)
			}
			process := runtimeplay.ReadProcessUsage()
			snapshot, err := g.captureScene()
			if err != nil {
				return nil, err
			}
			if g.timing != nil && q.SampleTicks == 0 {
				g.timing.costs.Apply(snapshot.Objects)
			}
			out, err := g.baseline.RankProfile(g.scene, "standalone_game", a.Clock().Tick(), snapshot, q, matchProfile)
			if err != nil {
				return nil, err
			}
			if q.SampleTicks > 0 {
				if err := g.startTiming(q.SampleTicks, "request"); err != nil {
					return nil, err
				}
			}
			if g.timing != nil {
				out.Sample = g.timing.Sample
				out.Note += " Handler times are elapsed nanoseconds over timed_ticks. Peaks are individual calls."
			}
			out.Game = &process
			out.Startup = g.monitor.Startup
			if renderer, ok := a.Resource[gfx.Renderer](); ok && renderer != nil {
				out.RayTracing = runtimeplay.ReadRayTracing(renderer, renderer.Stats().Frames)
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
	}
	if g.checkpoint != nil && g.checkpoint.output != "" {
		playable.SaveMark = g.saveCheckpoint
		playable.About += " Explicit marks also save a standalone component checkpoint. Close menus before marking."
	}
	a.SetResource(playable)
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
	digest := g.sceneDigest
	ui := g.ui.Checkpoint()
	st, _ := world.StoreOf(w)
	var state world.StateCopy
	state.Take(st, core.SnapshotPersist)
	restorePhysics := physics.SceneCheckpoint(w)
	animations, _ := w.Resource[*entity.Player]()
	var restoreScripts func(*scripting.Bindings) error
	if scripts, ok := w.Resource[*scripting.Bindings](); ok {
		restoreScripts = scripts.SceneCheckpoint()
	}
	return func() error {
		if err := valid(); err != nil {
			return err
		}
		g.clearTiming()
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
			if animations != nil {
				fresh.SetDerivedResource(animations.Fork())
			}
			if old != nil {
				if err = app.DestroyWorld(old); err != nil {
					return errors.Join(err, app.DestroyWorld(fresh))
				}
			}
			g.world, g.scene, g.sceneDigest = fresh, scene, digest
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
