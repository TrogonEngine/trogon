package studio

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/diagnostics/sceneprofile"
)

// MCP exposes only the scene chosen at launch or explicitly shared by Studio.
// The client can supply the total from a previous response for comparison.
type profileResult struct {
	runtimeplay.ProfileResult
	Process *runtimeplay.ProcessUsage `json:"studio_process,omitempty"`
	Frames  *frameCounts              `json:"sample_render,omitempty"`
}

// Keep only timing counters between reads. No borrowed component or asset
// pointer outlives the snapshot.
type runtimeProfile struct {
	sample    usageSample
	afterTick uint64
	remaining int
}

func startTiming(play *project.Preview, ticks int) *runtimeProfile {
	p := &runtimeProfile{remaining: ticks, afterTick: play.Tick}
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

func rankProfile(baseline *runtimeplay.ProfileBaseline, scene, scope string, tick uint64, snapshot sceneprofile.Snapshot, p *runtimeProfile, q agent.PlayProfileParams) (profileResult, error) {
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
		p.sample.timings.Apply(snapshot.Objects)
	}
	page, err := baseline.RankProfile(scene, scope, tick, snapshot, q, matches)
	page.Sample = out.Sample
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
	if runtimeplay.EngineQuery(q) {
		return runtimeplay.EngineProfile(e.performance, e.scene.Path, "shared_play", q, matches)
	}
	process := runtimeplay.ReadProcessUsage()
	st := e.play.Store()
	nodes := sceneprofile.Subjects(st)
	timing := l.profile
	if q.Sort == "allocated" && q.SampleTicks == 0 && timing == nil {
		return nil, errors.New("request sample_ticks before sorting by allocated")
	}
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
		l.profile = startTiming(e.play, q.SampleTicks)
		l.profile.sample.startCounters(e)
		out.AfterTick = &l.profile.afterTick
		out.Remaining = q.SampleTicks
	}
	out.Process = &process
	out.Diagnosis = e.diagnosis()
	if g := readRenderUsage(e); g != nil {
		out.VRAM = &g.VRAMBytes
		out.VRAMBudget = g.BudgetBytes
		if !e.playFlat {
			out.RayTracing = runtimeplay.ReadRayTracing(e.graphics, g.Frames)
		}
	}
	return out, err
}

// Profile replays the accepted prefix against the same pinned copy as Step.
// Neither the interactive cursor nor the published report is changed.
func (s *PlaySession) Profile(ctx context.Context, q agent.PlayProfileParams) (out profileResult, err error) {
	if err = runtimeplay.CheckProfile(q); err != nil {
		return out, err
	}
	if runtimeplay.EngineQuery(q) {
		return out, errors.New("record system and frame profiles in a running host")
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
	p := startTiming(g.play, 0)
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
	out, err = rankProfile(&s.baseline, s.scene, "saved_replay", g.play.Tick, sceneprofile.Capture(st, registry), p, q)
	if registry == nil {
		out.Note += " Headless replay has no resident asset registry or device."
	}
	return out, err
}
