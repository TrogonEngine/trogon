//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	request "github.com/trogonengine/trogon/authoring/agents/internal/params"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/testing/playtest"
)

// Farm lets sim.farm run one scenario over many seeds, each in its own
// world, in parallel worker processes (blueprint §10 "Farm and
// diagnostics", §4.7, M5.5).
type Farm struct {
	// Dir is the scenario corpus sim.farm reads a saved scenario from;
	// empty refuses names, so only inline scenarios run.
	Dir string
	// Run runs the scenario's bytes once per seed, with the scenario's
	// seed replaced, on at most workers processes (0: the host's
	// default). Its results follow the order of seeds. Past ctx's
	// deadline it returns the seeds that finished, Truncated. Its error
	// is for an invalid request, a farm that cannot start, or
	// cancellation.
	Run func(ctx context.Context, name string, data []byte, seeds []uint64, workers int) (playtest.FarmReport, error)
	// Ticks, if set, estimates the ticks one seed of the scenario runs.
	// sim.farm charges that times the seeds to the session's tick quota
	// (limits.ticks) before Run starts. Nil charges max_step_ticks per
	// seed, the most one sim.step may run. Its error is for an invalid
	// request or cancellation.
	Ticks func(ctx context.Context, name string, data []byte) (int64, error)
}

// farmMargin is the part of a call's deadline kept back from the farm,
// so a truncated report still reaches the agent in time.
const farmMargin = 2 * time.Second

// farmSeed is one seed's outcome.
type farmSeed struct {
	Seed uint64        `json:"seed"`
	Case playtest.Case `json:"case"`
	// Passed: the scenario passed with this seed.
	Passed bool `json:"passed"`
	// Crashed: the worker process died running this seed.
	Crashed bool `json:"crashed,omitempty"`
}

// simFarm runs a saved or inline scenario over seeds, within the call or
// as a job.
func (p *Plugin) simFarm(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	in, err := decode[request.Farm](params)
	if err != nil {
		return nil, err
	}
	f := p.cfg.Farm
	if f == nil || f.Run == nil {
		return nil, errorf(core.CodeNotFound, "this host runs no farm")
	}
	switch {
	case len(in.Seeds) == 0:
		return nil, errorf(core.CodeInvalid, "give the seeds to run")
	case len(in.Seeds) > p.limits.MaxFarmSeeds:
		return nil, errorf(core.CodeQuota, "%d seeds; the limit is %d (max_farm_seeds): split the call", len(in.Seeds), p.limits.MaxFarmSeeds)
	case in.Workers < 0:
		return nil, errorf(core.CodeInvalid, "workers must not be negative")
	case len(in.Scenario) == 0 && in.Name == "":
		return nil, errorf(core.CodeInvalid, "give the name of a saved scenario or an inline scenario")
	case len(in.Scenario) == 0 && f.Dir == "":
		return nil, errorf(core.CodeNotFound, "this host has no saved scenarios; send the scenario inline")
	}
	data := []byte(in.Scenario)
	switch {
	case len(data) > 0 && in.Name == "":
		in.Name = "inline"
	case len(data) == 0:
		data, err = readScenario(f.Dir, in.Name)
		if errors.Is(err, errBadName) {
			return nil, errorf(core.CodeInvalid, "invalid scenario name %q", in.Name)
		}
		if err != nil {
			return nil, errorf(core.CodeNotFound, "no saved scenario %q", in.Name)
		}
	}
	per := int64(p.limits.MaxStepTicks)
	if f.Ticks != nil {
		if per, err = f.Ticks(ctx, in.Name, data); err != nil {
			return nil, scenarioError(ctx, err)
		}
	}
	if in.Job { // refuse before charging
		if err := c.sess.jobs.room(p.limits.MaxJobs, p.now()); err != nil {
			return nil, err
		}
	}
	// Each seed is a world of its own: charge them all before any starts.
	if err := c.sess.ticks.take(max(min(per, 1<<40), 1)*int64(len(in.Seeds)), p.now(), "simulation ticks"); err != nil {
		return nil, err
	}
	run := func(ctx context.Context) (any, error) { return runFarm(ctx, f, in.Name, data, in.Seeds, in.Workers) }
	if in.Job {
		return p.startJob(c.sess, agent.MethodSimFarm, run)
	}
	return run(ctx)
}

// runFarm runs a checked sim.farm within ctx: a call's, or a job's.
func runFarm(ctx context.Context, f *Farm, name string, data []byte, seeds []uint64, workers int) (any, error) {
	run := ctx
	if d, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		run, cancel = context.WithDeadline(ctx, d.Add(-min(farmMargin, time.Until(d)/10)))
		defer cancel()
	}
	rep, err := f.Run(run, name, data, seeds, workers)
	if err != nil {
		return nil, scenarioError(ctx, err)
	}
	out := struct {
		Results   []farmSeed `json:"results"`
		ElapsedMS int64      `json:"elapsed_ms"`
		Workers   int        `json:"workers"`
		Started   int        `json:"started"` // processes started; the rest were kept from earlier calls
		Restarts  int        `json:"restarts,omitempty"`
		Truncated bool       `json:"truncated,omitempty"`
	}{Results: make([]farmSeed, len(rep.Results)), ElapsedMS: rep.Elapsed.Milliseconds(), Workers: rep.Workers, Started: rep.Started, Restarts: rep.Restarts, Truncated: rep.Truncated}
	for i, r := range rep.Results {
		out.Results[i] = farmSeed{Seed: r.Seed, Case: r.Case, Passed: r.Case.Failure == "", Crashed: r.Crashed}
	}
	return out, nil
}
