//go:build agentapi

package agentapi

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// scanCounter counts the looks at the whole world.
type scanCounter struct {
	*memEntities
	scans int
}

func (s *scanCounter) Each(fn func(uuid.UUID) bool) { s.scans++; s.memEntities.Each(fn) }

// A batch of despawns looks at the whole world once, not once for each, and
// still follows what the batch hangs elsewhere in between.
func TestDespawnsScanTheWorldOnce(t *testing.T) {
	reg := core.NewApp().Schemas()
	e := &scanCounter{memEntities: newMemEntities(reg)}
	b := structEdit{ws: &worldState{reg: reg, ents: e}, rev: 1}
	do := func(op string, id, parent uuid.UUID) {
		t.Helper()
		if err := b.apply(structOp{op: op, entity: id, parent: parent}); err != nil {
			t.Fatal(err)
		}
	}
	var none uuid.UUID
	ids := make([]uuid.UUID, 50)
	for i := range ids {
		ids[i] = uuid.NewV4()
		do(agent.OpSpawn, ids[i], none)
	}
	b.undo = nil
	for _, id := range ids[:40] {
		do(agent.OpDespawn, id, none)
	}
	late := uuid.NewV4()
	do(agent.OpReparent, ids[41], ids[40])
	do(agent.OpReparent, ids[42], ids[40])
	do(agent.OpReparent, ids[42], none)
	do(agent.OpSpawn, late, ids[41])
	do(agent.OpDespawn, ids[40], none) // takes ids[41] and late
	if e.scans != 1 {
		t.Errorf("%d scans for 41 despawns", e.scans)
	}
	if e.Len() != 8 || e.Has(late) || !e.Has(ids[42]) || len(b.despawned) != 43 {
		t.Errorf("%d entities are left, %d despawned", e.Len(), len(b.despawned))
	}
	for i := len(b.undo) - 1; i >= 0; i-- {
		if err := b.undo[i](); err != nil {
			t.Fatal(err)
		}
	}
	if e.Len() != 50 || e.Parent(ids[41]) != none {
		t.Errorf("the undo left %d entities", e.Len())
	}
}
