package studio

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/editor/project"
)

// MCP exposes only the scene chosen at launch or explicitly shared by Studio.
// The client can supply the total from a previous response for comparison.
type profileResult struct {
	Scene      string        `json:"scene"`
	Scope      string        `json:"scope"`
	Tick       uint64        `json:"tick"`
	RAM        uint64        `json:"scene_ram_bytes"`
	Change     *int64        `json:"ram_change_bytes,omitempty"`
	GPU        uint64        `json:"gpu_upload_bytes"`
	VRAM       *uint64       `json:"device_vram_bytes,omitempty"`
	VRAMBudget uint64        `json:"device_vram_budget_bytes,omitempty"`
	Process    *processUsage `json:"studio_process,omitempty"`
	AfterTick  *uint64       `json:"sample_after_tick,omitempty"`
	Seconds    float64       `json:"sample_seconds,omitempty"`
	CPU        *float64      `json:"sample_cpu_percent,omitempty"`
	Frames     *frameCounts  `json:"sample_render,omitempty"`
	Triangles  int           `json:"triangles"`
	Missing    int           `json:"unloaded_assets"`
	Count      int           `json:"object_count"`
	AssetCount int           `json:"asset_count"`
	GroupBy    string        `json:"group_by"`
	Assets     []profileItem `json:"assets,omitzero"`
	Matches    int           `json:"matches"`
	Next       int           `json:"next_offset,omitempty"`
	Timed      uint64        `json:"timed_ticks"`
	Remaining  int           `json:"remaining_ticks,omitempty"`
	Objects    []objectUsage `json:"objects,omitzero"`
	Note       string        `json:"note"`
}

func checkProfile(q agent.PlayProfileParams) error {
	if q.Limit < 0 || q.Limit > 50 || q.Offset < 0 || len([]rune(q.Query)) > 128 || len(q.Object) > 36 || q.Baseline > 1<<63-1 || q.SampleTicks < 0 || q.SampleTicks > 600 {
		return errors.New("use limit 1–50, a nonnegative offset, query up to 128 characters and at most 600 sample ticks")
	}
	switch q.GroupBy {
	case "asset":
		if q.Object != "" {
			return errors.New("use object grouping to inspect a single object")
		}
		switch q.Sort {
		case "", "ram", "gpu", "owners":
			return nil
		}
		return errors.New("sort assets by ram, gpu or owners")
	case "", "object":
	default:
		return errors.New("group by object or asset")
	}
	switch q.Sort {
	case "", "ram", "gpu", "triangles", "components", "logic":
		return nil
	}
	return errors.New("sort by ram, gpu, triangles, components or logic")
}

func (out *profileResult) page(count int, q agent.PlayProfileParams) (int, int) {
	out.Matches = count
	limit := q.Limit
	if limit == 0 {
		limit = 10
	}
	first := min(count, q.Offset)
	last := first + min(count-first, limit)
	if last < count {
		out.Next = last
	}
	return first, last
}

// Keep only timing counters between reads. No borrowed component or asset
// pointer outlives the snapshot.
type runtimeProfile struct {
	sample    usageSample
	afterTick uint64
	remaining int
}

func startTiming(play *project.Preview, nodes []node, ticks int) *runtimeProfile {
	p := &runtimeProfile{remaining: ticks, afterTick: play.Tick}
	p.sample.report.Objects = make([]objectUsage, len(nodes))
	for i := range nodes {
		p.sample.report.Objects[i].ID = nodes[i].id
	}
	p.sample.observePlay(play)
	return p
}

