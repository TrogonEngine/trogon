package core_test

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// Most of these tests run inside a synctest bubble, which fails the test if
// the executor's goroutine, or a caller waiting on it, is still alive at the
// end. The groups hang off the background context, so only their Shutdown
// can stop an executor.

func startExecutor(t *testing.T, capacity int, onFailure func(*core.TaskError)) (*core.ThreadExecutor, *core.TaskGroup) {
	t.Helper()
	g := core.NewTaskGroup(context.Background(), "platform", onFailure)
	ex, err := core.StartThreadExecutor(g, "ffi", capacity)
	if err != nil {
		t.Fatalf("StartThreadExecutor: %v", err)
	}
	return ex, g
}

// occupy puts the executor inside a call and returns the function that lets
// that call finish. Until then everything submitted queues up behind it.
func occupy(t *testing.T, ex *core.ThreadExecutor, wg *sync.WaitGroup) (release func()) {
	t.Helper()
	entered, block := make(chan struct{}), make(chan struct{})
	wg.Go(func() {
		if err := ex.Call(context.Background(), func() error { close(entered); <-block; return nil }); err != nil {
			t.Errorf("the occupying call: %v", err)
		}
	})
	<-entered
	return func() { close(block) }
}

// TestThreadExecutorRunsCallsInSubmissionOrder queues posted and waited
// calls behind a running one and checks they run in arrival order, one at a
// time.
func TestThreadExecutorRunsCallsInSubmissionOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ex, g := startExecutor(t, 64, nil)
		if ex.Name() != "ffi" {
			t.Fatalf("Name = %q", ex.Name())
		}
		var wg sync.WaitGroup
		release := occupy(t, ex, &wg)

		var order []int // written only on the executor's goroutine
		var inCall atomic.Int32
		record := func(i int) {
			if inCall.Add(1) != 1 {
				t.Error("two calls ran at the same time")
			}
			order = append(order, i)
			time.Sleep(time.Millisecond)
			inCall.Add(-1)
		}
		for i := range 30 {
			if i%3 == 1 {
				wg.Go(func() {
					if err := ex.Call(context.Background(), func() error { record(i); return nil }); err != nil {
						t.Errorf("Call %d: %v", i, err)
					}
				})
				synctest.Wait() // the caller is now queued and waiting
				continue
			}
			if err := ex.Post(func() { record(i) }); err != nil {
				t.Fatalf("Post %d: %v", i, err)
			}
		}
		if ex.Len() != 30 || len(order) != 0 {
			t.Fatalf("%d calls queued and %d run while the executor is busy; want 30 and 0", ex.Len(), len(order))
		}

		release()
		wg.Wait()
		// A Call returns only after its function ran, so one more Call sees
		// everything submitted before it done.
		if err := ex.Call(context.Background(), func() error { record(30); return nil }); err != nil {
			t.Fatal(err)
		}
		want := make([]int, 31)
		for i := range want {
			want[i] = i
		}
		if !slices.Equal(order, want) {
			t.Fatalf("calls ran in order %v, want submission order", order)
		}
		if err := g.Shutdown(time.Second); err != nil {
			t.Fatal(err)
		}
	})
}

