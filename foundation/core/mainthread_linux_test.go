package core_test

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// These tests ask the kernel which thread a call runs on, which the portable
// tests cannot. They run on real threads, outside synctest.

// TestThreadExecutorUsesOneOSThread is the same-thread gate: every call,
// from any goroutine, posted, waited or nested, observes one thread ID, and
// it is not the thread of a caller.
func TestThreadExecutorUsesOneOSThread(t *testing.T) {
	g := core.NewTaskGroup(context.Background(), "platform", nil)
	ex, err := core.StartThreadExecutor(g, "ffi", 64)
	if err != nil {
		t.Fatal(err)
	}

	// Pin this goroutine so "the caller's thread" means something.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	callerTID := syscall.Gettid()

	var executorTID atomic.Int64
	var calls, strays atomic.Int32
	observe := func() {
		calls.Add(1)
		tid := int64(syscall.Gettid())
		if !executorTID.CompareAndSwap(0, tid) && executorTID.Load() != tid {
			strays.Add(1)
		}
	}

	ctx := context.Background()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for i := range 200 {
				var err error
				switch i % 3 {
				case 0:
					err = ex.Call(ctx, func() error { observe(); return nil })
				case 1:
					err = ex.Call(ctx, func() error {
						observe()
						return ex.Call(ctx, func() error { observe(); return nil }) // nested: runs inline
					})
				default:
					for {
						if err = ex.Post(observe); err == nil {
							break
						}
						runtime.Gosched() // queue full: let the executor catch up
					}
				}
				if err != nil {
					t.Errorf("call %d: %v", i, err)
					return
				}
				runtime.Gosched()
			}
		})
	}
	wg.Wait()
	if err := ex.Call(ctx, func() error { observe(); return nil }); err != nil { // flush the posted calls
		t.Fatal(err)
	}

	if want := int32(8*(67+2*67+66) + 1); calls.Load() != want {
		t.Fatalf("%d calls ran, want %d", calls.Load(), want)
	}
	if strays.Load() != 0 {
		t.Fatalf("%d of %d calls ran on a thread other than the executor's", strays.Load(), calls.Load())
	}
	if executorTID.Load() == int64(callerTID) {
		t.Fatalf("calls ran on the caller's thread %d; the executor must own a thread", callerTID)
	}
	if err := g.Shutdown(10 * time.Second); err != nil {
		t.Fatal(err)
	}
}

// TestAdoptThreadUsesTheAdoptedThread: calls handed to an adopted executor
// run on the thread of the goroutine that adopted it, whether it serves the
// queue with Pump or with Run.
func TestAdoptThreadUsesTheAdoptedThread(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ownerTID := syscall.Gettid()
	ex := core.AdoptThread("main", 64, nil)

	var calls, strays atomic.Int32
	observe := func() error {
		calls.Add(1)
		if syscall.Gettid() != ownerTID {
			strays.Add(1)
		}
		return nil
	}
	if err := ex.Call(context.Background(), observe); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var pumping atomic.Bool
	pumping.Store(true)
	var wg sync.WaitGroup
	wg.Go(func() {
		var callers sync.WaitGroup
		for range 4 {
			callers.Go(func() {
				for range 50 {
					if err := ex.Call(context.Background(), observe); err != nil {
						t.Error(err)
						return
					}
				}
			})
		}
		callers.Wait()
		pumping.Store(false) // the owner now switches from Pump to Run
		for range 4 {
			callers.Go(func() {
				for range 50 {
					if err := ex.Call(context.Background(), observe); err != nil {
						t.Error(err)
						return
					}
				}
			})
		}
		callers.Wait()
		cancel()
	})

	for pumping.Load() {
		ex.Pump()
		runtime.Gosched()
	}
	if err := ex.Run(ctx); err != nil {
		t.Fatalf("Run: %v", err)
	}
	wg.Wait()

	if calls.Load() != 401 {
		t.Fatalf("%d calls ran, want 401", calls.Load())
	}
	if strays.Load() != 0 {
		t.Fatalf("%d of %d calls ran on a thread other than the adopted one", strays.Load(), calls.Load())
	}
}
