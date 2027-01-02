//go:build agentapi

package agentapi_test

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// A game may destroy an entity that still has a child. A batch that spawns
// that ID again and is then taken back leaves the link as it was, and a batch
// that spawns and despawns it takes the child along.
func TestSpawnUnderDanglingChildRollsBack(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, store.NewPlugin())
	c := h.session("a", tokenA)
	const name = "ws:a"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: name}, nil)
	parent, child, prop := uuid.NewV4(), uuid.NewV4(), uuid.NewV4()
	spawn := agent.BatchCommand{Op: agent.OpSpawn, Entity: parent}
	batch := func(dry bool, cmds ...agent.BatchCommand) agent.BatchParams {
		return agent.BatchParams{World: name, DryRun: dry, Commands: cmds}
	}
	c.ok(agent.MethodCmdBatch, batch(false, spawn, agent.BatchCommand{Op: agent.OpSpawn, Entity: child, Parent: parent},
		agent.BatchCommand{Op: agent.OpSpawn, Entity: prop}), nil)
	onApp(t, h, func() {
		w, _ := h.app.World(name)
		st, _ := world.StoreOf(w)
		e, _ := st.Lookup(parent)
		if err := st.Destroy(e); err != nil {
			t.Error(err)
		}
	})
	unchanged := func() {
		t.Helper()
		onApp(t, h, func() {
			w, _ := h.app.World(name)
			st, _ := world.StoreOf(w)
			e, ok := st.Lookup(child)
			p, _ := st.Get(e, world.ParentComponentID).(*world.Parent)
			if st.Len() != 2 || !ok || p == nil || p.Entity != parent {
				t.Errorf("%d entities, the child links to %v", st.Len(), p)
			}
		})
	}
	c.ok(agent.MethodCmdBatch, batch(true, spawn), nil)
	unchanged()
	c.fail(agent.MethodCmdBatch, batch(false, spawn, agent.BatchCommand{Op: agent.OpDespawn, Entity: uuid.NewV4()}), core.CodeNotFound)
	unchanged()
	// The first despawn comes before the missing parent is back.
	all := []agent.BatchCommand{{Op: agent.OpDespawn, Entity: prop}, spawn, {Op: agent.OpDespawn, Entity: parent}}
	c.ok(agent.MethodCmdBatch, batch(true, all...), nil)
	unchanged()
	c.ok(agent.MethodCmdBatch, batch(false, all...), nil)
	var tree agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: name}, &tree)
	if tree.Total != 0 {
		t.Errorf("%d entities are left", tree.Total)
	}
}