// TestThreadExecutorPanics checks the panic policy: a panic is returned to
// the caller of Call, a posted call's panic is reported through the task
// group, and in both cases the executor keeps serving.
func TestThreadExecutorPanics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reported atomic.Pointer[core.TaskError]
		ex, g := startExecutor(t, 8, func(e *core.TaskError) { reported.Store(e) })
		errResult := errors.New("device lost")

		if err := ex.Call(context.Background(), func() error { return errResult }); err != errResult {
			t.Fatalf("Call = %v, want the function's own error", err)
		}

		err := ex.Call(context.Background(), func() error { panic("bad handle") })
		var pe *core.PanicError
		if !errors.As(err, &pe) || pe.Value != "bad handle" {
			t.Fatalf("Call = %v, want a PanicError carrying the panic value", err)
		}
		if !strings.Contains(string(pe.Stack), "mainthread_test.go") {
			t.Fatalf("the stack does not point at the call:\n%s", pe.Stack)
		}
		if reported.Load() != nil {
			t.Fatal("a panic returned to its caller was also reported as a task failure")
		}

		if err := ex.Post(func() { panic("posted and forgotten") }); err != nil {
			t.Fatal(err)
		}
		// The executor survived both panics.
		ran := false
		if err := ex.Call(context.Background(), func() error { ran = true; return nil }); err != nil || !ran {
			t.Fatalf("Call after two panics = %v, ran = %v", err, ran)
		}
		te := reported.Load()
		if te == nil || te.Group != "platform" || te.Task != "ffi" {
			t.Fatalf("the posted call's panic was reported as %+v, want a failure of platform/ffi", te)
		}
		if !errors.As(te, &pe) || pe.Value != "posted and forgotten" {
			t.Fatalf("reported failure = %v, want a PanicError carrying the panic value", te)
		}

		err = g.Shutdown(time.Second)
		if !errors.As(err, &pe) || pe.Value != "posted and forgotten" {
			t.Fatalf("Shutdown = %v, want it to return the posted call's panic", err)
		}
	})
}

// TestThreadExecutorShutdownWithPendingCalls stops the executor while calls
// are queued: the running call finishes, the queued ones do not run, every
// waiter is released with ErrThreadClosed, and nothing is left behind.
func TestThreadExecutorShutdownWithPendingCalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ex, g := startExecutor(t, 8, nil)
		var wg sync.WaitGroup
		release := occupy(t, ex, &wg)

		var ran atomic.Int32
		var waiterErrs [3]error
		for i := range waiterErrs {
			wg.Go(func() {
				waiterErrs[i] = ex.Call(context.Background(), func() error { ran.Add(1); return nil })
			})
		}
		if err := ex.Post(func() { ran.Add(1) }); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()

		var shutdownErr error
		wg.Go(func() { shutdownErr = g.Shutdown(time.Minute) })
		synctest.Wait()
		if got := g.Running(); !slices.Equal(got, []string{"ffi"}) {
			t.Fatalf("Running = %v; the executor must wait for the call it is in", got)
		}

		release()
		wg.Wait()
		if shutdownErr != nil {
			t.Fatalf("Shutdown: %v", shutdownErr)
		}
		for i, err := range waiterErrs {
			if !errors.Is(err, core.ErrThreadClosed) {
				t.Errorf("waiter %d got %v, want ErrThreadClosed", i, err)
			}
		}
		if ran.Load() != 0 {
			t.Fatalf("%d queued calls ran after the shutdown began", ran.Load())
		}
		if err := ex.Call(context.Background(), func() error { return nil }); !errors.Is(err, core.ErrThreadClosed) {
			t.Fatalf("Call after shutdown = %v, want ErrThreadClosed", err)
		}
		if err := ex.Post(func() {}); !errors.Is(err, core.ErrThreadClosed) {
			t.Fatalf("Post after shutdown = %v, want ErrThreadClosed", err)
		}
		if err := ex.Run(context.Background()); !errors.Is(err, core.ErrThreadClosed) {
			t.Fatalf("Run after shutdown = %v, want ErrThreadClosed", err)
		}
	})
}

// TestThreadExecutorCallIsReentrant: a call made from inside a call runs at
// once instead of waiting for itself.
func TestThreadExecutorCallIsReentrant(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ex, g := startExecutor(t, 8, nil)
		var order []string
		err := ex.Call(context.Background(), func() error {
			order = append(order, "outer begins")
			if err := ex.Post(func() { order = append(order, "posted from inside") }); err != nil {
				return err
			}
			if n := ex.Pump(); n != 0 {
				t.Errorf("Pump inside a call ran %d calls, want 0", n)
			}
			err := ex.Call(context.Background(), func() error {
				order = append(order, "inner")
				return ex.Call(context.Background(), func() error { panic("innermost") })
			})
			order = append(order, "outer ends")
			return err
		})
		var pe *core.PanicError
		if !errors.As(err, &pe) || pe.Value != "innermost" {
			t.Fatalf("nested Call = %v, want the innermost panic as a PanicError", err)
		}
		ex.Call(context.Background(), func() error { return nil }) // let the posted call run
		want := []string{"outer begins", "inner", "outer ends", "posted from inside"}
		if !slices.Equal(order, want) {
			t.Fatalf("order = %q, want %q", order, want)
		}
		if err := g.Shutdown(time.Second); err != nil {
			t.Fatal(err)
		}
	})
}

func TestThreadExecutorQueueFullAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ex, g := startExecutor(t, 2, nil)
		var wg sync.WaitGroup
		release := occupy(t, ex, &wg)

		var ran []string
		if err := ex.Post(func() { ran = append(ran, "a") }); err != nil {
			t.Fatal(err)
		}

		// A waiter whose context ends before its call starts gives up, and
		// the call never runs.
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		start := time.Now()
		err := ex.Call(ctx, func() error { ran = append(ran, "cancelled"); return nil })
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Second {
			t.Fatalf("Call = %v after %v, want DeadlineExceeded after 1s", err, time.Since(start))
		}

		// The cancelled call still holds its place until the executor gets
		// to it, so the queue of 2 is full.
		if err := ex.Post(func() { ran = append(ran, "rejected") }); !errors.Is(err, core.ErrThreadQueueFull) {
			t.Fatalf("Post on a full queue = %v, want ErrThreadQueueFull", err)
		}
		if err := ex.Call(context.Background(), func() error { return nil }); !errors.Is(err, core.ErrThreadQueueFull) {
			t.Fatalf("Call on a full queue = %v, want ErrThreadQueueFull", err)
		}
		if ex.Dropped() != 2 {
			t.Fatalf("Dropped = %d, want 2", ex.Dropped())
		}

		dead, cancelDead := context.WithCancel(context.Background())
		cancelDead()
		if err := ex.Call(dead, func() error { return nil }); !errors.Is(err, context.Canceled) {
			t.Fatalf("Call with a cancelled context = %v", err)
		}

		release()
		wg.Wait()
		// Let the executor drain "a" and the cancelled call's place before
		// queueing more: wg.Wait only says the occupying call returned.
		synctest.Wait()
		if err := ex.Call(context.Background(), func() error { ran = append(ran, "b"); return nil }); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(ran, []string{"a", "b"}) {
			t.Fatalf("ran %v, want only the accepted calls, in order", ran)
		}
		if err := g.Shutdown(time.Second); err != nil {
			t.Fatal(err)
		}
	})
}

