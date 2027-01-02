package core_test

import (
	"errors"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/trogonengine/trogon/foundation/core"
)

// TestAppDoRunsOnTheFrameGoroutine checks app.Do end to end: a task on
// another goroutine waits in Do, and its thunk runs at the next frame's safe
// point, before the PreUpdate systems, on the goroutine that runs the frame.
func TestAppDoRunsOnTheFrameGoroutine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log []string
		app := start(t, []reg{
			in(core.PreUpdate, "pre", run(func(*core.SystemCtx) { log = append(log, "pre") })),
		})

		var wg sync.WaitGroup
		var doErr error
		wg.Go(func() {
			doErr = app.Do(t.Context(), func() error { log = append(log, "do"); return errors.New("from thunk") })
		})
		synctest.Wait()
		if err := app.Post(func() { log = append(log, "post") }); err != nil {
			t.Fatal(err)
		}
		if len(log) != 0 {
			t.Fatalf("thunks ran before a frame: %v", log)
		}
		if err := app.Frame(0); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if doErr == nil || doErr.Error() != "from thunk" {
			t.Fatalf("Do returned %v, want the thunk's error", doErr)
		}
		if got, want := len(log), 3; got != want || log[0] != "do" || log[1] != "post" || log[2] != "pre" {
			t.Fatalf("frame ran %v, want [do post pre]", log)
		}
	})
}

// TestAppDoOutsideTheRunningLifecycle checks the edges: Do and Post fail
// before Start, and after Shutdown a waiting Do is released and new calls
// fail with ErrDoQueueClosed.
func TestAppDoOutsideTheRunningLifecycle(t *testing.T) {
	app := core.NewApp()
	if err := app.Do(t.Context(), func() error { return nil }); !errors.Is(err, core.ErrLifecycle) {
		t.Fatalf("Do before Start = %v, want ErrLifecycle", err)
	}
	if err := app.Post(func() {}); !errors.Is(err, core.ErrLifecycle) {
		t.Fatalf("Post before Start = %v, want ErrLifecycle", err)
	}

	synctest.Test(t, func(t *testing.T) {
		app := core.NewApp()
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var doErr error
		wg.Go(func() { doErr = app.Do(t.Context(), func() error { return nil }) })
		synctest.Wait()
		if err := app.Shutdown(); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if !errors.Is(doErr, core.ErrDoQueueClosed) {
			t.Fatalf("Do waiting at Shutdown = %v, want ErrDoQueueClosed", doErr)
		}
		if err := app.Post(func() {}); !errors.Is(err, core.ErrDoQueueClosed) {
			t.Fatalf("Post after Shutdown = %v, want ErrDoQueueClosed", err)
		}
	})
}

// TestAppDoReleasedWhenInitFails checks that a task a plugin started in Init,
// waiting in Do, is released when a later plugin's Init fails: no frame will
// ever drain the queue.
func TestAppDoReleasedWhenInitFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		j := &journal{}
		var wg sync.WaitGroup
		var doErr error
		first := &fake{id: "first", provides: caps("a"), j: j, onInit: func(app *core.App) error {
			wg.Go(func() { doErr = app.Do(t.Context(), func() error { return nil }) })
			synctest.Wait()
			return nil
		}}
		second := &fake{id: "second", requires: caps("a"), j: j, initErr: errors.New("boom")}
		app := core.NewApp(first, second)
		if err := app.Start(); err == nil {
			t.Fatal("Start succeeded, want the init error")
		}
		wg.Wait()
		if !errors.Is(doErr, core.ErrDoQueueClosed) {
			t.Fatalf("Do waiting at a failed Start = %v, want ErrDoQueueClosed", doErr)
		}
	})
}
