//go:build agentapi

package agentapi_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// A workspace steps also while the game stands still, as for a window without
// the focus.
func TestStepWhileGameHeld(t *testing.T) {
	h := newFreeHarness(t, agentapi.Config{Limits: agent.Limits{RequestTimeoutMS: 2000}}, &corridor{})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:x"}, nil)
	onApp(t, h, func() {
		if err := h.app.SetAppState(core.AppSuspended); err != nil {
			t.Error(err)
		}
	})
	var r agent.SimResult
	c.ok(agent.MethodSimStep, agent.StepParams{World: "ws:x", Ticks: 3}, &r)
	if r.Tick != 3 {
		t.Errorf("the workspace is at tick %d, want 3", r.Tick)
	}
	c.play(agent.MethodPlayDo, steps(agent.PlayStep{Ticks: 1}))
}

// A step that passes its deadline takes back the ticks that have not run: the
// world stands still afterwards, and a smaller step is not held up by them.
func TestLateStepLeavesNoTicks(t *testing.T) {
	h := newFreeHarness(t, agentapi.Config{Limits: agent.Limits{RequestTimeoutMS: 400}})
	c := h.session("a", tokenA)
	const name = "ws:x"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: name}, nil)
	err := c.fail(agent.MethodSimStep, agent.StepParams{World: name, Ticks: 1000}, core.CodeQuota)
	var tick, pending int
	onApp(t, h, func() {
		w, _ := h.app.World(name)
		tick, pending = int(w.Tick()), w.PendingTicks()
	})
	if want := fmt.Sprintf("after %d of 1000 ticks", tick); pending != 0 || !strings.Contains(err.Message, want) {
		t.Errorf("%d ticks are left; %q does not say %q", pending, err.Message, want)
	}
	var r agent.SimResult
	c.ok(agent.MethodSimStep, agent.StepParams{World: name, Ticks: 3}, &r)
	if int(r.Tick) != tick+3 {
		t.Errorf("3 ticks after tick %d came to %d", tick, r.Tick)
	}
}

// A restore drops the ticks that a step still waits for. That step fails at
// once, and does not take back the ticks of a later one.
func TestRestoreDuringStep(t *testing.T) {
	h := newHarness(t, agentapi.Config{Limits: agent.Limits{RequestTimeoutMS: 3000}})
	a, b := h.session("a", tokenA), h.session("b", tokenB)
	const name = "pie"
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: name}, nil)
	var snap, r agent.SimResult
	b.ok(agent.MethodSimSnapshot, agent.SnapshotParams{World: name}, &snap)
	began := time.Now()
	late := make(chan agent.Response, 1)
	go func() { late <- a.call(agent.MethodSimStep, agent.StepParams{World: name, Ticks: 30_000}) }()
	for running := false; !running; {
		onApp(t, h, func() { running = h.app.Clock().RequestedTicks() > 0 })
	}
	b.ok(agent.MethodSimRestore, agent.RestoreParams{World: name, Snapshot: snap.Snapshot}, nil)
	b.ok(agent.MethodSimStep, agent.StepParams{World: name, Ticks: 3}, &r)
	if r.Tick != snap.Tick+3 {
		t.Errorf("3 ticks after %d came to %d", snap.Tick, r.Tick)
	}
	if r := <-late; r.Error == nil || r.Error.Data == nil || r.Error.Data.Code != core.CodeConflict {
		t.Errorf("after %v the step answered %v", time.Since(began), r.Error)
	}
}