// TestAdoptThread covers the executor bound to a goroutine that already
// holds its thread: calls made by that goroutine run at once, calls from
// others wait until it serves the queue with Run or Pump.
func TestAdoptThread(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		defer runtime.UnlockOSThread() // AdoptThread locks the test's goroutine
		var panics []any
		ex := core.AdoptThread("main", 8, func(pe *core.PanicError) { panics = append(panics, pe.Value) })

		// The owner calling into its own executor does not wait for itself.
		direct := false
		if err := ex.Call(context.Background(), func() error { direct = true; return nil }); err != nil || !direct {
			t.Fatalf("Call by the adopting goroutine = %v, ran = %v", err, direct)
		}

		var wg sync.WaitGroup
		var order []int
		var otherErr, runErr error
		var pumpPanic any
		wg.Go(func() {
			runErr = ex.Run(context.Background())
			for i := range 3 {
				ex.Post(func() { order = append(order, i) })
			}
			ex.Post(func() { panic("posted") })
			func() {
				defer func() { pumpPanic = recover() }()
				ex.Pump() // would run the posted calls on the wrong thread
			}()
			otherErr = ex.Call(context.Background(), func() error { order = append(order, 3); return nil })
		})
		synctest.Wait()
		if !errors.Is(runErr, core.ErrThreadOwner) {
			t.Fatalf("Run on another goroutine = %v, want ErrThreadOwner", runErr)
		}
		if err, ok := pumpPanic.(error); !ok || !errors.Is(err, core.ErrThreadOwner) {
			t.Fatalf("Pump on another goroutine panicked with %v, want an error wrapping ErrThreadOwner", pumpPanic)
		}
		if len(order) != 0 || ex.Len() != 5 {
			t.Fatalf("%d calls ran and %d are queued before the owner served the queue; want 0 and 5", len(order), ex.Len())
		}

		// Served by Pump, as from a loop the host owns.
		if n := ex.Pump(); n != 5 {
			t.Fatalf("Pump ran %d calls, want 5", n)
		}
		wg.Wait()
		if otherErr != nil || !slices.Equal(order, []int{0, 1, 2, 3}) {
			t.Fatalf("Call from another goroutine = %v, order = %v", otherErr, order)
		}
		if !slices.Equal(panics, []any{"posted"}) {
			t.Fatalf("onPanic got %v, want the posted call's panic", panics)
		}

		// Served by Run until its context ends.
		ctx, cancel := context.WithCancel(context.Background())
		wg.Go(func() {
			for i := 4; i < 8; i++ {
				if err := ex.Call(context.Background(), func() error { order = append(order, i); return nil }); err != nil {
					t.Errorf("Call %d: %v", i, err)
				}
			}
			cancel()
		})
		if err := ex.Run(ctx); err != nil {
			t.Fatalf("Run: %v", err)
		}
		wg.Wait()
		if !slices.Equal(order, []int{0, 1, 2, 3, 4, 5, 6, 7}) {
			t.Fatalf("order = %v", order)
		}
		if err := ex.Post(func() {}); !errors.Is(err, core.ErrThreadClosed) {
			t.Fatalf("Post after Run returned = %v, want ErrThreadClosed", err)
		}
	})
}

func TestThreadExecutorLifecycleErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ex, g := startExecutor(t, 0, nil)
		synctest.Wait()
		if err := ex.Run(context.Background()); !errors.Is(err, core.ErrThreadOwner) {
			t.Fatalf("a second Run = %v, want ErrThreadOwner", err)
		}
		// The refused Run must not have stopped the executor.
		if err := ex.Call(context.Background(), func() error { return nil }); err != nil {
			t.Fatalf("Call after a refused Run: %v", err)
		}

		// Close stops the executor without the group's help.
		ex.Close()
		synctest.Wait()
		if got := g.Running(); len(got) != 0 {
			t.Fatalf("Running after Close = %v", got)
		}
		if err := g.Shutdown(time.Second); err != nil {
			t.Fatal(err)
		}
		if _, err := core.StartThreadExecutor(g, "late", 0); !errors.Is(err, core.ErrTaskGroupClosed) {
			t.Fatalf("StartThreadExecutor on a closed group = %v, want ErrTaskGroupClosed", err)
		}
	})
}

// TestThreadExecutorCallAllocatesNothing is the allocation gate for the
// frame path: a warm Call with a reused function allocates nothing.
func TestThreadExecutorCallAllocatesNothing(t *testing.T) {
	g := core.NewTaskGroup(context.Background(), "platform", nil)
	ex, err := core.StartThreadExecutor(g, "ffi", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := g.Shutdown(10 * time.Second); err != nil {
			t.Error(err)
		}
	}()

	var count int
	fn := func() error { count++; return nil }
	post := func() { count++ }
	ctx := context.Background()
	for range 10 {
		ex.Call(ctx, fn)
	}
	if allocs := testing.AllocsPerRun(200, func() {
		ex.Post(post)
		if err := ex.Call(ctx, fn); err != nil {
			t.Error(err)
		}
	}); allocs != 0 {
		t.Fatalf("Post and Call allocated %v times per run, want 0", allocs)
	}
	if count < 400 {
		t.Fatalf("count = %d", count)
	}
}

func BenchmarkThreadExecutorCall(b *testing.B) {
	g := core.NewTaskGroup(context.Background(), "platform", nil)
	ex, err := core.StartThreadExecutor(g, "ffi", 0)
	if err != nil {
		b.Fatal(err)
	}
	defer g.Shutdown(10 * time.Second)
	var count int
	fn := func() error { count++; return nil }
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		ex.Call(ctx, fn)
	}
}
