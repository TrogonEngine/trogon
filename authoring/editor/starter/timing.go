package starter

import (
	"cmp"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
)

// A timing sample lives only for one visit to one world. Its observers
// run synchronously in the ordered graph and script systems.
type logicSample struct {
	runtimeplay.Sample
	costs   sceneprofile.Timings
	graphs  *gameplay.Runner
	scripts *scripting.Bindings
	start   time.Time
	cpu     time.Duration
}

func (g *game) startTiming(ticks int, trigger string) error {
	if g.timing != nil && g.timing.Remaining > 0 {
		return errors.New("a timing sample is already running")
	}
	if g.world == nil || !g.world.Alive() {
		return errors.New("no active game scene")
	}
	graphs, _ := g.world.Resource[*gameplay.Runner]()
	scripts, _ := g.world.Resource[*scripting.Bindings]()
	if graphs == nil && scripts == nil {
		return errors.New("the game has no graph or script runner")
	}
	if (graphs != nil && graphs.BeginProfile != nil) || (scripts != nil && scripts.BeginProfile != nil) {
		return errors.New("a game observer is already measuring handlers")
	}
	after := g.world.Tick()
	p := &logicSample{
		Sample: runtimeplay.Sample{AfterTick: &after, Remaining: ticks, Trigger: trigger},
		costs:  make(sceneprofile.Timings), graphs: graphs, scripts: scripts,
	}
	if graphs != nil {
		graphs.BeginProfile = p.costs.Observer(false)
	}
	if scripts != nil {
		scripts.BeginProfile = p.costs.Observer(true)
	}
	p.cpu = runtimeplay.ProcessCPU()
	p.start = time.Now()
	g.timing = p
	if g.monitor != nil {
		g.monitor.Logic = &runtimeplay.LogicReport{Scene: g.scene, Sample: p.Sample}
	}
	return nil
}

func (p *logicSample) detach() {
	if p.graphs != nil {
		p.graphs.BeginProfile = nil
		p.graphs = nil
	}
	if p.scripts != nil {
		p.scripts.BeginProfile = nil
		p.scripts = nil
	}
}

func (g *game) clearTiming() {
	if g.timing != nil {
		g.timing.detach()
		g.timing = nil
	}
	if g.monitor != nil {
		g.monitor.Logic = nil
	}
}

func (g *game) Shutdown(*core.App) error {
	g.clearTiming()
	return nil
}

// The clock calls this once per completed tick, including catch-up ticks.
// Whole-tick elapsed time includes command flush and state hashing. Never
// advance or change the simulation to take a measurement.
func (g *game) timingTick(elapsed time.Duration) {
	if p := g.timing; p != nil && p.Remaining > 0 {
		p.Remaining--
		p.Timed++
		p.TickNS += elapsed.Nanoseconds()
		if p.Remaining == 0 {
			p.detach()
			p.Seconds = time.Since(p.start).Seconds()
			cpu := runtimeplay.ProcessCPU()
			if p.cpu >= 0 && cpu >= p.cpu && p.Seconds >= 0.1 {
				percent := 100 * (cpu - p.cpu).Seconds() / p.Seconds
				p.CPU = &percent
			}
		}
	}
}

func (g *game) timingUpdate(*core.SystemCtx) {
	p := g.timing
	if p == nil || p.start.IsZero() || p.Remaining > 0 {
		return
	}
	p.start = time.Time{}
	r := p.summary(g)
	p.HandlerNS = r.HandlerNS
	if g.monitor != nil {
		g.monitor.Logic = r
	}
	if !g.diagnose {
		return
	}
	slog.Info("Game logic sample", "scene", g.scene, "trigger", p.Trigger, "after_tick", *p.AfterTick, "ticks", p.Timed, "timed_objects", r.Count, "tick_ns", r.TickNS, "handler_ns", r.HandlerNS, "check", r.Next)
	for i, h := range r.Top {
		slog.Info("Scene handler time", "rank", i+1, "object", h.Name, "id", h.ID,
			"graph_ns", h.LogicNS, "graph_calls", h.LogicCalls, "graph_peak_ns", h.LogicPeakNS,
			"script_ns", h.ScriptNS, "script_calls", h.ScriptCalls, "script_peak_ns", h.ScriptPeakNS)
	}
}

// Keep the top three without duplicating a scene or borrowing world data
// in the history writer. IDs still identify objects removed mid-sample.
func (p *logicSample) summary(g *game) *runtimeplay.LogicReport {
	r := &runtimeplay.LogicReport{Scene: g.scene, Sample: p.Sample, Count: len(p.costs), Top: make([]runtimeplay.Handler, 0, 4)}
	r.HandlerNS = 0 // Recompute from the object counters even on repeat reads.
	for id, cost := range p.costs {
		r.HandlerNS += cost.LogicNS + cost.ScriptNS
		row := runtimeplay.Handler{ID: id, LogicCost: *cost}
		i, _ := slices.BinarySearchFunc(r.Top, row, func(a, b runtimeplay.Handler) int {
			return cmp.Or(cmp.Compare(b.LogicNS+b.ScriptNS, a.LogicNS+a.ScriptNS), a.ID.Compare(b.ID))
		})
		if i < 3 {
			r.Top = slices.Insert(r.Top, i, row)
			r.Top = r.Top[:min(len(r.Top), 3)]
		}
	}
	switch {
	case r.Count == 0:
		r.Next = "No graphs or scripts ran in this sample. Check physics and other simulation systems."
	case r.TickNS > 0 && r.HandlerNS > r.TickNS/2:
		r.Next = "Graphs and scripts took over half the tick time. Inspect their call counts and peaks."
	case r.TickNS > 0:
		r.Next = "Most tick time was outside graphs and scripts. Check physics and other simulation systems."
	}
	if st, ok := world.StoreOf(g.world); ok {
		for i := range r.Top {
			h := &r.Top[i]
			if ent, ok := st.Lookup(h.ID); ok {
				if n, ok := st.Get(ent, world.NameComponentID).(*world.Name); ok {
					h.Name = n.Text.String()
				}
			}
		}
	}
	return r
}

// Sample subsequent normal ticks once per scene visit when the observed
// problem points at simulation work. Never replace an explicit sample.
func (g *game) diagnoseLogic(d perf.Diagnosis) {
	if g.timing != nil {
		return
	}
	repeated := d.Frames >= 30 && d.FixedOverBudget*10 >= d.Frames
	if repeated || d.Status == "recurring" && d.WorstStage == "FixedUpdate" ||
		d.Status == "dropped_time" && d.LargestDrop.Signal == "frame_work" && d.LargestDrop.Stage == "FixedUpdate" {
		if err := g.startTiming(60, "diagnosis"); err != nil {
			slog.Info("Game logic sample unavailable", "scene", g.scene, "error", err)
		}
	}
}
