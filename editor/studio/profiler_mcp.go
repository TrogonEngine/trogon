package studio

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/editor/project"
)

// MCP exposes only the scene chosen at launch or explicitly shared by Studio.
// The client can supply the total from a previous response for comparison.
type profileResult struct {
	Scene     string        `json:"scene"`
	Scope     string        `json:"scope"`
	Tick      uint64        `json:"tick"`
	RAM       uint64        `json:"scene_ram_bytes"`
	Change    *int64        `json:"ram_change_bytes,omitempty"`
	GPU       uint64        `json:"gpu_upload_bytes"`
	VRAM      *uint64       `json:"device_vram_bytes,omitempty"`
	Triangles int           `json:"triangles"`
	Missing   int           `json:"unloaded_assets"`
	Count     int           `json:"object_count"`
	Matches   int           `json:"matches"`
	Next      int           `json:"next_offset,omitempty"`
	Timed     uint64        `json:"timed_ticks"`
	Remaining int           `json:"remaining_ticks,omitempty"`
	Objects   []objectUsage `json:"objects"`
	Note      string        `json:"note"`
}

func checkProfile(q agent.PlayProfileParams) error {
	if q.Limit < 0 || q.Limit > 50 || q.Offset < 0 || len([]rune(q.Query)) > 128 || len(q.Object) > 36 || q.Baseline > 1<<63-1 || q.SampleTicks < 0 || q.SampleTicks > 600 {
		return errors.New("use limit 1–50, a nonnegative offset, query up to 128 characters and at most 600 sample ticks")
	}
	switch q.Sort {
	case "", "ram", "gpu", "triangles", "components", "logic":
		return nil
	}
	return errors.New("sort by ram, gpu, triangles, components or logic")
}

// Keep only timing counters between reads. No borrowed component or asset
// pointer outlives the snapshot.
type runtimeProfile struct {
	sample    usageSample
	remaining int
}

func startTiming(play *project.Preview, nodes []node, ticks int) *runtimeProfile {
	p := &runtimeProfile{remaining: ticks}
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

func (l *runtimeLink) profileTick() {
	if p := l.profile; p != nil && p.remaining > 0 {
		p.remaining--
		p.sample.report.Ticks++
		if p.remaining == 0 {
			p.sample.finishPlay()
			p.sample.finishPlay = nil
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
	if p != nil {
		out.Remaining = p.remaining
		timed := make(map[uuid.UUID]*objectUsage)
		for i := range p.sample.report.Objects {
			o := &p.sample.report.Objects[i]
			if o.LogicCalls+o.ScriptCalls > 0 {
				timed[o.ID] = o
			}
		}
		out.Timed = p.sample.report.Ticks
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
	out.Matches = len(matches)
	slices.SortFunc(matches, func(a, b *objectUsage) int { return compareUsage(a, b, q.Sort, false) })
	limit := q.Limit
	if limit == 0 {
		limit = 10
	}
	first := min(len(matches), q.Offset)
	last := first + min(len(matches)-first, limit)
	if last < len(matches) {
		out.Next = last
	}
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
		out.Remaining = q.SampleTicks
	}
	if g := readRenderUsage(e); g != nil {
		out.VRAM = &g.VRAMBytes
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
