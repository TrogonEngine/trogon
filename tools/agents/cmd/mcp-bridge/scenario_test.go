package main

import (
	"encoding/json"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/testing/playtest/scenario"
)

func TestLiveScenarioBudget(t *testing.T) {
	b := scenario.Budget{FrameMS: 10, HeapBytes: 1000}
	var r liveResult
	for _, sample := range []agent.PlayCost{{FrameMS: 8, HeapBytes: 10}, {FrameMS: 4, HeapBytes: 33}} {
		if why := r.measure(sample, b); why != "" {
			t.Fatal(why)
		}
	}
	if r.Cost == nil || r.Cost.FrameMS != 8 || r.Cost.HeapBytes != 33 {
		t.Fatal(r.Cost)
	}
	if r.measure(agent.PlayCost{FrameMS: 11, HeapBytes: 12}, b) == "" {
		t.Fatal("late slow frame passed")
	}
	var fresh liveResult
	if fresh.measure(agent.PlayCost{FrameMS: 1, HeapBytes: 12}, b) != "" || fresh.measure(agent.PlayCost{}, b) == "" {
		t.Fatal("measurements leaked or were silently skipped")
	}
}

func TestLiveScenarioValidation(t *testing.T) {
	look := agent.PlayResult{Actions: []agent.PlayAction{{Name: "jump"}, {Name: "fire", Off: true}}, State: json.RawMessage(`{"scene":"a","mode":"3d","health":8}`)}
	plan := scenario.Plan{Steps: []scenario.Step{{Action: "jump", Ticks: 3, Expect: "healthy"}}, Repeat: 2, Scene: "a", Mode: "3d", Checks: map[string]scenario.Predicate{
		"healthy": {At: "/health", Op: "ge", Value: json.RawMessage("8")},
	}}
	q := liveScenario{Plan: plan, Pictures: map[string]string{"2": "second"}}
	tests, err := q.prepare(look)
	if err != nil || len(q.Plan.Steps) != 2 {
		t.Fatal(q, err)
	}
	if why := checkLive(plan.Steps[0], liveState{}, liveState{}, false, look.State, tests["healthy"]); why != "" {
		t.Fatal(why)
	}
	if why := checkLive(plan.Steps[0], liveState{}, liveState{}, false, json.RawMessage(`{"health":7}`), tests["healthy"]); why == "" {
		t.Fatal("incorrect custom check")
	}
	for _, invalid := range []liveScenario{
		{Plan: plan, Pictures: map[string]string{"3": "later"}},
		{Plan: plan, Pictures: map[string]string{"1": "same", "2": "same"}},
		{Plan: plan, Record: true},
		{Plan: scenario.Plan{Steps: []scenario.Step{{Action: "jump", Ticks: 3}, {Action: "fire", Ticks: 1}}, Repeat: 1}},
		{Plan: scenario.Plan{Steps: []scenario.Step{{Action: "jump", Ticks: 3, Expect: "absent"}}, Repeat: 1}},
		{Plan: scenario.Plan{Steps: plan.Steps, Repeat: 1, Scene: "b"}},
	} {
		if _, err := invalid.prepare(look); err == nil {
			t.Fatal("bad input", invalid)
		}
	}
}
