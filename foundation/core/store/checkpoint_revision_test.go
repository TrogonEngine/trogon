package store_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// Replay the same pending command, with the same precondition, from the same boundary.
func TestCheckpointPendingPrecondition(t *testing.T) {
	for _, tc := range []struct {
		name        string
		queuedFirst bool
		wantRev     uint64
	}{
		{"current", false, 1},
		{"stale", false, 0},
		{"next write", true, 1},
		{"one too far", true, 2},
		{"already stale", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := startApp(t, nil)
			w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, StepOnly: true})
			if err != nil {
				t.Fatal(err)
			}
			s, ok := cw.StoreOf(w)
			if !ok {
				t.Fatal("missing store")
			}
			id := worldtest.ID(1)
			e, err := s.Spawn(id)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Add(e, worldtest.BodyComponentID); err != nil {
				t.Fatal(err)
			}
			cmd := func(x float32) core.Command {
				return core.SetField(id, worldtest.BodyComponentID, 1, core.Vec3Value([3]float32{x, 0, 0}))
			}
			// Write before capture or leave that same write queued for tick 1.
			firstWrite := &core.Batch{Author: agent, Commands: []core.Command{cmd(1)}}
			ticks := 1
			if tc.queuedFirst {
				_, err = w.Commands().Submit(firstWrite)
				ticks = 2
			} else {
				_, err = w.Commands().Apply(firstWrite)
			}
			if err != nil {
				t.Fatal(err)
			}
			_, err = w.Commands().Submit(&core.Batch{
				Tick: uint64(ticks), Author: agent, Commands: []core.Command{cmd(2)},
				Preconditions: []core.Precondition{{Entity: id, Revision: tc.wantRev}},
			})
			if err != nil {
				t.Fatal(err)
			}
			cp, err := w.CheckpointResources()
			if err != nil {
				t.Fatal(err)
			}
			var results []error
			w.Commands().OnResult(func(r *core.BatchResult) { results = append(results, r.Err) })
			var first uint64
			for pass := range 3 {
				if pass > 0 {
					if err := w.RestoreResources(cp); err != nil {
						t.Fatal(err)
					}
					if err := w.SetTick(0); err != nil {
						t.Fatal(err)
					}
				}
				before := w.Commands().Revision()
				results = results[:0]
				if err := w.RequestTicks(ticks); err != nil {
					t.Fatal(err)
				}
				for range ticks {
					frame(t, app)
				}
				if len(results) != ticks || tc.queuedFirst && results[0] != nil {
					t.Fatalf("pass %d: unexpected results %v", pass, results)
				}
				if pass == 0 {
					first = w.StateHash()
				}
				want := before + uint64(ticks)
				if tc.wantRev != 1 {
					want--
				}
				if got := results[ticks-1]; (got == nil) != (tc.wantRev == 1) || w.StateHash() != first || w.Commands().Revision() != want {
					t.Fatalf("pass %d: result %v, hash %x want %x, revision %d want %d", pass, got, w.StateHash(), first, w.Commands().Revision(), want)
				}
			}
		})
	}
}

// Insert deliberately out of ID order, then change the population before
// reusing the capture. No revision should migrate to another entity.
func TestReusedCheckpointRevisions(t *testing.T) {
	app := startApp(t, nil)
	w, s := createWorld(t, app, "play", core.WorldPlay)
	spawn := func(n int, rev uint64) {
		t.Helper()
		e, err := s.Spawn(worldtest.ID(n))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetRevision(e, rev); err != nil {
			t.Fatal(err)
		}
	}
	spawn(7, 12)
	spawn(9, 18)
	spawn(4, 0)
	cp, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	e, _ := s.Lookup(worldtest.ID(7))
	if err := s.Destroy(e); err != nil {
		t.Fatal(err)
	}
	spawn(1, 5)
	if allocs := testing.AllocsPerRun(10, func() {
		cp, err = w.CheckpointResourcesInto(cp)
		if err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Errorf("reused capture allocated %v times", allocs)
	}
	for range 2 {
		if err := w.RestoreResources(cp); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.Lookup(worldtest.ID(7)); ok {
			t.Fatal("stale entity returned")
		}
		for n, want := range map[int]uint64{1: 5, 9: 18, 4: 0} {
			e, ok := s.Lookup(worldtest.ID(n))
			if !ok || s.Revision(e) != want {
				t.Errorf("entity %d revision = %d, want %d", n, s.Revision(e), want)
			}
			if err := s.SetRevision(e, 99); err != nil {
				t.Fatal(err)
			}
		}
	}
}
