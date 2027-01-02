package core_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// A request queued against a world is dropped when the world is restored
// (a new epoch) or destroyed before the safe point; one queued after runs
// (blueprint §15, "PIE Stop or restore with app.Do thunks in flight").
func TestWorldDoDiscardedOnNewEpoch(t *testing.T) {
	for _, change := range []string{"restart", "destroy"} {
		t.Run(change, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				app := start(t, nil)
				w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
				if err != nil {
					t.Fatal(err)
				}
				var wg sync.WaitGroup
				var doErr error
				ran, posted := false, false
				e0 := w.Epoch()
				wg.Go(func() { doErr = w.Do(t.Context(), func() error { ran = true; return nil }) })
				synctest.Wait()
				if err := w.Post(func() { posted = true }); err != nil {
					t.Fatal(err)
				}
				if change == "restart" {
					w.Restarted()
				} else if err := app.DestroyWorld(w); err != nil {
					t.Fatal(err)
				}
				if w.Epoch() == e0 {
					t.Fatal("the epoch did not change")
				}
				if err := app.Frame(0); err != nil {
					t.Fatal(err)
				}
				wg.Wait()
				if ran || posted || !errors.Is(doErr, core.ErrWorldChanged) || core.CodeOf(doErr) != core.CodeConflict {
					t.Fatalf("ran %v, posted %v, Do = %v (code %s); want neither ran and ErrWorldChanged with conflict", ran, posted, doErr, core.CodeOf(doErr))
				}
				if change == "destroy" {
					return
				}
				wg.Go(func() { doErr = w.Do(t.Context(), func() error { ran = true; return nil }) })
				synctest.Wait()
				if err := app.Frame(0); err != nil {
					t.Fatal(err)
				}
				wg.Wait()
				if !ran || doErr != nil {
					t.Fatalf("a request in the new epoch: ran %v, Do = %v", ran, doErr)
				}
			})
		})
	}
}

// Release the worker after a real checkpoint restore or a play-world
// teardown. Both queues must discard the old epoch independently.
func TestWorldEpochStopAndRestore(t *testing.T) {
	for _, stop := range []bool{false, true} {
		name := "restore"
		if stop {
			name = "stop"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				check := func(err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
				}
				app := start(t, nil)
				w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
				check(err)
				cp, err := w.CheckpointResources()
				check(err)
				tasks := core.NewTaskGroup(t.Context(), "epoch", nil)
				defer func() { check(tasks.Shutdown(time.Second)) }()
				jobs := core.NewFixedJobs[int](tasks, w.Epoch, func(uuid.UUID) bool { return true })
				release := make(chan struct{})
				check(jobs.Async("old", uuid.UUID{1}, 1, 3, func(ctx context.Context) (int, error) {
					select {
					case <-ctx.Done():
						return 0, ctx.Err()
					case <-release:
						return 1, nil
					}
				}))
				ran := false
				var wg sync.WaitGroup
				var doErr error
				wg.Go(func() { doErr = w.Do(t.Context(), func() error { ran = true; return nil }) })
				synctest.Wait()
				if stop {
					check(app.DestroyWorld(w))
				} else {
					check(w.RestoreResources(cp))
				}
				close(release)
				synctest.Wait()
				check(app.Frame(0))
				wg.Wait()
				if ran || !errors.Is(doErr, core.ErrWorldChanged) {
					t.Fatal("stale request", ran, doErr)
				}
				check(jobs.Join(4, func(uuid.UUID, int, error) { t.Fatal("stale job delivered") }))
				if jobs.Len() != 0 {
					t.Fatal("stale job retained")
				}
				if !stop {
					check(jobs.Async("new", uuid.UUID{1}, 4, 3, func(context.Context) (int, error) { return 2, nil }))
					got := 0
					check(jobs.Join(7, func(_ uuid.UUID, v int, err error) { check(err); got = v }))
					if got != 2 {
						t.Fatal("new job lost")
					}
				}
			})
		})
	}
}
