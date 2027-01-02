package core_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// Rebasing an impossible future revision must never turn it into an
// observed revision via integer wraparound. Refuse before restart.
func TestCheckpointRevisionOverflow(t *testing.T) {
	_, w := stepOnlyApp(t, newStore(entA))
	batch := core.Batch{
		Author:        agent,
		Commands:      []core.Command{core.SetField(entA, bodyID, fPosition, core.Vec3Value([3]float32{1, 0, 0}))},
		Preconditions: []core.Precondition{{Entity: entA, Revision: ^uint64(0)}},
	}
	if _, err := w.Commands().Submit(&batch); err != nil {
		t.Fatal(err)
	}
	c, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	batch.Preconditions = nil
	if _, err = w.Commands().Apply(&batch); err != nil {
		t.Fatal(err)
	}
	epoch, rev := w.Epoch(), w.Commands().Revision()
	if err = w.RestoreResources(c); err == nil {
		t.Fatal("future revision wrapped")
	}
	if w.Epoch() != epoch || w.Commands().Pending() != 1 || w.Commands().Revision() != rev || w.Commands().Dropped() != 0 {
		t.Fatal("failed restore changed the live world")
	}
}
