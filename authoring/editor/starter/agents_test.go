//go:build agentapi

package starter

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/attach"
	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/allocs"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/foundation/diagnostics"
	"github.com/trogonengine/trogon/simulation/physics"
)

type runtimeRenderer struct {
	gfx.Renderer
	frames uint64
}

func (r *runtimeRenderer) Stats() gfx.RenderStats               { return gfx.RenderStats{Frames: r.frames} }
func (r *runtimeRenderer) GraphicsFeatures() (bool, bool, bool) { return true, false, false }
func (r *runtimeRenderer) RayTracingActive() bool               { return true }
func (r *runtimeRenderer) HardwareRayQueriesActive() bool       { return true }

func TestStarterRuntime(t *testing.T) {
	dir, err := os.MkdirTemp("", "game")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Game", "first-person"); err != nil {
		t.Fatal(err)
	}
	src, err := openFiles(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer src.close()
	host, err := attach.New(attach.Config{Dir: dir, Window: true})
	if err != nil {
		t.Fatal(err)
	}
	g := &game{root: root, scene: project.FirstScene}
	plugins := []core.Plugin{store.NewPlugin(), types{}, cameraType{}, assets.NewPlugin(assets.Config{Source: src}), physics.NewPlugin(), gameplay.Plugin{Before: []string{scripting.UpdateSystem}}, scripting.NewPlugin(), g, host}
	a := core.NewApp(withDiagnostics(plugins, 60, false, diagnostics.Config{})...)
	if err := g.offerRuntime(a, host); err != nil {
		t.Fatal(err)
	}
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Shutdown(); err != nil {
			t.Fatal(err)
		}
	}()
	p := a.MustResource[*agent.Playable]()
	code, ok := p.Controls.FirstBinding("", "forward", core.DeviceKeyboard)
	if !ok || code != platform.KeyUp {
		t.Fatalf("wrong forward key %d", code)
	}
	before := p.See().(runtimeplay.State)
	launch := &runtimeplay.Startup{Scene: project.FirstScene, FirstPresent: time.Second}
	g.monitor.Startup = launch
	restore, err := p.Mark()
	if err != nil {
		t.Fatal(err)
	}
	a.Input().Push(core.InputEvent{Source: core.SourceAgent, Kind: core.InputPress, Device: core.DeviceKeyboard, Code: code})
	for range 30 {
		if err := a.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
	}
	now := p.See().(runtimeplay.State)
	d := p.History().(runtimeplay.Log).Diagnosis
	if d == nil || d.Frames == 0 || d.Scene != g.scene || d.Budget != time.Second/60 {
		t.Fatal("missing scene diagnosis", d)
	}
	for _, q := range []agent.PlayProfileParams{{GroupBy: "system", Sort: "p95", Limit: 1}, {GroupBy: "frame", Sort: "work", Limit: 1}} {
		reply, err := p.Profile(q)
		if err != nil {
			t.Fatal(err)
		}
		page := reply.(runtimeplay.EnginePage)
		if page.Diagnosis != *d || page.Scene != g.scene || page.Next != 1 || page.Matches < 2 || !reflect.DeepEqual(now, p.See()) {
			t.Fatal("invalid host scope", page)
		}
		if q.GroupBy == "frame" && (len(page.Frames) != 1 || page.Frames[0].Frame != d.WorstFrame || page.Frames[0].Top != d.WorstSystem) {
			t.Fatal(page)
		}
		if q.GroupBy == "system" && (len(page.Systems) != 1 || page.Systems[0].Name == "" || page.Systems[0].Calls == 0) {
			t.Fatal(page)
		}
	}
	renderer := &runtimeRenderer{}
	a.SetResource[gfx.Renderer](renderer)
	raw, err := p.Profile(agent.PlayProfileParams{Limit: 1, BaselineID: "capture"})
	if err != nil {
		t.Fatal(err)
	}
	profile := raw.(runtimeplay.ProfileResult)
	if profile.Game == nil || profile.Game.Runtime.Version == "" || profile.Game.Runtime.AllocationTracking != allocs.Enabled {
		t.Fatal("missing Go runtime data", profile.Game)
	}
	if _, err := p.Profile(agent.PlayProfileParams{Sort: "allocated"}); err == nil {
		t.Fatal("reported allocations without a sample")
	}
	if profile.RayTracing != nil {
		t.Fatal("reported traversal before the first render")
	}
	renderer.frames = 9
	if profile.Startup == nil || *profile.Startup != *launch {
		t.Fatal("profile lost the launch measurement", profile.Startup)
	}
	if profile.Scene != g.scene || profile.Scope != "standalone_game" || profile.Diagnosis == nil || *profile.Diagnosis != *d || len(profile.Objects) != 1 || profile.RAM == 0 || !reflect.DeepEqual(now, p.See()) {
		t.Fatal("invalid standalone measurement", profile)
	}
	compare := agent.PlayProfileParams{BaselineID: profile.BaselineID, Sort: "growth"}
	delta, err := p.Profile(compare)
	a.RemoveResource[gfx.Renderer]()
	if err != nil || delta.(runtimeplay.ProfileResult).Changes == nil || *delta.(runtimeplay.ProfileResult).Change != 0 {
		t.Fatal(delta, err)
	}
	if rt := delta.(runtimeplay.ProfileResult).RayTracing; rt == nil || rt.Traversal != "hardware" || !rt.HardwareRequested || rt.Frame != 9 {
		t.Fatal("missing standalone ray tracing status", rt)
	}
	if _, err := p.Profile(agent.PlayProfileParams{Sort: "logic"}); err == nil {
		t.Fatal("returned untimed ranking")
	}
	sample, err := p.Profile(agent.PlayProfileParams{SampleTicks: 2})
	if err != nil {
		t.Fatal(err)
	}
	run := sample.(runtimeplay.ProfileResult)
	if run.Remaining != 2 || run.Timed != 0 || run.AfterTick == nil || *run.AfterTick != now.Tick || run.Game == nil || run.Game.HeapBytes == 0 || !reflect.DeepEqual(now, p.See()) {
		t.Fatal(run)
	}
	if _, err := p.Profile(agent.PlayProfileParams{SampleTicks: 1}); err == nil {
		t.Fatal("replaced a running sample")
	}
	if err := a.Frame(60 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	sample, err = p.Profile(agent.PlayProfileParams{Sort: "logic"})
	if err != nil {
		t.Fatal(err)
	}
	run = sample.(runtimeplay.ProfileResult)
	if allocs.Enabled {
		if _, err := p.Profile(agent.PlayProfileParams{Sort: "allocated"}); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Profile(agent.PlayProfileParams{GroupBy: "system", Sort: "allocated"}); err != nil {
			t.Fatal(err)
		}
	}
	if run.Remaining != 0 || run.Timed != 2 || run.Trigger != "request" || run.Tick <= *run.AfterTick+run.Timed || run.Seconds <= 0 {
		t.Fatal(run)
	}
	if r := p.History().(runtimeplay.Log).Logic; r == nil || r.Timed != 2 || r.Scene != g.scene {
		t.Fatal("missing timing summary", r)
	}
	if _, err = p.Profile(agent.PlayProfileParams{SampleTicks: 20}); err != nil {
		t.Fatal(err)
	}
	if now.Position[2] >= before.Position[2] || now.Tick <= before.Tick || now.Scene != project.FirstScene {
		t.Fatal(now)
	}
	for range 2 {
		if err := restore(); err != nil {
			t.Fatal(err)
		}
		if got := p.See(); !reflect.DeepEqual(got, before) {
			t.Fatal("did not restore spawn", got)
		}
		if d := p.History().(runtimeplay.Log).Diagnosis; d == nil || d.Frames != 0 || d.Status != "no_data" {
			t.Fatal("diagnosis crossed replay boundary", d)
		}
		if g.timing != nil || p.History().(runtimeplay.Log).Logic != nil {
			t.Fatal("restore retained timing")
		}
		if _, err := p.Profile(compare); err == nil {
			t.Fatal("baseline crossed replay boundary")
		}
		if s := p.History().(runtimeplay.Log).Startup; s == nil || *s != *launch {
			t.Fatal("restore lost the launch measurement", s)
		}
		for range 30 {
			if err := a.Frame(time.Second / 60); err != nil {
				t.Fatal(err)
			}
		}
		if got := p.See(); !reflect.DeepEqual(got, now) {
			t.Fatal("different physics after restore", got)
		}
	}
	if err := g.change(a, project.FirstScene); err != nil {
		t.Fatal(err)
	}
	after := p.See().(runtimeplay.State)
	raw, err = p.Profile(agent.PlayProfileParams{GroupBy: "asset"})
	if err != nil || raw.(runtimeplay.ProfileResult).Diagnosis.Status != "no_data" {
		t.Fatal("stale scene diagnosis", raw, err)
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	if got := p.See(); !reflect.DeepEqual(got, before) {
		t.Fatal("did not rebind the new world", got)
	}
	if after.Position != before.Position {
		t.Fatal("stale world", after.Position)
	}
}
