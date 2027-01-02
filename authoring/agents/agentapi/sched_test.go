//go:build agentapi

package agentapi_test

// Fair scheduling and workspace limits (blueprint §10; M5.9).

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// humanPlugin stands for the editor's input: a system that runs every
// frame, in the Update stage after the safe point where agent work runs.
type humanPlugin struct {
	core.BasePlugin
	frames *atomic.Int64
}

func (humanPlugin) ID() string { return "test.human" }

func (h humanPlugin) Build(app *core.App) error {
	return app.AddSystem(core.Update, core.System{Name: "test.human.input", Run: func(*core.SystemCtx) { h.frames.Add(1) }})
}

func setField(n int, x float32) agent.BatchCommand {
	return agent.BatchCommand{Op: "set", Entity: id(n), Component: "test.transform", Field: "position", Value: raw([3]float32{x, 0, 0})}
}

// TestFairSchedulingTwoBusySessions: two sessions sending batches as fast
// as they can share the frame's agent budget: no frame that ran two or
// more agent calls spent over 4 ms on them, both sessions progress about
// equally, the human's per-frame input keeps running, and a third session
// asking for a busy sub-scene gets busy.
func TestFairSchedulingTwoBusySessions(t *testing.T) {
	if testing.Short() {
		t.Skip("a timed load test")
	}
	var frames atomic.Int64
	h := newHarness(t, agentapi.Config{Limits: agent.Limits{Calls: agent.Rate{PerSecond: 1e5, Burst: 1e5}}}, humanPlugin{frames: &frames})
	a, b := h.session("a", tokenA), h.session("b", tokenB)
	for i, c := range []*client{a, b} {
		w := fmt.Sprintf("edit:room%d", i+1)
		c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)
		c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: room()}, nil)
	}

	stop := time.Now().Add(700 * time.Millisecond)
	startFrames := frames.Load()
	var counts [2]int
	var wg sync.WaitGroup
	for i, c := range []*client{a, b} {
		wg.Go(func() {
			w := fmt.Sprintf("edit:room%d", i+1)
			for x := 0; time.Now().Before(stop); x++ {
				cmds := make([]agent.BatchCommand, 0, 6)
				for n := 1; n <= 6; n++ {
					cmds = append(cmds, setField(n, float32(x)))
				}
				resp := c.call(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: cmds})
				if resp.Error != nil {
					t.Errorf("%s: %v", w, resp.Error)
					return
				}
				counts[i]++
			}
		})
	}
	// A third writer on a busy sub-scene gets busy meanwhile.
	third := h.session("a", tokenA)
	third.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room2", Commands: []agent.BatchCommand{setField(1, 9)}}, core.CodeBusy)
	wg.Wait()

	st := h.p.SchedulerStats()
	t.Logf("batches %v, frames %d (human %d), agent work per frame max %v, max with two or more calls %v, deferred %d",
		counts, st.Frames, frames.Load()-startFrames, st.Max, st.MaxMulti, st.Deferred)
	if st.MaxMulti > 4*time.Millisecond {
		t.Errorf("a frame ran %v of agent calls; the budget is 4 ms", st.MaxMulti)
	}
	if counts[0] < 20 || counts[1] < 20 || counts[0] > 3*counts[1] || counts[1] > 3*counts[0] {
		t.Errorf("unfair: %v batches", counts)
	}
	if human := frames.Load() - startFrames; human < int64(st.Frames)/2 || human < 20 {
		t.Errorf("the human's input ran %d frames while agents ran %d", human, st.Frames)
	}
}

// TestPingPongPausesAlternatingWriters: two sessions writing the same
// field in turn more than 50 times within 60 s are both paused.
func TestPingPongPausesAlternatingWriters(t *testing.T) {
	h := newHarness(t, agentapi.Config{Limits: agent.Limits{Calls: agent.Rate{PerSecond: 1000, Burst: 1000}}})
	a, b := h.session("a", tokenA), h.session("b", tokenB)
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "pie"}, nil)
	a.ok(agent.MethodCmdBatch, agent.BatchParams{World: "pie", Commands: room()}, nil)
	paused := -1
	for i := range 60 {
		c := []*client{a, b}[i%2]
		resp := c.call(agent.MethodCmdBatch, agent.BatchParams{World: "pie", Commands: []agent.BatchCommand{setField(6, float32(i))}})
		if resp.Error != nil {
			if resp.Error.Data.Code != core.CodeBusy {
				t.Fatalf("write %d: %v", i, resp.Error)
			}
			paused = i
			break
		}
	}
	if paused < 51 || paused > 53 {
		t.Fatalf("paused at write %d, want just after 50 alternations", paused)
	}
	a.fail(agent.MethodWorldList, struct{}{}, core.CodeBusy)
	b.fail(agent.MethodWorldList, struct{}{}, core.CodeBusy)
	for _, s := range h.p.Sessions() {
		if !s.Paused {
			t.Errorf("session %d is not paused", s.Session)
		}
		_ = h.p.Pause(s.Session, false)
	}
	a.ok(agent.MethodWorldList, struct{}{}, nil)
}

