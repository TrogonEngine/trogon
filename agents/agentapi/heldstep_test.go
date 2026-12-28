//go:build agentapi

package agentapi_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/agents/agentapi"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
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
