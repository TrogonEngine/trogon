//go:build agentapi

package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// fallPlugin adds a FixedUpdate system that moves every entity of a play
// world down by a random step drawn from the world's generator (keyed by
// world seed, tick, system and entity): a simulation whose state depends
// on the tick as well as on the entities.
type fallPlugin struct{ core.BasePlugin }

func (fallPlugin) ID() string                  { return "test.fall" }
func (fallPlugin) Requires() []core.Capability { return []core.Capability{world.Capability} }

func (fallPlugin) Build(app *core.App) error {
	return app.MustResource[world.Systems]().AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{Name: "test.fall", Before: []string{"world.propagate"}, Writes: core.Types(core.T[world.Transform]())},
		Run: func(ctx *core.SystemCtx, w *core.World, s world.Store) {
			xf := world.Write[world.Transform](ctx, s)
			s.Each([]core.ComponentID{xf.ID()}, func(e world.Entity) bool {
				r := w.Rand(ctx, s.ID(e))
				xf.Get(e).Position[1] -= 0.05 + 0.1*r.Float32()
				return true
			})
		},
	})
}

func startSim(t *testing.T) *agentapi.Plugin {
	t.Helper()
	api := agentapi.NewPlugin(agentapi.Config{StepOnly: true, Tokens: []agentapi.Token{
		{AgentID: "a", Token: token, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeSim}}}})
	app := core.NewApp(store.NewPlugin(), fallPlugin{}, api)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	group := core.NewTaskGroup(context.Background(), "test.driver", nil)
	if err := group.Go("drive", func(ctx context.Context) error {
		return api.Driver(time.Millisecond).Drive(ctx, app)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := group.Shutdown(10 * time.Second); err != nil {
			t.Errorf("driver: %v", err)
		}
		if err := app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return api
}

// TestAgentSimRestoreEquivalence is the restore-equivalence gate through
// the RPC, over the world store and a simulation that moves entities by
// tick-keyed random steps: snapshot, run (steps, batches and a run_until),
// restore, run the same again: the same state hashes, tick for tick.
// sim.reset returns to the state before the first tick.
func TestAgentSimRestoreEquivalence(t *testing.T) {
	api := startSim(t)
	c := connect(t, api)
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: token, APIVersion: agent.APIVersion}, nil)
	const w = "ws:fall"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w, Seed: 5}, nil)
	var cmds []agent.BatchCommand
	for i, y := range []float32{10, 6, 3} {
		cmds = append(cmds, agent.BatchCommand{Op: agent.OpSpawn, Entity: id(i + 1), Components: map[string]map[string]json.RawMessage{
			"world.transform": {"position": raw([3]float32{0, y, 0})}}})
	}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: cmds}, nil)
	var start agent.SimResult
	c.ok(agent.MethodSimStateHash, agent.WorldParams{World: w}, &start)

	c.ok(agent.MethodSimStep, agent.StepParams{World: w, Ticks: 5}, nil)
	var snap agent.SimResult
	c.ok(agent.MethodSimSnapshot, agent.SnapshotParams{World: w}, &snap)
	query := func() agent.QueryResult {
		var q agent.QueryResult
		c.ok(agent.MethodSimQuery, agent.QueryParams{World: w, IDs: []uuid.UUID{id(1), id(2), id(3)}, Components: []string{"world.transform"}}, &q)
		return q
	}
	atSnap := query()

	straight, ranA := playRun(t, c, w)
	for i := 1; i < len(straight); i++ {
		if straight[i] == straight[i-1] {
			t.Fatalf("hashes %d and %d are equal: the simulation does not move", i-1, i)
		}
	}

	var back agent.SimResult
	c.ok(agent.MethodSimRestore, agent.RestoreParams{World: w, Snapshot: snap.Snapshot}, &back)
	if back.Tick != snap.Tick || back.StateHash != snap.StateHash {
		t.Fatalf("restore: tick %d hash %s, checkpoint tick %d hash %s", back.Tick, back.StateHash, snap.Tick, snap.StateHash)
	}
	values := func(q agent.QueryResult) string {
		var out []string
		for _, e := range q.Entities {
			out = append(out, fmt.Sprint(e.ID, e.Components, e.Values))
		}
		return fmt.Sprint(out)
	}
	if got, want := values(query()), values(atSnap); got != want {
		t.Errorf("entities after restore %s, at the checkpoint %s", got, want)
	}
	again, ranB := playRun(t, c, w)
	if !slices.Equal(again, straight) || ranA != ranB {
		t.Errorf("restored run: %q in %d ticks; straight run: %q in %d", again, ranB, straight, ranA)
	}

	var reset agent.SimResult
	c.ok(agent.MethodSimReset, agent.ResetParams{World: w}, &reset)
	if reset.Tick != 0 || reset.StateHash != start.StateHash {
		t.Errorf("reset: tick %d hash %s; before the first tick %s", reset.Tick, reset.StateHash, start.StateHash)
	}
}

// playRun is the run TestAgentSimRestoreEquivalence makes twice: steps,
// batches between them, a run_until and a last step. It returns the state
// hash after each and the ticks run_until ran.
func playRun(t *testing.T, c *client, w string) ([]string, int) {
	t.Helper()
	var hashes []string
	for i := range 4 {
		var s agent.SimResult
		c.ok(agent.MethodSimStep, agent.StepParams{World: w, Ticks: 3}, &s)
		hashes = append(hashes, s.StateHash)
		c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
			{Op: agent.OpSet, Entity: id(2), Component: "world.transform", Field: "position", Value: raw([3]float32{1, 4 + float32(i), 0})},
		}}, nil)
		c.ok(agent.MethodSimStateHash, agent.WorldParams{World: w}, &s)
		hashes = append(hashes, s.StateHash)
	}
	one := 1
	var u agent.SimResult
	c.ok(agent.MethodSimRunUntil, agent.RunUntilParams{World: w, MaxTicks: 500, Until: agent.Predicate{
		Op: agent.PredLt, Entity: id(3), Component: "world.transform", Field: "position", Index: &one, Value: raw(0)}}, &u)
	if !u.Met || u.Ran == 0 || u.Ran >= 500 {
		t.Fatalf("run_until: %+v", u)
	}
	hashes = append(hashes, u.StateHash)
	var s agent.SimResult
	c.ok(agent.MethodSimStep, agent.StepParams{World: w, Ticks: 2}, &s)
	return append(hashes, s.StateHash), u.Ran
}
