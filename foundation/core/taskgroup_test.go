package core_test

import (
	"context"
	"errors"
	"fmt"
	"runtime/pprof"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// Every test runs inside a synctest bubble. The bubble uses virtual time, so
// timeouts cost nothing, and it fails the test if any goroutine started
// inside it is still alive at the end: that is the "cancelled TaskGroups
// leave no goroutines" gate.

func TestTaskGroupShutdownCancelsAndWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := core.NewTaskGroup(t.Context(), "assets", nil)

		var stopped atomic.Int32
		for _, name := range []string{"watcher", "loader", "indexer"} {
			err := g.Go(name, func(ctx context.Context) error {
				<-ctx.Done()
				time.Sleep(time.Second) // cleanup takes a while
				stopped.Add(1)
				return ctx.Err()
			})
			if err != nil {
				t.Fatalf("Go(%s): %v", name, err)
			}
		}
		synctest.Wait()
		if got := g.Running(); !slices.Equal(got, []string{"indexer", "loader", "watcher"}) {
			t.Fatalf("Running = %v", got)
		}

		if err := g.Shutdown(5 * time.Second); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if stopped.Load() != 3 {
			t.Fatalf("Shutdown returned with %d of 3 tasks stopped", stopped.Load())
		}
		if got := g.Running(); len(got) != 0 {
			t.Fatalf("Running after Shutdown = %v", got)
		}
	})
}

func TestTaskGroupRecoversPanics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reported atomic.Pointer[core.TaskError]
		g := core.NewTaskGroup(t.Context(), "audio", func(e *core.TaskError) { reported.Store(e) })

		if err := g.Go("mixer", func(context.Context) error { panic("buffer underrun") }); err != nil {
			t.Fatal(err)
		}
		// A healthy task in the same group keeps running after the panic.
		var survived atomic.Bool
		g.Go("decoder", func(ctx context.Context) error {
			<-ctx.Done()
			survived.Store(true)
			return nil
		})
		synctest.Wait()

		err := g.Shutdown(time.Second)
		var te *core.TaskError
		if !errors.As(err, &te) || te.Group != "audio" || te.Task != "mixer" {
			t.Fatalf("Shutdown error = %v; want a TaskError for audio/mixer", err)
		}
		var pe *core.PanicError
		if !errors.As(err, &pe) || pe.Value != "buffer underrun" {
			t.Fatalf("Shutdown error = %v; want a PanicError carrying the panic value", err)
		}
		if !strings.Contains(string(pe.Stack), "taskgroup_test.go") {
			t.Fatalf("panic stack does not point at the task:\n%s", pe.Stack)
		}
		if got := reported.Load(); got != te {
			t.Fatalf("onFailure got %v, want the same TaskError", got)
		}
		if !survived.Load() {
			t.Fatal("the panic stopped another task from finishing")
		}
	})
}

func TestTaskGroupRecordsErrorsButNotCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := core.NewTaskGroup(t.Context(), "journal", nil)
		errDisk := errors.New("disk full")

		g.Go("writer", func(context.Context) error { return errDisk })
		// Returning the context's error after cancellation is a normal stop.
		g.Go("flusher", func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		})
		// The same error before cancellation is a real failure.
		g.Go("early", func(context.Context) error { return context.Canceled })
		synctest.Wait()

		err := g.Shutdown(time.Second)
		if !errors.Is(err, errDisk) {
			t.Fatalf("Shutdown error = %v; want it to wrap the task's error", err)
		}
		if n := strings.Count(err.Error(), "core: task journal/"); n != 2 {
			t.Fatalf("Shutdown reported %d failures, want 2 (writer and early):\n%v", n, err)
		}
		if strings.Contains(err.Error(), "flusher") {
			t.Fatalf("a clean cancellation was reported as a failure:\n%v", err)
		}
	})
}

func TestTaskGroupReportsCleanupFailureJoinedWithCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reported atomic.Pointer[core.TaskError]
		g := core.NewTaskGroup(t.Context(), "journal", func(e *core.TaskError) { reported.Store(e) })
		errFlush := errors.New("flush failed")
		g.Go("writer", func(ctx context.Context) error {
			<-ctx.Done()
			return fmt.Errorf("closing: %w", errors.Join(ctx.Err(), errFlush))
		})
		g.Go("reader", func(ctx context.Context) error {
			<-ctx.Done()
			return errors.Join(fmt.Errorf("reading: %w", ctx.Err()), context.DeadlineExceeded)
		})

		err := g.Shutdown(time.Second)
		if !errors.Is(err, errFlush) || strings.Contains(err.Error(), "reader") {
			t.Fatalf("Shutdown = %v, want only the writer's cleanup failure", err)
		}
		if got := reported.Load(); got == nil || got.Task != "writer" || !errors.Is(got, errFlush) {
			t.Fatalf("onFailure got %v, want the writer's cleanup failure", got)
		}
	})
}

func TestTaskGroupRefusesTasksAfterShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := core.NewTaskGroup(t.Context(), "net", nil)
		if err := g.Shutdown(time.Second); err != nil {
			t.Fatalf("Shutdown of an empty group: %v", err)
		}
		err := g.Go("late", func(context.Context) error {
			t.Error("task ran on a closed group")
			return nil
		})
		if !errors.Is(err, core.ErrTaskGroupClosed) {
			t.Fatalf("Go after Shutdown = %v, want ErrTaskGroupClosed", err)
		}
		// A second Shutdown is harmless.
		if err := g.Shutdown(time.Second); err != nil {
			t.Fatalf("second Shutdown: %v", err)
		}
	})
}

func TestTaskGroupShutdownTimeoutNamesStuckTasks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := core.NewTaskGroup(t.Context(), "render", nil)

		release := make(chan struct{})
		g.Go("upload", func(context.Context) error {
			<-release // ignores cancellation, like a goroutine stuck in a driver call
			return nil
		})
		g.Go("warmup", func(ctx context.Context) error {
			<-ctx.Done()
			return nil
		})

		start := time.Now()
		err := g.Shutdown(3 * time.Second)
		if waited := time.Since(start); waited != 3*time.Second {
			t.Fatalf("Shutdown waited %v, want the 3s timeout", waited)
		}
		if !errors.Is(err, core.ErrTaskTimeout) {
			t.Fatalf("Shutdown = %v, want ErrTaskTimeout", err)
		}
		var te *core.TaskTimeoutError
		if !errors.As(err, &te) || te.Group != "render" || !slices.Equal(te.Tasks, []string{"upload"}) {
			t.Fatalf("timeout error = %+v; want group render, tasks [upload]", te)
		}

		// Once the stuck task lets go, a later Shutdown succeeds.
		close(release)
		if err := g.Shutdown(time.Second); err != nil {
			t.Fatalf("Shutdown after release: %v", err)
		}
	})
}

func TestTaskGroupLabelsTasksForPprof(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := core.NewTaskGroup(t.Context(), "agentapi", nil)

		var group, task atomic.Value
		g.Go("conn-7", func(ctx context.Context) error {
			if v, ok := pprof.Label(ctx, "taskgroup"); ok {
				group.Store(v)
			}
			if v, ok := pprof.Label(ctx, "task"); ok {
				task.Store(v)
			}
			return nil
		})
		if err := g.Shutdown(0); err != nil { // zero waits without limit
			t.Fatal(err)
		}
		if group.Load() != "agentapi" || task.Load() != "conn-7" {
			t.Fatalf("labels = %v / %v, want agentapi / conn-7", group.Load(), task.Load())
		}
	})
}

func TestTaskGroupParentCancellationStopsTasks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithCancel(t.Context())
		g := core.NewTaskGroup(parent, "editor", nil)

		done := make(chan struct{})
		g.Go("thumbnails", func(ctx context.Context) error {
			<-ctx.Done()
			close(done)
			return nil
		})
		cancel()
		<-done

		// The group is still open, so the plugin's Shutdown decides when it
		// closes; a task started now sees a cancelled context.
		var sawCancelled atomic.Bool
		if err := g.Go("late", func(ctx context.Context) error {
			sawCancelled.Store(ctx.Err() != nil)
			return nil
		}); err != nil {
			t.Fatalf("Go on an open group with a cancelled parent: %v", err)
		}
		if err := g.Shutdown(time.Second); err != nil {
			t.Fatal(err)
		}
		if !sawCancelled.Load() {
			t.Fatal("task started after parent cancellation saw a live context")
		}
	})
}

func TestTaskGroupBoundsRecordedFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		g := core.NewTaskGroup(t.Context(), "flaky", func(*core.TaskError) {
			calls.Add(1)
			panic("a broken failure handler must not escape")
		})
		for range 40 {
			g.Go("job", func(context.Context) error { return errors.New("boom") })
		}
		synctest.Wait()

		err := g.Shutdown(time.Second)
		if err == nil {
			t.Fatal("Shutdown returned nil after 40 failures")
		}
		if n := strings.Count(err.Error(), "core: task flaky/job"); n != 32 {
			t.Fatalf("Shutdown kept %d failures, want the cap of 32", n)
		}
		if !strings.Contains(err.Error(), "8 more task failures not recorded") {
			t.Fatalf("Shutdown did not count the dropped failures:\n%v", err)
		}
		if calls.Load() != 40 {
			t.Fatalf("onFailure ran %d times, want 40", calls.Load())
		}
	})
}

type countedCancellation struct{ checks atomic.Int32 }

func (*countedCancellation) Error() string { return "cancelled" }
func (c *countedCancellation) Is(target error) bool {
	c.checks.Add(1)
	return target == context.Canceled
}

func TestTaskGroupSharedCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := core.NewTaskGroup(t.Context(), "shared", nil)
		leaf := &countedCancellation{}
		g.Go("reader", func(ctx context.Context) error {
			<-ctx.Done()
			var err error = leaf
			for range 12 {
				err = errors.Join(err, err)
			}
			return err
		})
		if err := g.Shutdown(time.Second); err != nil {
			t.Fatal(err)
		}
		if got := leaf.checks.Load(); got > 2 {
			t.Errorf("checked the same cancellation %d times", got)
		}
	})
}
