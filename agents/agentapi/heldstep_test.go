//go:build agentapi

package agentapi_test

import (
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
