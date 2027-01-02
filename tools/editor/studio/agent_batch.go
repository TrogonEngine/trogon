package studio

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/trogonengine/trogon/testing/playtest/scenario"
)

// AgentTrial identifies an independent agent's plan for one saved scene.
type AgentTrial struct {
	Name string        `json:"name"`
	Plan scenario.Plan `json:"scenario"`
}

type TrialResult struct {
	Name   string      `json:"name"`
	Report AgentReport `json:"report"`
}

// Batch loads fresh private simulations. The results follow request order.
// No child may change the parent's pinned scene, live controls or report.
func (s *PlaySession) Batch(ctx context.Context, trials []AgentTrial) ([]TrialResult, error) {
	if len(trials) < 1 || len(trials) > 4 {
		return nil, errors.New("choose 1 to 4 agents")
	}
	names := map[string]bool{}
	for _, t := range trials {
		if strings.TrimSpace(t.Name) == "" || len(t.Name) > 64 || names[t.Name] {
			return nil, errors.New("choose a unique short name for each agent")
		}
		names[t.Name] = true
		if t.Plan.Budget != (scenario.Budget{}) {
			return nil, errors.New("measure performance in a single scenario to isolate the process heap and frame time")
		}
		if _, err := t.Plan.Expand(); err != nil {
			return nil, fmt.Errorf("%s: %w", t.Name, err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make([]TrialResult, len(trials))
	var group sync.WaitGroup
	for i, t := range trials {
		group.Go(func() {
			child := NewPlaySession(s.root, s.scene, s.mode)
			r, err := child.RunPlan(ctx, t.Plan, false)
			if err != nil {
				r.Error = err.Error()
			}
			out[i] = TrialResult{Name: t.Name, Report: r}
		})
	}
	group.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