// TestIdleWorkspaceExpires: a workspace no call names for 2 h is
// discarded, and the next call naming it says so.
func TestIdleWorkspaceExpires(t *testing.T) {
	// Advance the idle clock without running millions of 5 ms driver frames.
	base := time.Now()
	var elapsed atomic.Int64
	advance := func(d time.Duration) { elapsed.Add(int64(d)) }
	h := newHarness(t, agentapi.Config{Now: func() time.Time {
		return base.Add(time.Duration(elapsed.Load()))
	}})
	a := h.session("a", tokenA)
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:a"}, nil)
	a.ok(agent.MethodSimStep, agent.StepParams{World: "ws:a", Ticks: 1}, nil)
	advance(time.Hour)
	a.ok(agent.MethodSimStep, agent.StepParams{World: "ws:a", Ticks: 1}, nil) // used: its clock restarts
	advance(2*time.Hour - time.Second)
	a.ok(agent.MethodWorldList, struct{}{}, nil)
	a.ok(agent.MethodSimStateHash, agent.WorldParams{World: "ws:a"}, nil)
	advance(2*time.Hour + time.Second)
	a.ok(agent.MethodWorldList, struct{}{}, nil) // the sweep runs from calls
	waitGone(t, a, "ws:a")
	e := a.fail(agent.MethodSimStateHash, agent.WorldParams{World: "ws:a"}, core.CodeNotFound)
	if !strings.Contains(e.Message, "discarded") {
		t.Errorf("no notice of the expiry: %q", e.Message)
	}
}

// TestForkRefusedBeforeAllocating: workspace.fork checks the session's
// quota before it copies anything. With the quota one fork wide, the
// first fork succeeds and the second gets quota, and no ws:2 world is
// created; discarding the first frees its share.
func TestForkRefusedBeforeAllocating(t *testing.T) {
	h := newHarness(t, agentapi.Config{Tokens: []agentapi.Token{{AgentID: "a", Token: tokenA, Scopes: allScopes()}}, Limits: agent.Limits{MaxWorkspaces: 4}}, store.NewPlugin())
	openDoc(t, h)
	h.p.SetWorkspaceQuota(3 << 10) // the one-entity room forks at 2 KiB
	a := h.session("a", tokenA)
	const doc = "edit:room.scene"
	a.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: doc, Workspace: "ws:1"}, nil)
	e := a.fail(agent.MethodWorkspaceFork, agent.ForkParams{World: doc, Workspace: "ws:2"}, core.CodeQuota)
	if !strings.Contains(e.Message, "quota") {
		t.Errorf("message %q", e.Message)
	}
	var list agent.WorldListResult
	a.ok(agent.MethodWorldList, struct{}{}, &list)
	for _, w := range list.Worlds {
		if w.World == "ws:2" {
			t.Fatal("the refused fork created its world")
		}
	}
	a.ok(agent.MethodWorkspaceDiscard, agent.WorkspaceParams{World: "ws:1"}, nil)
	a.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: doc, Workspace: "ws:2"}, nil)
}

func TestDuplicateForkKeepsOriginal(t *testing.T) {
	h := newHarness(t, agentapi.Config{Limits: agent.Limits{MaxWorkspaces: 2}}, store.NewPlugin())
	openDoc(t, h)
	a := h.session("a", tokenA)
	prm := agent.ForkParams{World: "edit:room.scene", Workspace: "ws:original"}
	a.ok(agent.MethodWorkspaceFork, prm, nil)
	a.fail(agent.MethodWorkspaceFork, prm, core.CodeConflict)
	a.ok(agent.MethodWorkspaceDiscard, agent.WorkspaceParams{World: prm.Workspace}, nil)
}
