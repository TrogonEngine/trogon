//go:build agentapi

package agentapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/testing/playtest"
)

type farmResult struct {
	Results []struct {
		Seed    uint64        `json:"seed"`
		Case    playtest.Case `json:"case"`
		Passed  bool          `json:"passed"`
		Crashed bool          `json:"crashed"`
	} `json:"results"`
	ElapsedMS int64 `json:"elapsed_ms"`
	Workers   int   `json:"workers"`
	Started   int   `json:"started"`
	Restarts  int   `json:"restarts"`
	Truncated bool  `json:"truncated"`
}

// fakeFarm runs the test suite in process: seed 13 crashes, an odd seed
// fails, and a scenario of "slow" waits for the deadline.
func fakeFarm(t *testing.T) (*agentapi.Farm, *[]time.Duration) {
	suite := testSuite()
	suite.CheckFault = nil
	var budgets []time.Duration
	run := func(ctx context.Context, name string, data []byte, seeds []uint64, workers int) (playtest.FarmReport, error) {
		if d, ok := ctx.Deadline(); ok {
			budgets = append(budgets, time.Until(d))
		}
		if strings.Contains(string(data), "host-error") {
			return playtest.FarmReport{}, errors.New("host refused")
		}
		rep := playtest.FarmReport{Workers: max(workers, 1), Started: 1, Elapsed: 3 * time.Millisecond}
		if strings.Contains(string(data), "slow") {
			<-ctx.Done()
			rep.Truncated = true
			return rep, nil
		}
		for _, seed := range seeds {
			c, _, err := suite.RunData(ctx, name, data)
			if err != nil {
				return playtest.FarmReport{}, err
			}
			c.Seed = seed
			r := playtest.SeedResult{Seed: seed, Case: c}
			switch {
			case seed == 13:
				r.Crashed, r.Case.Failure = true, "worker died"
				rep.Restarts++
			case seed%2 == 1:
				r.Case.Failure = "odd seed"
			}
			rep.Results = append(rep.Results, r)
		}
		rep.Trials = len(rep.Results)
		return rep, nil
	}
	ticks := func(_ context.Context, _ string, data []byte) (int64, error) {
		if strings.Contains(string(data), "tick-error") {
			return 0, errors.New("cannot estimate")
		}
		return 30, nil
	}
	return &agentapi.Farm{Dir: t.TempDir(), Run: run, Ticks: ticks}, &budgets
}

// TestSimFarmTickQuota: sim.farm charges the estimated ticks of every
// seed to the session's tick quota, and refuses with quota before the
// farm runs.
func TestSimFarmTickQuota(t *testing.T) {
	farm, budgets := fakeFarm(t)
	h := newHarness(t, agentapi.Config{Farm: farm, Limits: agent.Limits{MaxStepTicks: 50, Ticks: agent.Rate{PerSecond: 0.001, Burst: 100}}})
	c := h.session("reader", tokenR)
	inline := json.RawMessage(`{"ticks":1}`)
	c.ok(agent.MethodSimFarm, map[string]any{"scenario": inline, "seeds": []uint64{1, 2, 3}}, nil) // 90 of 100
	e := c.fail(agent.MethodSimFarm, map[string]any{"scenario": inline, "seeds": []uint64{4}}, core.CodeQuota)
	if !strings.Contains(e.Message, "simulation ticks quota exhausted") {
		t.Errorf("exhausted: %s", e.Message)
	}
	e = c.fail(agent.MethodSimFarm, map[string]any{"scenario": inline, "seeds": []uint64{1, 2, 3, 4}}, core.CodeQuota)
	if !strings.Contains(e.Message, "120 simulation ticks in one call; the limit is 100") {
		t.Errorf("past the burst: %s", e.Message)
	}
	c.fail(agent.MethodSimFarm, map[string]any{"scenario": json.RawMessage(`"tick-error"`), "seeds": []uint64{1}}, core.CodeInvalid)
	if len(*budgets) != 1 {
		t.Fatalf("the farm ran %d times, want once", len(*budgets))
	}
	// Without an estimate each seed costs max_step_ticks.
	farm.Ticks = nil
	h = newHarness(t, agentapi.Config{Farm: farm, Limits: agent.Limits{MaxStepTicks: 50, Ticks: agent.Rate{PerSecond: 0.001, Burst: 100}}})
	c = h.session("reader", tokenR)
	c.ok(agent.MethodSimFarm, map[string]any{"scenario": inline, "seeds": []uint64{1, 2}}, nil)
	c.fail(agent.MethodSimFarm, map[string]any{"scenario": inline, "seeds": []uint64{3}}, core.CodeQuota)
}