func (l *runtimeLink) stopProfiling() {
	if p := l.profile; p != nil && p.sample.finishPlay != nil {
		p.sample.finishPlay()
	}
	l.profile = nil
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

func rankProfile(scene, scope string, tick uint64, objects []objectUsage, p *runtimeProfile, q agent.PlayProfileParams) (profileResult, error) {
	report := usageReport{Objects: objects}
	report.summarize()
	out := profileResult{Scene: scene, Scope: scope, Tick: tick, RAM: report.SceneRAM, GPU: report.UploadBytes, Triangles: report.Triangles, Missing: report.MissingAssets, Count: len(objects), Objects: []objectUsage{}, Note: "RAM and uploads are estimates. Shared payloads are divided across objects. Unloaded assets are excluded. Logic and script times are elapsed nanoseconds over timed_ticks."}
	if q.Baseline > 0 {
		delta := int64(out.RAM) - int64(q.Baseline)
		out.Change = &delta
	}
	out.GroupBy, out.AssetCount = "object", len(report.Assets)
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
	if q.GroupBy == "asset" {
		out.GroupBy = "asset"
		out.Objects = nil
		out.Note = "Each asset shows its full estimated size once. Missing assets have unknown costs. Query objects by asset ID to find owners."
		items := report.Assets
		if items == nil {
			items = []profileItem{}
		}
		if q.Query != "" {
			items = slices.DeleteFunc(items, func(a profileItem) bool { return !matches(q.Query, a.Name+" "+a.Asset) })
		}
		sortProfileAssets(items, q.Sort)
		first, last := out.page(len(items), q)
		out.Assets = items[first:last]
		return out, nil
	}
	if p != nil {
		timed := make(map[uuid.UUID]*objectUsage)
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
	var matches []*objectUsage
	for i := range objects {
		o := &objects[i]
		if (q.Object == "" || strings.EqualFold(q.Object, o.ID.String())) && o.matchesQuery(q.Query) {
			matches = append(matches, o)
		}
	}
	if q.Object != "" && len(matches) == 0 {
		return profileResult{}, errors.New("object not found in this scene")
	}
	slices.SortFunc(matches, func(a, b *objectUsage) int { return compareUsage(a, b, q.Sort, false) })
	first, last := out.page(len(matches), q)
	for _, match := range matches[first:last] {
		o := *match

		if q.Object == "" {
			o.Resources, o.Components = nil, nil
		} else if len(o.Resources) > 64 {
			slices.SortStableFunc(o.Resources, func(a, b profileItem) int { return cmp.Compare(b.RAM, a.RAM) })
			o.Resources = o.Resources[:64]
			out.Note += " Showing the 64 largest resources."
		}
		out.Objects = append(out.Objects, o)
	}
	return out, nil
}

func (e *studio) profileRuntime(l *runtimeLink, q agent.PlayProfileParams) (any, error) {
	if e.runtimeMCP != l || e.play == nil || e.play != l.preview {
		return nil, errors.New("the shared preview has ended")
	}
	if err := checkProfile(q); err != nil {
		return nil, err
	}
	process := readProcessUsage()
	st := e.play.Store()
	nodes := profileNodes(st)
	timing := l.profile
	if q.SampleTicks > 0 {
		timing = nil
	}
	out, err := rankProfile(e.scene.Path, "shared_play", e.play.Tick, measureObjects(st, nodes, e.view.meshes.reg), timing, q)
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
	if g := readRenderUsage(e); g != nil {
		out.VRAM = &g.VRAMBytes
		out.VRAMBudget = g.BudgetBytes
	}
	return out, err
}

// Profile replays the accepted prefix against the same pinned copy as Step.
// Neither the interactive cursor nor the published report is changed.
func (s *PlaySession) Profile(ctx context.Context, q agent.PlayProfileParams) (out profileResult, err error) {
	if err = checkProfile(q); err != nil {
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
	p := startTiming(g.play, profileNodes(g.play.Store()), 0)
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
	out, err = rankProfile(s.scene, "saved_replay", g.play.Tick, measureObjects(st, profileNodes(st), registry), p, q)
	if registry == nil {
		out.Note += " Headless replay has no resident asset registry or device."
	}
	return out, err
}
