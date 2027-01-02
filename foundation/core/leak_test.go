package core_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// leakControlGroup labels the goroutines the leak gate leaks on purpose.
const leakControlGroup = "leak-control"

// profileRecords writes the named pprof profile at debug level 1 and returns
// its records: one per distinct stack and label set, each holding the
// "# labels:" line, if any, and the frames.
func profileRecords(t *testing.T, name string) []string {
	t.Helper()
	p := pprof.Lookup(name)
	if p == nil {
		t.Skipf("this toolchain has no %q profile", name)
	}
	var b strings.Builder
	if err := p.WriteTo(&b, 1); err != nil {
		t.Fatalf("write %s profile: %v", name, err)
	}
	_, body, _ := strings.Cut(b.String(), "\n") // drop the "total" header
	var recs []string
	for rec := range strings.SplitSeq(body, "\n\n") {
		if rec = strings.TrimSpace(rec); rec != "" {
			recs = append(recs, rec)
		}
	}
	return recs
}

// labelled reports whether a profile record carries the pprof label
// taskgroup=group (or, with prefix, a group name starting with group).
func labelled(rec, group string, prefix bool) bool {
	want := `"taskgroup":"` + group
	if !prefix {
		want += `"`
	}
	return strings.Contains(rec, want)
}

// TestCancelledTaskGroupsLeaveNoGoroutines is the leak gate "cancelled
// TaskGroups leave no goroutines" (blueprint §5.6 gate 5, §4.6), measured
// with Go 1.27's goroutine leak profile. The profile runs a collection that
// finds goroutines blocked on something no running goroutine can reach,
// which can never wake.
//
// The positive control leaks a goroutine on purpose, blocked on a channel
// nobody else can reach, and the gate fails unless the profile reports it.
// Then an App runs services, a Pool and a ThreadExecutor in task groups,
// and is shut down; the gate fails if the leak profile reports any leaked
// goroutine but the control's, or if a goroutine of those groups is still
// alive at all.
func TestCancelledTaskGroupsLeaveNoGoroutines(t *testing.T) {
	t.Run("positive control", func(t *testing.T) {
		task := fmt.Sprintf("blocked-forever-%d", time.Now().UnixNano())
		leakOnPurpose(t, task)
		deadline := time.Now().Add(10 * time.Second)
		for {
			for _, rec := range profileRecords(t, "goroutineleak") {
				if labelled(rec, leakControlGroup, false) && strings.Contains(rec, `"task":"`+task+`"`) {
					t.Logf("the leak profile reports the deliberate leak:\n%s", rec)
					return
				}
			}
			if time.Now().After(deadline) {
				t.Fatal("the goroutine leak profile does not report a goroutine blocked forever on an unreachable channel")
			}
			time.Sleep(10 * time.Millisecond)
		}
	})

	t.Run("no leaks after shutdown", func(t *testing.T) {
		runGroupsAndShutDown(t)

		// A task's labels are gone once its function returns, so a
		// labelled goroutine is one still inside a task. Allow a moment
		// for goroutines that have just let go to be descheduled.
		deadline := time.Now().Add(10 * time.Second)
		for {
			var live []string
			for _, rec := range profileRecords(t, "goroutine") {
				if labelled(rec, "gate-", true) {
					live = append(live, rec)
				}
			}
			if len(live) == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("goroutines of shut-down task groups are still alive:\n%s", strings.Join(live, "\n\n"))
			}
			time.Sleep(10 * time.Millisecond)
		}

		runtime.GC()
		var leaks []string
		for _, rec := range profileRecords(t, "goroutineleak") {
			if !labelled(rec, leakControlGroup, false) {
				leaks = append(leaks, rec)
			}
		}
		if len(leaks) > 0 {
			t.Fatalf("the goroutine leak profile reports leaked goroutines:\n%s", strings.Join(leaks, "\n\n"))
		}
	})
}

