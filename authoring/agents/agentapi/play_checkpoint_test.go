//go:build agentapi

package agentapi_test

import (
	"errors"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

func TestPlaySaveMarkOptIn(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, &corridor{})
	c := h.session("a", tokenA)
	saved := make(chan string, 4)
	if err := h.app.Do(t.Context(), func() error {
		h.app.MustResource[*agent.Playable]().SaveMark = func(id string) error {
			saved <- id
			if len(saved) == 1 {
				return errors.New("disk full")
			}
			return nil
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	c.ok(agent.MethodPlayTry, agent.PlayTryParams{Plans: []agent.PlayPlan{{Steps: []agent.PlayStep{{Ticks: 2}}}}}, &agent.PlayTryResult{})
	if len(saved) != 0 {
		t.Fatal("try persisted a temporary mark")
	}
	c.fail(agent.MethodPlayMark, struct{}{}, core.CodeConflict)
	c.fail(agent.MethodPlayBack, agent.PlayBackParams{Mark: "m1"}, core.CodeNotFound)
	r := c.play(agent.MethodPlayMark, struct{}{})
	if r.Mark != "m1" || len(saved) != 2 || <-saved != "m1" || <-saved != "m1" {
		t.Fatal("failed checkpoint was published or consumed the next mark", r.Mark)
	}
}