func TestSimFarm(t *testing.T) {
	farm, budgets := fakeFarm(t)
	if err := os.WriteFile(filepath.Join(farm.Dir, "ok.json"), []byte(`{"ticks":5}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, agentapi.Config{Farm: farm, Limits: agent.Limits{MaxFarmSeeds: 8}})
	c := h.connect()
	var open agent.OpenResult
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "reader", Token: tokenR, APIVersion: agent.APIVersion}, &open)
	if open.Limits.MaxFarmSeeds != 8 {
		t.Fatalf("advertised max_farm_seeds %d", open.Limits.MaxFarmSeeds)
	}

	// A saved scenario by name, with the read scope only.
	var out farmResult
	c.ok(agent.MethodSimFarm, map[string]any{"name": "ok", "seeds": []uint64{4, 13, 7, 4}, "workers": 2}, &out)
	if len(out.Results) != 4 || out.Workers != 2 || out.Started != 1 || out.Restarts != 1 || out.Truncated || out.ElapsedMS != 3 {
		t.Fatalf("farm %+v", out)
	}
	for i, want := range []struct {
		seed            uint64
		passed, crashed bool
	}{{4, true, false}, {13, false, true}, {7, false, false}, {4, true, false}} {
		r := out.Results[i]
		if r.Seed != want.seed || r.Case.Seed != want.seed || r.Passed != want.passed || r.Crashed != want.crashed || r.Case.Name != "ok" || r.Case.Tick != 5 {
			t.Errorf("result %d: %+v", i, r)
		}
	}
	// Inline, named or not.
	out = farmResult{}
	c.ok(agent.MethodSimFarm, map[string]any{"scenario": json.RawMessage(`{"ticks":2}`), "seeds": []uint64{2}}, &out)
	if len(out.Results) != 1 || out.Results[0].Case.Name != "inline" || !out.Results[0].Passed {
		t.Fatalf("inline %+v", out)
	}
	out = farmResult{}
	c.ok(agent.MethodSimFarm, map[string]any{"name": "mine", "scenario": json.RawMessage(`{"ticks":2}`), "seeds": []uint64{2}}, &out)
	if out.Results[0].Case.Name != "mine" {
		t.Fatalf("named inline %+v", out)
	}
	// The farm gets the call's deadline less a margin for the answer.
	if b := (*budgets)[0]; b <= 0 || b > 58*time.Second {
		t.Fatalf("farm budget %v of the call's 60 s", b)
	}

	c.fail(agent.MethodSimFarm, map[string]any{"name": "ok"}, core.CodeInvalid)
	c.fail(agent.MethodSimFarm, map[string]any{"name": "ok", "seeds": make([]uint64, 9)}, core.CodeQuota)
	c.fail(agent.MethodSimFarm, map[string]any{"name": "ok", "seeds": []uint64{1}, "workers": -1}, core.CodeInvalid)
	c.fail(agent.MethodSimFarm, map[string]any{"seeds": []uint64{1}}, core.CodeInvalid)
	c.fail(agent.MethodSimFarm, map[string]any{"name": "../ok", "seeds": []uint64{1}}, core.CodeInvalid)
	c.fail(agent.MethodSimFarm, map[string]any{"name": "missing", "seeds": []uint64{1}}, core.CodeNotFound)
	c.fail(agent.MethodSimFarm, map[string]any{"scenario": json.RawMessage(`"host-error"`), "seeds": []uint64{1}}, core.CodeInvalid)
	c.fail(agent.MethodSimFarm, map[string]any{"bogus": 1}, core.CodeInvalid)
}

// TestSimFarmTruncated: a farm past its deadline answers in time with the
// seeds that finished and truncated set.
func TestSimFarmTruncated(t *testing.T) {
	farm, budgets := fakeFarm(t)
	h := newHarness(t, agentapi.Config{Farm: farm, Limits: agent.Limits{RequestTimeoutMS: 300}})
	c := h.session("reader", tokenR)
	var out farmResult
	c.ok(agent.MethodSimFarm, map[string]any{"scenario": json.RawMessage(`"slow"`), "seeds": []uint64{1, 2}}, &out)
	if !out.Truncated || len(out.Results) != 0 {
		t.Fatalf("truncated %+v", out)
	}
	if b := (*budgets)[0]; b > 270*time.Millisecond {
		t.Fatalf("farm budget %v of the call's 300 ms", b)
	}
}

func TestSimFarmAccess(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	h.session("reader", tokenR).fail(agent.MethodSimFarm, map[string]any{"scenario": json.RawMessage(`{}`), "seeds": []uint64{1}}, core.CodeNotFound)
	// Without a corpus only inline scenarios run.
	farm, _ := fakeFarm(t)
	farm.Dir = ""
	h = newHarness(t, agentapi.Config{Farm: farm})
	c := h.session("reader", tokenR)
	c.fail(agent.MethodSimFarm, map[string]any{"name": "ok", "seeds": []uint64{1}}, core.CodeNotFound)
	c.ok(agent.MethodSimFarm, map[string]any{"scenario": json.RawMessage(`{"ticks":1}`), "seeds": []uint64{1}}, nil)
	// A session is needed.
	h.connect().fail(agent.MethodSimFarm, map[string]any{"scenario": json.RawMessage(`{}`), "seeds": []uint64{1}}, core.CodeDenied)
}