// leakOnPurpose starts a task that blocks for good on a channel only its
// own stack refers to, and gives up on it.
func leakOnPurpose(t *testing.T, task string) {
	t.Helper()
	g := core.NewTaskGroup(context.Background(), leakControlGroup, nil)
	err := g.Go(task, func(context.Context) error {
		unreachable := make(chan struct{})
		<-unreachable
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Shutdown(10 * time.Millisecond); !errors.Is(err, core.ErrTaskTimeout) {
		t.Fatalf("Shutdown of the control = %v, want ErrTaskTimeout", err)
	}
}

// runGroupsAndShutDown runs an App whose plugin owns a group of services, a
// Pool and a ThreadExecutor, plus a Pool and an executor in a group of the
// caller's own, for a few frames, and shuts everything down. All their
// groups are named "gate-...".
func runGroupsAndShutDown(t *testing.T) {
	t.Helper()
	var pool *core.Pool
	var ex *core.ThreadExecutor
	var restarts atomic.Int32
	restarted := make(chan struct{})
	services := &fake{id: "services"}
	services.onBuild = func(app *core.App) error {
		return app.AddSystem(core.Update, core.System{Name: "gate.work", Run: func(ctx *core.SystemCtx) {
			var n atomic.Int64
			pool.For(1000, 10, func(_, lo, hi int) { n.Add(int64(hi - lo)) })
			if n.Load() != 1000 {
				t.Errorf("the loop covered %d of 1000", n.Load())
			}
			if err := ex.Call(ctx.Context(), func() error { return nil }); err != nil {
				t.Errorf("Call: %v", err)
			}
		}})
	}
	services.onInit = func(app *core.App) error {
		g, err := app.NewTaskGroup("gate-services", nil)
		if err != nil {
			return err
		}
		if pool, err = core.NewPool(g, 4); err != nil {
			return err
		}
		if ex, err = core.StartThreadExecutor(g, "gate-thread", 0); err != nil {
			return err
		}
		errs := []error{
			g.Go("ticker", func(ctx context.Context) error {
				tk := time.NewTicker(time.Millisecond)
				defer tk.Stop()
				for {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-tk.C:
					}
				}
			}),
			core.Supervise(g, core.ServiceConfig{Name: "writer", Policy: core.Restart}, func(ctx context.Context) error {
				if restarts.Add(1) == 1 {
					return errors.New("disk hiccup")
				}
				close(restarted)
				<-ctx.Done()
				return nil
			}),
			// An agent connection: waits in Do, and is still waiting
			// when the App shuts down.
			g.Go("agent", func(ctx context.Context) error {
				for app.Do(ctx, func() error { return nil }) == nil {
				}
				<-ctx.Done()
				return nil
			}),
		}
		return errors.Join(errs...)
	}

	app := core.NewApp(services)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	own := core.NewTaskGroup(context.Background(), "gate-own", nil)
	ownPool, err := core.NewPool(own, 3)
	if err != nil {
		t.Fatal(err)
	}
	ownEx, err := core.StartThreadExecutor(own, "gate-own-thread", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := (core.ManualDriver{Frames: 20}).Drive(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	ownPool.For(100, 10, func(int, int, int) {})
	if err := ownEx.Call(t.Context(), func() error { return nil }); err != nil {
		t.Fatal(err)
	}

	// Ensure shutdown tests a live restarted writer, even on a busy host.
	select {
	case <-restarted:
	case <-time.After(10 * time.Second):
		t.Fatal("writer did not restart")
	}
	if err := app.Shutdown(); err != nil {
		t.Fatalf("App.Shutdown: %v", err)
	}
	if err := own.Shutdown(10 * time.Second); err != nil {
		t.Fatalf("Shutdown of the caller's group: %v", err)
	}
	if restarts.Load() != 2 {
		t.Errorf("the supervised service ran %d times, want 2", restarts.Load())
	}
}
