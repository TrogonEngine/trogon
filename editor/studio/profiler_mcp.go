package studio

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/diagnostics/sceneprofile"
	"github.com/trogonengine/trogon/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/editor/project"
)

// MCP exposes only the scene chosen at launch or explicitly shared by Studio.
// The client can supply the total from a previous response for comparison.
type profileResult struct {
	runtimeplay.ProfileResult
	Process   *processUsage `json:"studio_process,omitempty"`
	AfterTick *uint64       `json:"sample_after_tick,omitempty"`
	Seconds   float64       `json:"sample_seconds,omitempty"`
	CPU       *float64      `json:"sample_cpu_percent,omitempty"`
	Frames    *frameCounts  `json:"sample_render,omitempty"`
	Timed     uint64        `json:"timed_ticks"`
	Remaining int           `json:"remaining_ticks,omitempty"`
}

// Keep only timing counters between reads. No borrowed component or asset
// pointer outlives the snapshot.
type runtimeProfile struct {
	sample    usageSample
	afterTick uint64
	remaining int
}

func startTiming(play *project.Preview, nodes []sceneprofile.Subject, ticks int) *runtimeProfile {
	p := &runtimeProfile{remaining: ticks, afterTick: play.Tick}
	p.sample.report.Objects = make([]sceneprofile.Object, len(nodes))
	for i := range nodes {
		p.sample.report.Objects[i].ID = nodes[i].ID
	}
	p.sample.observePlay(play)
	return p
}

func (l *runtimeLink) stopProfiling() {
	if p := l.profile; p != nil && p.sample.finishPlay != nil {
		p.sample.finishPlay()
	}
	l.profile = nil
	l.baseline = runtimeplay.ProfileBaseline{}
}

func (l *runtimeLink) profileTick(e *studio) {
	if p := l.profile; p != nil && p.remaining > 0 {
		p.remaining--
		p.sample.report.Ticks++
		if p.remaining == 0 {
			p.sample.finish(e, time.Now())
		}
	}
}

func rankProfile(baseline *runtimeplay.ProfileBaseline, scene, scope string, tick uint64, objects []sceneprofile.Object, p *runtimeProfile, q agent.PlayProfileParams) (profileResult, error) {
	var out profileResult
	if p != nil {
		out.Remaining, out.Timed = p.remaining, p.sample.report.Ticks
		out.AfterTick = &p.afterTick
		if p.remaining == 0 {
			r := &p.sample.report
			out.Seconds, out.CPU = r.SampleSeconds, r.ProcessCPUPercent
			if r.Renderer != nil {
				out.Frames = &r.Renderer.frameCounts
			}
		}
	}
	if p != nil {
		timed := make(map[uuid.UUID]*sceneprofile.Object)
		for i := range p.sample.report.Objects {
			o := &p.sample.report.Objects[i]
			if o.LogicCalls+o.ScriptCalls > 0 {
				timed[o.ID] = o
			}
		}
		for i := range objects {
			o := &objects[i]
			if t := timed[o.ID]; t != nil {
				o.LogicNS, o.ScriptNS = t.LogicNS, t.ScriptNS
				o.LogicCalls, o.ScriptCalls = t.LogicCalls, t.ScriptCalls
			}
		}
	}
	page, err := baseline.RankProfile(scene, scope, tick, sceneprofile.Summarize(objects), q, matches)
	out.ProfileResult = page
	if q.GroupBy != "asset" {
		out.Note += " Logic and script times are elapsed nanoseconds over timed_ticks."
	}
	return out, err
}

func (e *studio) profileRuntime(l *runtimeLink, q agent.PlayProfileParams) (any, error) {
	if e.runtimeMCP != l || e.play == nil || e.play != l.preview {
		return nil, errors.New("the shared preview has ended")
	}
	if err := runtimeplay.CheckProfile(q); err != nil {
		return nil, err
	}
	process := readProcessUsage()
	st := e.play.Store()
	nodes := sceneprofile.Subjects(st)
	timing := l.profile
	if q.SampleTicks > 0 {
		timing = nil
	}
	out, err := rankProfile(&l.baseline, e.scene.Path, "shared_play", e.play.Tick, sceneprofile.Measure(st, nodes, e.view.meshes.reg), timing, q)
	if err != nil {
		return nil, err
	}
	if q.SampleTicks > 0 {
		if l.profile != nil && l.profile.remaining > 0 {
			return nil, errors.New("a timing sample is already running")
		}
		if e.play.Graphs != nil && e.play.Graphs.BeginProfile != nil || e.play.Scripts != nil && e.play.Scripts.BeginProfile != nil {
			return nil, errors.New("wait for the current Studio sample to finish")
		}
		l.profile = startTiming(e.play, nodes, q.SampleTicks)
		l.profile.sample.startCounters(e)
		out.AfterTick = &l.profile.afterTick
		out.Remaining = q.SampleTicks
	}
	out.Process = &process
	out.Diagnosis = e.diagnosis()
	if g := readRenderUsage(e); g != nil {
		out.VRAM = &g.VRAMBytes
		out.VRAMBudget = g.BudgetBytes
	}
	return out, err
}

// Profile replays the accepted prefix against the same pinned copy as Step.
// Neither the interactive cursor nor the published report is changed.
func (s *PlaySession) Profile(ctx context.Context, q agent.PlayProfileParams) (out profileResult, err error) {
	if err = runtimeplay.CheckProfile(q); err != nil {
		return out, err
	}
	if q.SampleTicks != 0 {
		return out, errors.New("only shared Play can sample future ticks")
	}
	if _, err = s.Inspect(ctx); err != nil {
		return out, err
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	g := &agentGame{ctx: ctx, flat: s.mode == "2d", app: newAgentApp(), saved: s.saved, sources: make(map[string]*AgentSource)}
	if err = g.app.Start(); err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, g.stop(), g.app.Shutdown()) }()
	if err = g.start(); err != nil {
		return out, err
	}
	p := startTiming(g.play, sceneprofile.Subjects(g.play.Store()), 0)
	for _, step := range s.steps {
		for range step.Ticks {
			if int(g.play.Tick) >= s.state.Tick {
				break
			}
			if err = g.Step(step.Action); err != nil {
				return out, fmt.Errorf("profile replay: %w", err)
			}
		}
	}
	p.sample.finishPlay()
	if int(g.play.Tick) != s.state.Tick {
		return out, errors.New("profile replay ended at a different tick")
	}
	st := g.play.Store()
	var registry assets.Registry
	if reg, ok := g.app.Resource[assets.Registry](); ok {
		registry = reg
	}
	out, err = rankProfile(&s.baseline, s.scene, "saved_replay", g.play.Tick, sceneprofile.Measure(st, sceneprofile.Subjects(st), registry), p, q)
	if registry == nil {
		out.Note += " Headless replay has no resident asset registry or device."
	}
	return out, err
}
